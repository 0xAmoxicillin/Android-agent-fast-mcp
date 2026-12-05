package aam

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/0xAmoxicillin/android-agent-fast-mcp/internal/adb"
)

func findEmulator(configured string) (string, error) {
	candidates := []string{configured}
	if env := os.Getenv("ANDROID_SDK_ROOT"); env != "" {
		candidates = append(candidates, filepath.Join(env, "emulator", "emulator"))
	}
	if env := os.Getenv("ANDROID_HOME"); env != "" {
		candidates = append(candidates, filepath.Join(env, "emulator", "emulator"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates,
			filepath.Join(home, "Library", "Android", "sdk", "emulator", "emulator"),
			filepath.Join(home, "Android", "Sdk", "emulator", "emulator"),
		)
	}
	if path, err := exec.LookPath("emulator"); err == nil {
		candidates = append(candidates, path)
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("EMULATOR_NOT_FOUND: set --emulator or ANDROID_SDK_ROOT")
}

func (s *Session) EmulatorList(ctx context.Context) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path, err := findEmulator(s.cfg.EmulatorPath)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, path, "-list-avds")
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("EMULATOR_LIST_FAILED: %s", strings.TrimSpace(string(output)))
	}
	avds := []string{}
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			avds = append(avds, line)
		}
	}
	return map[string]any{"emulator": path, "avds": avds}, nil
}

func (s *Session) EmulatorStart(ctx context.Context, avd string, noWindow, wipeData, wait bool, timeout time.Duration) (map[string]any, error) {
	s.mu.Lock()
	if avd == "" {
		s.mu.Unlock()
		return nil, fmt.Errorf("INVALID_ARGUMENT: avd is required")
	}
	if wipeData && !s.cfg.AllowWipe {
		s.mu.Unlock()
		return nil, fmt.Errorf("PERMISSION_DENIED: emulator wipe is disabled; start aam-mcp with --allow-wipe")
	}
	path, err := findEmulator(s.cfg.EmulatorPath)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	adbClient := s.adb.WithSerial("")
	// Record currently-online emulators so the wait below cannot bind a
	// pre-existing MuMu/LDPlayer/AVD instead of the one just started.
	before := map[string]bool{}
	if devices, devErr := adbClient.Devices(ctx); devErr == nil {
		for _, device := range devices {
			before[device.Serial] = true
		}
	}
	port, portErr := chooseEmulatorPort(ctx, adbClient)
	if portErr != nil {
		s.mu.Unlock()
		return nil, portErr
	}
	args := []string{"-avd", avd, "-port", strconv.Itoa(port)}
	if noWindow {
		args = append(args, "-no-window", "-gpu", "swiftshader_indirect")
	}
	if wipeData {
		args = append(args, "-wipe-data")
	}
	expectedSerial := fmt.Sprintf("emulator-%d", port)
	cmd := exec.Command(path, args...)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("EMULATOR_START_FAILED: %w", err)
	}
	process := cmd.Process
	s.emulatorProcess = process
	result := map[string]any{
		"avd":     avd,
		"pid":     process.Pid,
		"port":    port,
		"started": true,
	}
	s.mu.Unlock()

	processDone := make(chan struct{})
	go s.watchEmulatorProcess(cmd, process, processDone)

	if !wait {
		return result, nil
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
	serial, err := waitForNewEmulator(ctx, adbClient, before, avd, expectedSerial, timeout, processDone)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.serial = serial
	s.adb = adbClient.WithSerial(serial)
	s.serialVerified = true
	s.serialVerifiedAt = time.Now()
	s.emulatorSerial = serial
	s.resetUI()
	s.screenReady = false
	s.mu.Unlock()
	result["serial"] = serial
	result["booted"] = true
	return result, nil
}

func (s *Session) watchEmulatorProcess(cmd *exec.Cmd, process *os.Process, done chan struct{}) {
	_ = cmd.Wait()
	close(done)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.emulatorProcess == process {
		s.emulatorProcess = nil
	}
	if s.emulatorSerial != "" && s.serial == s.emulatorSerial {
		s.serial = ""
		s.serialVerified = false
		s.serialVerifiedAt = time.Time{}
		s.emulatorSerial = ""
		s.adb = s.adb.WithSerial("")
		s.resetUI()
	}
}

func chooseEmulatorPort(ctx context.Context, client *adb.Client) (int, error) {
	used := map[int]bool{}
	if devices, err := client.Devices(ctx); err == nil {
		for _, device := range devices {
			if !strings.HasPrefix(device.Serial, "emulator-") {
				continue
			}
			if port, convErr := strconv.Atoi(strings.TrimPrefix(device.Serial, "emulator-")); convErr == nil {
				used[port] = true
			}
		}
	}
	for port := 5554; port <= 5584; port += 2 {
		if used[port] {
			continue
		}
		listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			continue
		}
		_ = listener.Close()
		return port, nil
	}
	return 0, fmt.Errorf("EMULATOR_PORT_UNAVAILABLE: no free emulator port in 5554-5584")
}

