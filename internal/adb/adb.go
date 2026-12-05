package adb

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Device struct {
	Serial      string `json:"serial"`
	State       string `json:"state"`
	Product     string `json:"product,omitempty"`
	Model       string `json:"model,omitempty"`
	Device      string `json:"device,omitempty"`
	TransportID string `json:"transport_id,omitempty"`
	Emulator    bool   `json:"emulator"`
}

type Client struct {
	Path    string
	Serial  string
	Timeout time.Duration
}

func New(path, serial string) *Client {
	if path == "" {
		path = "adb"
	}
	return &Client{Path: path, Serial: serial, Timeout: 15 * time.Second}
}

func (c *Client) WithSerial(serial string) *Client {
	next := *c
	next.Serial = serial
	return &next
}

func (c *Client) WithTimeout(timeout time.Duration) *Client {
	next := *c
	next.Timeout = timeout
	return &next
}

func (c *Client) base() ([]string, error) {
	if c.Path == "" {
		return nil, fmt.Errorf("ADB_NOT_FOUND: adb path is empty")
	}
	args := []string{}
	if c.Serial != "" {
		args = append(args, "-s", c.Serial)
	}
	return args, nil
}

func (c *Client) run(ctx context.Context, args ...string) ([]byte, error) {
	base, err := c.base()
	if err != nil {
		return nil, err
	}
	cmdArgs := append(base, args...)
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, c.Path, cmdArgs...)
	cmd.WaitDelay = 100 * time.Millisecond
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	if err != nil {
		if ctx.Err() == context.Canceled {
			return nil, fmt.Errorf("CANCELLED: %w", ctx.Err())
		}
		message := strings.TrimSpace(stderr.String())
		stdoutMessage := strings.TrimSpace(stdout.String())
		if message == "" {
			message = stdoutMessage
		} else if stdoutMessage != "" {
			message += ": " + stdoutMessage
		}
		if message == "" {
			if cmdCtx.Err() == context.DeadlineExceeded {
				message = "timeout: context deadline exceeded"
			} else {
				message = err.Error()
			}
		}
		return nil, fmt.Errorf("ADB_ERROR: adb %s: %s", strings.Join(args, " "), message)
	}
	return stdout.Bytes(), nil
}

func (c *Client) Run(ctx context.Context, args ...string) (string, error) {
	output, err := c.run(ctx, args...)
	return string(output), err
}

func (c *Client) Shell(ctx context.Context, args ...string) (string, error) {
	output, err := c.run(ctx, append([]string{"shell"}, args...)...)
	return string(output), err
}

func (c *Client) ExecOut(ctx context.Context, args ...string) ([]byte, error) {
	return c.run(ctx, append([]string{"exec-out"}, args...)...)
}

func (c *Client) Version(ctx context.Context) (string, error) {
	output, err := c.Run(ctx, "version")
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) == 0 {
		return "", nil
	}
	return strings.TrimSpace(lines[0]), nil
}

func (c *Client) Devices(ctx context.Context) ([]Device, error) {
	output, err := c.Run(ctx, "devices", "-l")
	if err != nil {
		return nil, err
	}
	return ParseDevices(output), nil
}

func ParseDevices(output string) []Device {
	var devices []Device
	scanner := bufio.NewScanner(strings.NewReader(output))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "List of devices") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		device := Device{Serial: fields[0], State: fields[1]}
		for _, field := range fields[2:] {
			key, value, ok := strings.Cut(field, ":")
			if !ok {
				continue
			}
			switch key {
			case "product":
				device.Product = value
			case "model":
				device.Model = value
			case "device":
				device.Device = value
			case "transport_id":
				device.TransportID = value
			}
		}
		device.Emulator = IsEmulator(device)
		devices = append(devices, device)
	}
	return devices
}

func IsEmulator(device Device) bool {
	serial := strings.ToLower(device.Serial)
	if strings.HasPrefix(serial, "emulator-") {
		return true
	}
	if strings.HasPrefix(serial, "127.0.0.1:") || strings.HasPrefix(serial, "localhost:") || strings.HasPrefix(serial, "[::1]:") {
		// Loopback ADB ports are how third-party emulators (MuMu, LDPlayer,
		// Nox) connect. Treat them as emulator candidates; session-level
		// verification checks actual emulator properties before operations.
		return true
	}
	return HasEmulatorIdentity(device)
}

func HasEmulatorIdentity(device Device) bool {
	identity := strings.ToLower(strings.Join([]string{
		device.Model, device.Product, device.Device,
	}, " "))
	for _, marker := range []string{
		"sdk", "emulator", "virtual", "mumu", "ldplayer",
		"bluestacks", "nox", "genymotion",
	} {
		if strings.Contains(identity, marker) {
			return true
		}
	}
	return false
}