func waitForNewEmulator(ctx context.Context, client *adb.Client, before map[string]bool, avd, expectedSerial string, timeout time.Duration, processDone <-chan struct{}) (string, error) {
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		devices, err := client.Devices(ctx)
		if err == nil {
			online := map[string]bool{}
			for _, device := range devices {
				if device.State == "device" {
					online[device.Serial] = true
				}
			}
			// A serial that disappeared is no longer "pre-existing"; it may
			// legitimately reappear when the new emulator boots.
			for serial := range before {
				if !online[serial] {
					delete(before, serial)
				}
			}
			for _, device := range devices {
				if !device.Emulator || device.State != "device" || before[device.Serial] {
					continue
				}
				if expectedSerial != "" && device.Serial != expectedSerial {
					continue
				}
				deviceClient := client.WithSerial(device.Serial)
				if avd != "" {
					if name, nameErr := deviceClient.Shell(ctx, "emu", "avd", "name"); nameErr == nil {
						if trimmed := strings.TrimSpace(name); trimmed != "" && !strings.Contains(trimmed, avd) {
							continue
						}
					}
				}
				if booted, bootErr := deviceClient.GetProp(ctx, "sys.boot_completed"); bootErr == nil && strings.TrimSpace(booted) == "1" {
					return device.Serial, nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-processDone:
			return "", fmt.Errorf("EMULATOR_START_FAILED: emulator process exited before %s booted", expectedSerial)
		case <-deadline.C:
			return "", fmt.Errorf("EMULATOR_TIMEOUT: avd %s did not come online", avd)
		case <-ticker.C:
		}
	}
}

func (s *Session) EmulatorWait(ctx context.Context, serial, avd string, timeout time.Duration) (map[string]any, error) {
	s.mu.Lock()
	adbClient := s.adb
	s.mu.Unlock()
	serial, err := waitForEmulator(ctx, adbClient, serial, avd, timeout)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.serial = serial
	s.adb = adbClient.WithSerial(serial)
	s.serialVerified = true
	s.serialVerifiedAt = time.Now()
	s.resetUI()
	s.screenReady = false
	s.mu.Unlock()
	return map[string]any{
		"serial": serial,
		"avd":    avd,
		"booted": true,
	}, nil
}

func waitForEmulator(ctx context.Context, client *adb.Client, serial, avd string, timeout time.Duration) (string, error) {
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	if serial == "" {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			devices, err := client.Devices(ctx)
			if err == nil {
				for _, device := range devices {
					if device.Emulator && device.State == "device" {
						serial = device.Serial
						break
					}
				}
			}
			if serial != "" {
				break
			}
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-deadline.C:
				return "", fmt.Errorf("EMULATOR_TIMEOUT: no emulator became online")
			case <-ticker.C:
			}
		}
	}
	device := client.WithSerial(serial)
	if err := device.WaitOnline(ctx, serial, timeout); err != nil {
		return "", err
	}
	if err := verifyEmulatorSerialWith(ctx, client, serial); err != nil {
		return "", err
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		booted, err := device.GetProp(ctx, "sys.boot_completed")
		if err == nil && strings.TrimSpace(booted) == "1" {
			return serial, nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-deadline.C:
			return "", fmt.Errorf("EMULATOR_TIMEOUT: %s did not boot", serial)
		case <-ticker.C:
		}
	}
}

func (s *Session) EmulatorStop(ctx context.Context, serial string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if serial == "" {
		serial = s.serial
	}
	if serial == "" {
		return nil, fmt.Errorf("NO_DEVICE: no emulator selected")
	}
	client := s.adb.WithSerial(serial)
	output, err := client.Run(ctx, "emu", "kill")
	if err != nil {
		// Third-party emulators expose an adb port, not the emulator console.
		// If this process was started by AAM, killing it is the only reliable
		// fallback; otherwise return an actionable error.
		if s.emulatorProcess != nil && s.emulatorSerial == serial {
			_ = s.emulatorProcess.Kill()
		} else if !strings.HasPrefix(serial, "emulator-") {
			return nil, fmt.Errorf("UNSUPPORTED: emulator.stop cannot stop third-party emulator %s; close it from its UI", serial)
		} else {
			return nil, err
		}
	}
	if s.serial == serial {
		s.serial = ""
		s.serialVerified = false
		s.serialVerifiedAt = time.Time{}
		s.emulatorSerial = ""
		s.adb = s.adb.WithSerial("")
		s.resetUI()
	}
	return map[string]any{
		"serial": serial,
		"output": strings.TrimSpace(string(bytes.TrimSpace([]byte(output)))),
	}, nil
}