func (c *Client) WaitOnline(ctx context.Context, serial string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	for {
		devices, err := c.WithSerial("").Devices(ctx)
		if err == nil {
			for _, device := range devices {
				if device.Serial == serial && device.State == "device" {
					return nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("DEVICE_OFFLINE: %s did not become ready within %s", serial, timeout)
		case <-ticker.C:
		}
	}
}

func (c *Client) Connect(ctx context.Context, address string, timeout time.Duration) error {
	if _, err := c.Run(ctx, "connect", address); err != nil {
		return err
	}
	return c.WaitOnline(ctx, address, timeout)
}

func (c *Client) GetProp(ctx context.Context, name string) (string, error) {
	output, err := c.Shell(ctx, "getprop", name)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(output), nil
}

var (
	overrideSizePattern = regexp.MustCompile(`(?m)Override size:\s*(\d+)x(\d+)`)
	physicalSizePattern = regexp.MustCompile(`(?m)Physical size:\s*(\d+)x(\d+)`)
)

func (c *Client) ScreenSize(ctx context.Context) (int, int, error) {
	output, err := c.Shell(ctx, "wm", "size")
	if err != nil {
		return 0, 0, err
	}
	match := overrideSizePattern.FindStringSubmatch(output)
	if len(match) != 3 {
		match = physicalSizePattern.FindStringSubmatch(output)
	}
	if len(match) != 3 {
		return 0, 0, fmt.Errorf("SCREEN_SIZE_UNAVAILABLE: %s", strings.TrimSpace(output))
	}
	width, err := strconv.Atoi(match[1])
	if err != nil {
		return 0, 0, err
	}
	height, err := strconv.Atoi(match[2])
	if err != nil {
		return 0, 0, err
	}
	return width, height, nil
}

var (
	physicalDensityPattern = regexp.MustCompile(`(?m)Physical density:\s*(\d+)`)
	overrideDensityPattern = regexp.MustCompile(`(?m)Override density:\s*(\d+)`)
)

func (c *Client) Density(ctx context.Context) (int, error) {
	output, err := c.Shell(ctx, "wm", "density")
	if err != nil {
		return 0, err
	}
	// Prefer the override density for the same reason ScreenSize prefers the
	// override size: it is what the emulator actually renders with.
	match := overrideDensityPattern.FindStringSubmatch(output)
	if len(match) != 2 {
		match = physicalDensityPattern.FindStringSubmatch(output)
	}
	if len(match) != 2 {
		return 0, fmt.Errorf("DENSITY_UNAVAILABLE: %s", strings.TrimSpace(output))
	}
	density, err := strconv.Atoi(match[1])
	if err != nil {
		return 0, err
	}
	return density, nil
}

var focusPatterns = []*regexp.Regexp{
	regexp.MustCompile(`mCurrentFocus=Window\{[^ ]+ [^ ]+ ([^/]+)/`),
	regexp.MustCompile(`mResumedActivity:.*? ([A-Za-z0-9_.]+)/`),
	regexp.MustCompile(`topResumedActivity=ActivityRecord\{[^ ]+ [^ ]+ ([^/]+)/`),
}

func (c *Client) ForegroundPackage(ctx context.Context) (string, error) {
	output, err := c.Shell(ctx, "dumpsys", "window", "windows")
	if err != nil {
		return "", err
	}
	for _, pattern := range focusPatterns {
		if match := pattern.FindStringSubmatch(output); len(match) == 2 {
			return match[1], nil
		}
	}
	output, err = c.Shell(ctx, "dumpsys", "activity", "activities")
	if err != nil {
		return "", err
	}
	for _, pattern := range focusPatterns {
		if match := pattern.FindStringSubmatch(output); len(match) == 2 {
			return match[1], nil
		}
	}
	return "", fmt.Errorf("FOREGROUND_UNKNOWN: no focused package in dumpsys output")
}

func (c *Client) ResolveLauncher(ctx context.Context, packageName string) (string, error) {
	output, err := c.Shell(ctx, "cmd", "package", "resolve-activity", "--brief",
		"-a", "android.intent.action.MAIN",
		"-c", "android.intent.category.LAUNCHER",
		packageName)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "/") && strings.HasPrefix(line, packageName+"/") {
			return line, nil
		}
	}
	return "", fmt.Errorf("APP_LAUNCH_FAILED: no launcher activity for %s", packageName)
}

func xmlPayload(output []byte) []byte {
	start := bytes.Index(output, []byte("<?xml"))
	if start < 0 {
		return nil
	}
	return output[start:]
}

func (c *Client) UIHierarchy(ctx context.Context) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		output, err := c.ExecOut(ctx, "uiautomator", "dump", "--compressed", "/dev/tty")
		if err == nil {
			if xml := xmlPayload(output); xml != nil {
				return xml, nil
			}
			lastErr = fmt.Errorf("UI_HIERARCHY_UNAVAILABLE: %s", strings.TrimSpace(string(output)))
		} else {
			lastErr = err
		}
		// Only null-root is a transient condition worth retrying; all other
		// errors go straight to the file fallback below.
		if lastErr == nil || !strings.Contains(lastErr.Error(), "null root node") {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}

	// Some emulators can run uiautomator but do not expose the XML on /dev/tty.
	// Try a unique, cleaned-up file dump for every failure mode, not only
	// null-root, because the /dev/tty path is exactly what fails on them.
	if xml, err := c.uiHierarchyFile(ctx); err == nil {
		return xml, nil
	} else if lastErr == nil {
		lastErr = err
	}
	return nil, lastErr
}

func (c *Client) uiHierarchyFile(ctx context.Context) ([]byte, error) {
	path := fmt.Sprintf("/sdcard/aam_ui_%d.xml", time.Now().UnixNano())
	cleanup := func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = c.Shell(cleanupCtx, "rm", "-f", path)
	}
	cleanup()
	defer cleanup()
	if _, err := c.Shell(ctx, "uiautomator", "dump", "--compressed", path); err != nil {
		return nil, fmt.Errorf("UI_HIERARCHY_UNAVAILABLE: file dump failed: %w", err)
	}
	output, err := c.ExecOut(ctx, "cat", path)
	if err != nil {
		return nil, err
	}
	if xml := xmlPayload(output); xml != nil {
		return xml, nil
	}
	return nil, fmt.Errorf("UI_HIERARCHY_UNAVAILABLE: file dump contained no XML")
}
