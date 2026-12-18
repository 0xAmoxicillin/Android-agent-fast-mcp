package aam

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/0xAmoxicillin/android-agent-fast-mcp/internal/adb"
	"github.com/0xAmoxicillin/android-agent-fast-mcp/internal/helper"
	"github.com/0xAmoxicillin/android-agent-fast-mcp/internal/ui"
)

const (
	tapTimeout      = 2 * time.Second
	typeTimeout     = 5 * time.Second
	keyTimeout      = 2 * time.Second
	swipeTimeout    = 5 * time.Second
	snapshotTimeout = 5 * time.Second
	captureTimeout  = 8 * time.Second
	installTimeout  = 120 * time.Second
	batchTimeout    = 60 * time.Second
	maxWaitMS       = 30000
	snapshotTTL     = 30 * time.Second
)

type Config struct {
	ADBPath         string
	Serial          string
	EmulatorPath    string
	ScreenshotDir   string
	AllowInstall    bool
	AllowWipe       bool
	MaxElements     int
	Timeout         time.Duration
	A11yPort        int
	A11yAutoInstall bool
	A11yAPKPath     string
	TrackDevices    bool
}

type Session struct {
	mu sync.Mutex

	cfg Config
	adb *adb.Client

	serial           string
	serialVerified   bool
	serialVerifiedAt time.Time
	generation       int
	dirty            bool
	elements         map[string]ui.Element
	snapshot         *ui.Snapshot
	snapshotAt       time.Time
	screen           ScreenInfo
	screenReady      bool
	screenCheckedAt  time.Time

	devices       []adb.Device
	devicesCached time.Time

	uiTreeUnavailableUntil time.Time

	helper                 *helper.Client
	helperSerial           string
	a11yHostPort           int
	helperUnavailableUntil time.Time
	helperFailures         int
	uiautomatorAvailable   bool
	lastTreeSource         string

	emulatorProcess *os.Process
	emulatorSerial  string
	tracker         *adb.DeviceTracker
}

type ScreenInfo struct {
	Width   int `json:"width"`
	Height  int `json:"height"`
	Density int `json:"density"`
}

type SnapshotResult struct {
	Generation int          `json:"generation"`
	Screen     ScreenInfo   `json:"screen"`
	Elements   []ui.Element `json:"elements"`
	Truncated  bool         `json:"truncated"`
	Stale      bool         `json:"stale"`
	Source     string       `json:"source,omitempty"`
}

type TapResult struct {
	Serial     string `json:"serial"`
	Ref        string `json:"ref,omitempty"`
	X          int    `json:"x"`
	Y          int    `json:"y"`
	Generation int    `json:"generation"`
	Stale      bool   `json:"stale"`
}

type BatchStep struct {
	Action           string `json:"action"`
	Ref              string `json:"ref,omitempty"`
	Generation       int    `json:"generation,omitempty"`
	X                *int   `json:"x,omitempty"`
	Y                *int   `json:"y,omitempty"`
	Text             string `json:"text,omitempty"`
	Clear            bool   `json:"clear,omitempty"`
	Key              string `json:"key,omitempty"`
	X1               *int   `json:"x1,omitempty"`
	Y1               *int   `json:"y1,omitempty"`
	X2               *int   `json:"x2,omitempty"`
	Y2               *int   `json:"y2,omitempty"`
	DurationMS       int    `json:"duration_ms,omitempty"`
	MS               int    `json:"ms,omitempty"`
	Foreground       string `json:"foreground,omitempty"`
	Direction        string `json:"direction,omitempty"`
	ResourceID       string `json:"resource_id,omitempty"`
	GoneText         string `json:"gone_text,omitempty"`
	MaxElements      int    `json:"max_elements,omitempty"`
	IncludeInvisible bool   `json:"include_invisible,omitempty"`
	IncludeSystemUI  bool   `json:"include_system_ui,omitempty"`
}

type BatchResult struct {
	Index      int             `json:"index"`
	Action     string          `json:"action"`
	OK         bool            `json:"ok"`
	Error      string          `json:"error,omitempty"`
	Tap        *TapResult      `json:"tap,omitempty"`
	Snapshot   *SnapshotResult `json:"snapshot,omitempty"`
	Generation int             `json:"generation,omitempty"`
}

type BatchOutput struct {
	Results    []BatchResult   `json:"results"`
	Snapshot   *SnapshotResult `json:"snapshot,omitempty"`
	Generation int             `json:"generation"`
	Stale      bool            `json:"stale"`
	Completed  bool            `json:"completed"`
	StoppedAt  int             `json:"stopped_at"`
}

type CaptureResult struct {
	Path        string     `json:"path"`
	MIME        string     `json:"mime"`
	Bytes       int        `json:"bytes"`
	Data        []byte     `json:"-"`
	Serial      string     `json:"serial"`
	Screen      ScreenInfo `json:"screen"`
	ImageWidth  int        `json:"image_width,omitempty"`
	ImageHeight int        `json:"image_height,omitempty"`
	Source      string     `json:"source,omitempty"`
	Generation  int        `json:"generation"`
	Stale       bool       `json:"stale"`
}

func NewSession(cfg Config) *Session {
	if cfg.ADBPath == "" {
		cfg.ADBPath = "adb"
	}
	if cfg.MaxElements <= 0 {
		cfg.MaxElements = 120
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	if cfg.ScreenshotDir == "" {
		home, _ := os.UserHomeDir()
		cfg.ScreenshotDir = filepath.Join(home, ".aam", "screenshots")
	}
	if cfg.A11yPort > 0 && cfg.A11yAPKPath == "" {
		if path, err := helper.FindAPK(); err == nil {
			cfg.A11yAPKPath = path
		}
	}
	client := adb.New(cfg.ADBPath, cfg.Serial)
	client.Timeout = cfg.Timeout
	session := &Session{
		cfg:      cfg,
		adb:      client,
		serial:   cfg.Serial,
		elements: map[string]ui.Element{},
	}
	if cfg.TrackDevices {
		session.tracker = adb.StartDeviceTracker(context.Background())
	}
	return session
}

// ConfigureHelper enables the optional accessibility backend. autoInstall
// means the caller has explicit user consent to install/enable the helper APK
// on the current device if it is missing.
func (s *Session) ConfigureHelper(port int, autoInstall bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.A11yPort = port
	s.cfg.A11yAutoInstall = autoInstall
	s.cfg.A11yAPKPath = ""
	if port > 0 {
		if path, err := helper.FindAPK(); err == nil {
			s.cfg.A11yAPKPath = path
		}
	}
	s.closeHelper()
	s.helperUnavailableUntil = time.Time{}
	s.helperFailures = 0
}

func (s *Session) resetUI() {
	s.generation = 0
	s.dirty = false
	s.elements = map[string]ui.Element{}
	s.snapshot = nil
	s.snapshotAt = time.Time{}
	s.screen = ScreenInfo{}
	s.screenReady = false
	s.screenCheckedAt = time.Time{}
	s.uiTreeUnavailableUntil = time.Time{}
	s.uiautomatorAvailable = false
	s.lastTreeSource = ""
	s.closeHelper()
	s.helperUnavailableUntil = time.Time{}
	s.helperFailures = 0
}

func (s *Session) closeHelper() {
	if s.helper != nil {
		_ = s.helper.Close()
		s.helper = nil
	}
	s.helperSerial = ""
}

func (s *Session) ensureHelper(ctx context.Context) (*helper.Client, error) {
	if s.cfg.A11yPort <= 0 {
		return nil, fmt.Errorf("accessibility helper is disabled")
	}
	if time.Now().Before(s.helperUnavailableUntil) {
		return nil, fmt.Errorf("accessibility helper is temporarily unavailable")
	}
	if s.helper != nil && s.helperSerial == s.serial {
		return s.helper, nil
	}
	s.closeHelper()
	helperCtx := ctx
	if s.cfg.A11yAutoInstall {
		// Installing/enabling is a one-time setup action and can take longer
		// than a single snapshot's 5s budget. Do not let the snapshot context
		// cancel a half-finished install or the forward/dial that follows it.
		// Keep the cancel func outside the if block so helperCtx is not
		// shadowed and the forward/dial below use the same 90s setup budget.
		var setupCancel context.CancelFunc
		helperCtx, setupCancel = context.WithTimeout(context.Background(), 90*time.Second)
		defer setupCancel()
		if err := helper.Ensure(helperCtx, s.adb.WithSerial(s.serial), s.cfg.A11yAPKPath); err != nil {
			if helperCtx.Err() != nil {
				return nil, fmt.Errorf("CANCELLED: %w", helperCtx.Err())
			}
			s.helperFailed(err)
			return nil, err
		}
	}
	hostPortNumber, forwardErr := s.ensureHelperForward(helperCtx)
	if forwardErr != nil {
		s.helperFailed(forwardErr)
		return nil, forwardErr
	}
	hostPort := fmt.Sprintf("tcp:%d", hostPortNumber)
	devicePort := fmt.Sprintf("tcp:%d", helper.DefaultPort)
	var client *helper.Client
	var lastErr error
	for attempt := 0; attempt < 6; attempt++ {
		client, lastErr = helper.Dial(helperCtx, fmt.Sprintf("127.0.0.1:%d", hostPortNumber), 2*time.Second)
		if lastErr == nil {
			break
		}
		select {
		case <-helperCtx.Done():
			return nil, helperCtx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
	if lastErr != nil && s.cfg.A11yAutoInstall {
		// Android/MuMu can kill the accessibility process while leaving the
		// secure setting enabled. A plain dial then keeps failing until the
		// service is toggled; recover once before entering backoff.
		if rebindErr := helper.Rebind(helperCtx, s.adb.WithSerial(s.serial)); rebindErr == nil {
			_, _ = s.adb.WithSerial("").Run(helperCtx, "forward", "--remove", hostPort)
			if _, forwardErr := s.adb.WithSerial(s.serial).Run(helperCtx, "forward", hostPort, devicePort); forwardErr == nil {
				for attempt := 0; attempt < 3; attempt++ {
					client, lastErr = helper.Dial(helperCtx, fmt.Sprintf("127.0.0.1:%d", hostPortNumber), 2*time.Second)
					if lastErr == nil {
						break
					}
					select {
					case <-helperCtx.Done():
						return nil, helperCtx.Err()
					case <-time.After(300 * time.Millisecond):
					}
				}
			}
		}
	}
	if lastErr != nil {
		if helperCtx.Err() != nil {
			return nil, fmt.Errorf("CANCELLED: %w", helperCtx.Err())
		}
		s.helperFailed(lastErr)
		return nil, lastErr
	}
	s.helper = client
	s.helperSerial = s.serial
	s.helperFailures = 0
	return client, nil
}

func forwardListContainsPort(output string, port int) bool {
	token := fmt.Sprintf("tcp:%d", port)
	for _, field := range strings.Fields(output) {
		if field == token {
			return true
		}
	}
	return false
}

func freeLoopbackPort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}

func (s *Session) ensureHelperForward(ctx context.Context) (int, error) {
	devicePort := fmt.Sprintf("tcp:%d", helper.DefaultPort)
	hostPort := s.cfg.A11yPort
	if s.a11yHostPort > 0 {
		hostPort = s.a11yHostPort
	} else if hostPort > 0 {
		// Another IDE/MCP process may already own the configured host port.
		// Do not remove someone else's forward; allocate a private port.
		if output, err := s.adb.WithSerial("").Run(ctx, "forward", "--list"); err == nil &&
			forwardListContainsPort(output, hostPort) {
			hostPort = 0
		}
	}
	if hostPort <= 0 {
		next, err := freeLoopbackPort()
		if err != nil {
			return 0, err
		}
		hostPort = next
	}
	remove := func(port int) {
		_, _ = s.adb.WithSerial("").Run(ctx, "forward", "--remove", fmt.Sprintf("tcp:%d", port))
	}
	forward := func(port int) error {
		_, err := s.adb.WithSerial(s.serial).Run(ctx, "forward", fmt.Sprintf("tcp:%d", port), devicePort)
		return err
	}
	remove(hostPort)
	if err := forward(hostPort); err != nil {
		// The configured host port can be held by another IDE/MCP process.
		// Allocate a private loopback port and retry once.
		next, freeErr := freeLoopbackPort()
		if freeErr != nil {
			return 0, err
		}
		remove(next)
		if retryErr := forward(next); retryErr != nil {
			return 0, retryErr
		}
		hostPort = next
	}
	s.a11yHostPort = hostPort
	return hostPort, nil
}

func (s *Session) helperFailed(err error) {
	s.closeHelper()
	s.helperFailures++
	backoff := 5 * time.Second
	switch {
	case s.helperFailures >= 4:
		backoff = 5 * time.Minute
	case s.helperFailures >= 2:
		backoff = 30 * time.Second
	}
	s.helperUnavailableUntil = time.Now().Add(backoff)
}

// Close releases the optional helper connection and removes its adb forward.
func (s *Session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tracker != nil {
		s.tracker.Close()
		s.tracker = nil
	}
	s.closeHelper()
	port := s.a11yHostPort
	if port <= 0 {
		port = s.cfg.A11yPort
	}
	if port > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = s.adb.WithSerial("").Run(ctx, "forward", "--remove", fmt.Sprintf("tcp:%d", port))
	}
}

// verifyEmulatorSerial checks that the device is an emulator and is online.
// It uses the device list first and falls back to ro.kernel.qemu, which is the
// only reliable signal for emulators whose adb model string is not descriptive.
func (s *Session) verifyEmulatorSerial(ctx context.Context, serial string) error {
	return verifyEmulatorSerialWith(ctx, s.adb, serial)
}

func verifyEmulatorSerialWith(ctx context.Context, client *adb.Client, serial string) error {
	devices, err := client.WithSerial("").Devices(ctx)
	if err != nil {
		return err
	}
	for _, device := range devices {
		if device.Serial != serial {
			continue
		}
		if device.State != "device" {
			return fmt.Errorf("DEVICE_NOT_READY: %s is %s", serial, device.State)
		}
		qemu, qemuErr := client.WithSerial(serial).GetProp(ctx, "ro.kernel.qemu")
		if qemuErr == nil && strings.TrimSpace(qemu) == "1" {
			return nil
		}
		if adb.HasEmulatorIdentity(device) {
			return nil
		}
		// MuMu/LDPlayer and similar emulators do not always expose
		// ro.kernel.qemu. Inspect the full property set for vendor markers
		// instead of trusting a spoofable "emulator-" serial alone.
		if props, propsErr := client.WithSerial(serial).Shell(ctx, "getprop"); propsErr == nil {
			lower := strings.ToLower(props)
			for _, marker := range []string{
				"nemu", "mumu", "ldplayer", "bluestacks", "genymotion",
				"nox", "goldfish", "ranchu", "qemu.hw", "emulator",
			} {
				if strings.Contains(lower, marker) {
					return nil
				}
			}
		}
		return fmt.Errorf("DEVICE_NOT_SUPPORTED: v1 only supports Android emulators; %s looks like a real device", serial)
	}
	return fmt.Errorf("NO_DEVICE: serial %s not found", serial)
}

func (s *Session) ensureSerial(ctx context.Context) error {
	if s.serial != "" {
		// Re-verify periodically so a disconnected/replaced device cannot keep
		// using a stale serial forever. The check is cheap (adb devices) and is
		// skipped on the tap hot path inside the TTL.
		if s.serialVerified && time.Since(s.serialVerifiedAt) < 5*time.Second {
			return nil
		}
		if s.serialVerified && s.tracker != nil {
			if tracked, ok := s.tracker.Snapshot(); ok {
				for _, device := range tracked {
					if device.Serial == s.serial && device.State == "device" {
						s.serialVerified = true
						s.serialVerifiedAt = time.Now()
						return nil
					}
				}
			}
		}
		if err := s.verifyEmulatorSerial(ctx, s.serial); err != nil {
			s.serialVerified = false
			s.resetUI()
			return err
		}
		s.serialVerified = true
		s.serialVerifiedAt = time.Now()
		return nil
	}
	devices, err := s.listDevices(ctx, true)
	if err != nil {
		return err
	}
	for _, device := range devices {
		if device.State == "device" && device.Emulator {
			if err := s.verifyEmulatorSerial(ctx, device.Serial); err != nil {
				continue
			}
			s.serial = device.Serial
			s.adb = s.adb.WithSerial(device.Serial)
			s.serialVerified = true
			s.serialVerifiedAt = time.Now()
			return nil
		}
	}
	return fmt.Errorf("NO_DEVICE: no online Android emulator found")
}

func (s *Session) client() (*adb.Client, error) {
	if err := s.ensureSerial(context.Background()); err != nil {
		return nil, err
	}
	return s.adb.WithSerial(s.serial), nil
}

func (s *Session) listDevices(ctx context.Context, force bool) ([]adb.Device, error) {
	if !force && time.Since(s.devicesCached) < time.Second && s.devices != nil {
		return s.devices, nil
	}
	var devices []adb.Device
	if s.tracker != nil {
		if tracked, ok := s.tracker.Snapshot(); ok {
			known := map[string]adb.Device{}
			for _, device := range s.devices {
				known[device.Serial] = device
			}
			devices = make([]adb.Device, 0, len(tracked))
			for _, device := range tracked {
				if previous, exists := known[device.Serial]; exists {
					device.Product = previous.Product
					device.Model = previous.Model
					device.Device = previous.Device
					device.TransportID = previous.TransportID
					device.Emulator = device.Emulator || previous.Emulator
				}
				devices = append(devices, device)
			}
			// track-devices only carries serial/state. Enrich metadata once
			// from `devices -l`, then reuse it on later tracker snapshots.
			missingMetadata := false
			for _, device := range devices {
				if device.Model == "" && device.Product == "" {
					missingMetadata = true
					break
				}
			}
			if missingMetadata {
				if enriched, enrichErr := s.adb.WithSerial("").Devices(ctx); enrichErr == nil {
					bySerial := map[string]adb.Device{}
					for _, device := range enriched {
						bySerial[device.Serial] = device
					}
					for index := range devices {
						if metadata, ok := bySerial[devices[index].Serial]; ok {
							devices[index].Product = metadata.Product
							devices[index].Model = metadata.Model
							devices[index].Device = metadata.Device
							devices[index].TransportID = metadata.TransportID
							devices[index].Emulator = devices[index].Emulator || metadata.Emulator
						}
					}
				}
			}
			s.devices = devices
			s.devicesCached = time.Now()
			return devices, nil
		}
	}
	var err error
	devices, err = s.adb.WithSerial("").Devices(ctx)
	if err != nil {
		return nil, err
	}
	if devices == nil {
		devices = []adb.Device{}
	}
	s.devices = devices
	s.devicesCached = time.Now()
	return devices, nil
}

func (s *Session) ListDevices(ctx context.Context) ([]adb.Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listDevices(ctx, true)
}

// SelectedSerial returns the device serial selected for this session, or "".
func (s *Session) SelectedSerial() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.serial
}

func (s *Session) Select(ctx context.Context, serial string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	devices, err := s.listDevices(ctx, true)
	if err != nil {
		return nil, err
	}
	for _, device := range devices {
		if device.Serial == serial {
			if device.State != "device" {
				return nil, fmt.Errorf("DEVICE_NOT_READY: %s is %s", serial, device.State)
			}
			if !device.Emulator {
				return nil, fmt.Errorf("DEVICE_NOT_SUPPORTED: %s is not an Android emulator", serial)
			}
			if err := s.verifyEmulatorSerial(ctx, serial); err != nil {
				return nil, err
			}
			s.serial = serial
			s.adb = s.adb.WithSerial(serial)
			s.serialVerified = true
			s.serialVerifiedAt = time.Now()
			s.resetUI()
			s.screenReady = false
			return map[string]any{
				"serial": serial,
				"state":  device.State,
				"model":  device.Model,
			}, nil
		}
	}
	return nil, fmt.Errorf("NO_DEVICE: serial %s not found", serial)
}

func (s *Session) Connect(ctx context.Context, address string, timeout time.Duration) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	host, _, err := net.SplitHostPort(address)
	if err != nil || (host != "localhost" && host != "127.0.0.1" && host != "::1") {
		return nil, fmt.Errorf("PERMISSION_DENIED: v1 device.connect only allows loopback emulator addresses")
	}
	if err := s.adb.WithSerial("").Connect(ctx, address, timeout); err != nil {
		return nil, err
	}
	if err := s.verifyEmulatorSerial(ctx, address); err != nil {
		_, _ = s.adb.WithSerial("").Run(ctx, "disconnect", address)
		return nil, err
	}
	s.serial = address
	s.adb = s.adb.WithSerial(address)
	s.serialVerified = true
	s.serialVerifiedAt = time.Now()
	s.resetUI()
	return map[string]any{"serial": address, "connected": true}, nil
}

func (s *Session) AutoConnect(ctx context.Context) (map[string]any, error) {
	s.mu.Lock()
	adbClient := s.adb.WithSerial("")
	s.mu.Unlock()
	existing, _ := adbClient.Devices(ctx)
	for _, device := range existing {
		if device.State != "device" || !device.Emulator {
			continue
		}
		// ParseDevices treats all loopback serials as emulator candidates, so
		// the reuse path must run the same identity check as select/connect.
		// Otherwise an SSH/USB-forwarded real device could be adopted here.
		if verifyErr := verifyEmulatorSerialWith(ctx, adbClient, device.Serial); verifyErr != nil {
			continue
		}
		s.mu.Lock()
		s.serial = device.Serial
		s.adb = adbClient.WithSerial(device.Serial)
		s.serialVerified = true
		s.serialVerifiedAt = time.Now()
		s.resetUI()
		s.mu.Unlock()
		return map[string]any{
			"serial":    device.Serial,
			"connected": true,
			"reused":    true,
		}, nil
	}
	candidates := []string{
		"127.0.0.1:5554",
		"127.0.0.1:16384",
		"127.0.0.1:7555",
		"127.0.0.1:5555",
		"127.0.0.1:62001",
		"127.0.0.1:6555",
		"127.0.0.1:21503",
	}
	var attempted []string
	for _, address := range candidates {
		conn, err := net.DialTimeout("tcp", address, 250*time.Millisecond)
		if err != nil {
			continue
		}
		_ = conn.Close()
		attempted = append(attempted, address)
		if err := adbClient.Connect(ctx, address, 5*time.Second); err != nil {
			continue
		}
		if err := verifyEmulatorSerialWith(ctx, adbClient, address); err != nil {
			_, _ = adbClient.Run(ctx, "disconnect", address)
			continue
		}
		s.mu.Lock()
		s.serial = address
		s.adb = adbClient.WithSerial(address)
		s.serialVerified = true
		s.serialVerifiedAt = time.Now()
		s.resetUI()
		s.mu.Unlock()
		return map[string]any{
			"serial":    address,
			"connected": true,
			"attempted": attempted,
		}, nil
	}
	return nil, fmt.Errorf("NO_DEVICE: no running emulator found on common ADB ports; tried %s", strings.Join(attempted, ", "))
}

func (s *Session) Disconnect(ctx context.Context, serial string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if serial == "" {
		serial = s.serial
	}
	if serial == "" {
		return nil, fmt.Errorf("NO_DEVICE: no device selected")
	}
	output, err := s.adb.WithSerial("").Run(ctx, "disconnect", serial)
	if err != nil {
		return nil, err
	}
	if s.serial == serial {
		s.serial = ""
		s.serialVerified = false
		s.serialVerifiedAt = time.Time{}
		s.adb = s.adb.WithSerial("")
		s.resetUI()
	}
	return map[string]any{"serial": serial, "output": strings.TrimSpace(output)}, nil
}

func (s *Session) ScreenInfo(ctx context.Context) (ScreenInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureSerial(ctx); err != nil {
		return ScreenInfo{}, err
	}
	return s.screenInfo(ctx)
}

func (s *Session) screenInfo(ctx context.Context) (ScreenInfo, error) {
	if s.screenReady && time.Since(s.screenCheckedAt) < 10*time.Second {
		return s.screen, nil
	}
	client, err := s.client()
	if err != nil {
		return ScreenInfo{}, err
	}
	width, height, err := client.ScreenSize(ctx)
	if err != nil {
		return ScreenInfo{}, err
	}
	density, _ := client.Density(ctx)
	s.screen = ScreenInfo{Width: width, Height: height, Density: density}
	s.screenReady = true
	s.screenCheckedAt = time.Now()
	return s.screen, nil
}

func (s *Session) DeviceInfo(ctx context.Context) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureSerial(ctx); err != nil {
		return nil, err
	}
	client, err := s.client()
	if err != nil {
		return nil, err
	}
	screen, err := s.screenInfo(ctx)
	if err != nil {
		return nil, err
	}
	props := map[string]string{}
	for _, name := range []string{
		"ro.product.model", "ro.product.brand", "ro.build.version.release",
		"ro.build.version.sdk", "ro.kernel.qemu", "ro.product.cpu.abi",
	} {
		if value, err := client.GetProp(ctx, name); err == nil {
			props[name] = value
		}
	}
	return map[string]any{
		"serial": s.serial,
		"screen": screen,
		"props":  props,
	}, nil
}

func (s *Session) Snapshot(ctx context.Context, maxElements int, includeInvisible bool) (*SnapshotResult, error) {
	return s.SnapshotFiltered(ctx, maxElements, includeInvisible, false)
}

func (s *Session) SnapshotFiltered(ctx context.Context, maxElements int, includeInvisible, includeSystemUI bool) (*SnapshotResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotLocked(ctx, maxElements, includeInvisible, includeSystemUI)
}

func (s *Session) snapshotLocked(ctx context.Context, maxElements int, includeInvisible, includeSystemUI bool) (*SnapshotResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("CANCELLED: %w", err)
	}
	if err := s.ensureSerial(ctx); err != nil {
		return nil, err
	}
	client, err := s.client()
	if err != nil {
		return nil, err
	}
	var data []byte
	source := "uiautomator"
	// Helper install/enable/forward/dial is setup, not observation. Keep it
	// off the snapshot budget, then give the actual dump a full timeout.
	helperClient, helperErr := s.ensureHelper(ctx)
	ctx, cancel := withActionTimeout(ctx, snapshotTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("CANCELLED: %w", err)
	}
	if helperErr == nil {
		if xml, dumpErr := helperClient.Dump(ctx); dumpErr == nil {
			data = xml
			source = "a11y"
			s.lastTreeSource = "a11y"
		} else if ctx.Err() != nil {
			return nil, fmt.Errorf("CANCELLED: %w", ctx.Err())
		} else if !helper.IsOperationError(dumpErr) {
			// A reachable helper that rejects an operation is not a transport
			// failure; keep the connection and fall back to uiautomator.
			s.helperFailed(dumpErr)
		}
	}
	if data == nil {
		if time.Now().Before(s.uiTreeUnavailableUntil) {
			s.dirty = true
			return nil, fmt.Errorf("UI_HIERARCHY_UNAVAILABLE: uiautomator is unavailable on this device; using screenshot fallback")
		}
		var dumpErr error
		data, dumpErr = client.UIHierarchy(ctx)
		if dumpErr != nil {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("CANCELLED: %w", ctx.Err())
			}
			// A failed dump means we no longer know what is on screen. Do not let
			// an old snapshot stay tappable.
			s.dirty = true
			if isUITreeMissing(dumpErr) {
				s.uiautomatorAvailable = false
				// MuMu and similar emulators do not ship uiautomator. Avoid paying
				// two failed adb calls on every snapshot; retry after a short TTL.
				s.uiTreeUnavailableUntil = time.Now().Add(30 * time.Second)
			}
			return nil, dumpErr
		}
		s.uiTreeUnavailableUntil = time.Time{}
		s.uiautomatorAvailable = true
		s.lastTreeSource = "uiautomator"
	}
	if maxElements <= 0 {
		maxElements = s.cfg.MaxElements
	}
	screen, err := s.screenInfo(ctx)
	if err != nil {
		s.dirty = true
		return nil, err
	}
	nextGeneration := s.generation + 1
	snapshot, err := ui.Parse(data, nextGeneration, maxElements, includeInvisible, includeSystemUI)
	if err != nil {
		s.dirty = true
		return nil, err
	}
	// Commit only after parse and screen lookup succeed; a failed snapshot must
	// not advertise a new generation while the old element map remains live.
	s.generation = snapshot.Generation
	s.snapshot = snapshot
	s.snapshotAt = time.Now()
	s.elements = make(map[string]ui.Element, len(snapshot.Elements))
	for _, element := range snapshot.Elements {
		s.elements[element.Ref] = element
	}
	s.dirty = false
	return &SnapshotResult{
		Generation: snapshot.Generation,
		Screen:     screen,
		Elements:   snapshot.Elements,
		Truncated:  snapshot.Truncated,
		Stale:      false,
		Source:     source,
	}, nil
}

func (s *Session) Tap(ctx context.Context, ref string, generation, x, y int) (*TapResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("CANCELLED: %w", err)
	}
	return s.tapLocked(ctx, ref, generation, x, y, true)
}

func (s *Session) tapLocked(ctx context.Context, ref string, generation, x, y int, invalidate bool) (*TapResult, error) {
	if err := s.ensureSerial(ctx); err != nil {
		return nil, err
	}
	client, err := s.client()
	if err != nil {
		return nil, err
	}
	if ref != "" {
		if s.snapshot == nil || s.dirty {
			return nil, fmt.Errorf("STALE_REF: UI changed; call ui.snapshot again")
		}
		if generation == 0 {
			return nil, fmt.Errorf("INVALID_ARGUMENT: generation is required when tapping by ref")
		}
		if generation != s.generation {
			return nil, fmt.Errorf("STALE_REF: generation %d is not current generation %d", generation, s.generation)
		}
		if s.snapshotAt.IsZero() || time.Since(s.snapshotAt) > snapshotTTL {
			return nil, fmt.Errorf("STALE_REF: snapshot is older than %s; call ui.snapshot again", snapshotTTL)
		}
		element, ok := s.elements[ref]
		if !ok {
			return nil, fmt.Errorf("ELEMENT_NOT_FOUND: ref %s", ref)
		}
		x, y = element.Center()
	}
	if x < 0 || y < 0 {
		return nil, fmt.Errorf("INVALID_ARGUMENT: tap coordinates must be non-negative")
	}
	// Resolve/install the helper before starting the action budget so a slow
	// setup cannot consume the tap timeout. The action still derives from the
	// caller context and is cancelled if the caller cancels.
	clientHelper, helperErr := s.ensureHelper(ctx)
	ctx, cancel := withActionTimeout(ctx, tapTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("CANCELLED: %w", err)
	}
	if helperErr == nil {
		if tapErr := clientHelper.Tap(ctx, x, y); tapErr == nil {
			if invalidate {
				s.dirty = true
			}
			return &TapResult{
				Serial: s.serial, Ref: ref, X: x, Y: y,
				Generation: s.generation, Stale: true,
			}, nil
		} else if ctx.Err() != nil {
			return nil, fmt.Errorf("CANCELLED: %w", ctx.Err())
		} else if !helper.IsOperationError(tapErr) {
			s.helperFailed(tapErr)
		}
	}
	if _, err := client.Shell(ctx, "input", "tap", strconv.Itoa(x), strconv.Itoa(y)); err != nil {
		// The tap may have reached the device before the adb call failed.
		s.dirty = true
		return nil, err
	}
	if invalidate {
		s.dirty = true
	}
	return &TapResult{
		Serial:     s.serial,
		Ref:        ref,
		X:          x,
		Y:          y,
		Generation: s.generation,
		Stale:      true,
	}, nil
}

func (s *Session) Type(ctx context.Context, text string, clear bool) (map[string]any, error) {
	return s.TypeAt(ctx, text, clear, "", 0)
}

// TypeAt optionally focuses an element ref before typing. This avoids
// multi-column form fields sending text to whichever input happened to have
// focus previously.
func (s *Session) TypeAt(ctx context.Context, text string, clear bool, ref string, generation int) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("CANCELLED: %w", err)
	}
	return s.typeLocked(ctx, text, clear, ref, generation)
}

func (s *Session) typeLocked(ctx context.Context, text string, clear bool, ref string, generation int) (map[string]any, error) {
	if err := s.ensureSerial(ctx); err != nil {
		return nil, err
	}
	if ref != "" {
		if _, err := s.tapLocked(ctx, ref, generation, 0, 0, false); err != nil {
			return nil, err
		}
	}
	if text == "" && !clear {
		return map[string]any{"typed": 0, "serial": s.serial}, nil
	}
	if !utf8.ValidString(text) {
		return nil, fmt.Errorf("INVALID_ARGUMENT: text is not valid UTF-8")
	}
	if utf8.RuneCountInString(text) > 1024 {
		return nil, fmt.Errorf("INVALID_ARGUMENT: text exceeds 1024 characters")
	}
	hasNonASCII := false
	for _, char := range text {
		if char < 32 {
			return nil, fmt.Errorf("INVALID_ARGUMENT: control character %q is not allowed in text", char)
		}
		if char > 126 {
			hasNonASCII = true
		}
	}
	client, err := s.client()
	if err != nil {
		return nil, err
	}
	// The accessibility helper can set arbitrary CharSequence text (including
	// Unicode) and can replace a focused field atomically. Use it for Unicode
	// and for clear=true; pure ASCII append keeps the ADB input semantics.
	// Resolve/setup the helper before starting the action budget. Pure ASCII
	// append does not need it and must not pay for a helper connection.
	var clientHelper *helper.Client
	var helperErr error
	if clear || hasNonASCII {
		clientHelper, helperErr = s.ensureHelper(ctx)
	} else {
		helperErr = fmt.Errorf("accessibility helper not required")
	}
	ctx, cancel := withActionTimeout(ctx, typeTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("CANCELLED: %w", err)
	}
	if clear || hasNonASCII {
		if helperErr == nil {
			var setErr error
			if clear {
				setErr = clientHelper.SetText(ctx, text)
			} else {
				setErr = clientHelper.AppendText(ctx, text)
			}
			if setErr == nil {
				s.dirty = true
				return map[string]any{"serial": s.serial, "typed": len(text), "generation": s.generation, "stale": true}, nil
			}
			if ctx.Err() != nil {
				return nil, fmt.Errorf("CANCELLED: %w", ctx.Err())
			}
			if !helper.IsOperationError(setErr) {
				s.helperFailed(setErr)
			}
			if hasNonASCII {
				return nil, fmt.Errorf("INPUT_FAILED: accessibility helper could not set text: %w", setErr)
			}
			// ASCII clear can still fall back to ADB.
		} else if hasNonASCII {
			return nil, fmt.Errorf("UNSUPPORTED_UNICODE: install the a11y helper for Unicode input, or use printable ASCII")
		}
	}
	if strings.Contains(text, "%s") {
		return nil, fmt.Errorf("INVALID_ARGUMENT: literal %%s is reserved by Android input text; use a helper for this text")
	}
	// Mark stale before mutating: if clear/text fails halfway, old refs must not
	// remain tappable against a partially edited screen.
	s.dirty = true
	if clear {
		if err := clearFocusedText(ctx, client, len(text)+32); err != nil {
			return nil, err
		}
	}
	if text != "" {
		encoded := strings.ReplaceAll(text, " ", "%s")
		// adb shell joins argv into a device-side shell command. Quote the text
		// so shells do not reparse %, quotes, globs or separators.
		if _, err := client.Shell(ctx, "input", "text", shellQuote(encoded)); err != nil {
			return nil, err
		}
	}
	return map[string]any{"serial": s.serial, "typed": len(text), "generation": s.generation, "stale": true}, nil
}

func clearFocusedText(ctx context.Context, client *adb.Client, fallback int) error {
	// Android 13+ supports keycombination; select all and delete is the only
	// way to reliably clear a field without knowing its current length.
	if _, err := client.Shell(ctx, "input", "keycombination", "KEYCODE_CTRL_LEFT", "KEYCODE_A"); err == nil {
		if _, err := client.Shell(ctx, "input", "keyevent", "KEYCODE_DEL"); err == nil {
			return nil
		}
	}
	if fallback < 1 {
		fallback = 1
	}
	if fallback > 512 {
		fallback = 512
	}
	// Batch keycodes into one adb call per chunk instead of one process per key.
	for remaining := fallback; remaining > 0; {
		n := remaining
		if n > 128 {
			n = 128
		}
		args := []string{"input", "keyevent"}
		for i := 0; i < n; i++ {
			args = append(args, "67")
		}
		if _, err := client.Shell(ctx, args...); err != nil {
			return err
		}
		remaining -= n
	}
	return nil
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

// withActionTimeout starts an action budget from the caller's context. Setup
// work (helper install/forward/dial) is deliberately done before this call so
// it cannot consume the action timeout.
func withActionTimeout(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, timeout)
}

func (s *Session) Key(ctx context.Context, key string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keyLocked(ctx, key)
}

func (s *Session) keyLocked(ctx context.Context, key string) (map[string]any, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("CANCELLED: %w", err)
	}
	if err := s.ensureSerial(ctx); err != nil {
		return nil, err
	}
	if !validKey(key) {
		return nil, fmt.Errorf("INVALID_ARGUMENT: key must be a KEYCODE_* value")
	}
	client, err := s.client()
	if err != nil {
		return nil, err
	}
	globalName := ""
	switch key {
	case "KEYCODE_BACK":
		globalName = "back"
	case "KEYCODE_HOME":
		globalName = "home"
	case "KEYCODE_APP_SWITCH":
		globalName = "recents"
	}
	if globalName != "" {
		helperClient, helperErr := s.ensureHelper(ctx)
		opCtx, cancel := withActionTimeout(ctx, keyTimeout)
		defer cancel()
		if helperErr == nil {
			if actionErr := helperClient.GlobalAction(opCtx, globalName); actionErr == nil {
				s.dirty = true
				return map[string]any{"serial": s.serial, "key": key, "source": "a11y", "stale": true}, nil
			} else if opCtx.Err() != nil {
				return nil, fmt.Errorf("CANCELLED: %w", opCtx.Err())
			} else if !helper.IsOperationError(actionErr) {
				s.helperFailed(actionErr)
			}
		}
		if _, err := client.Shell(opCtx, "input", "keyevent", key); err != nil {
			s.dirty = true
			return nil, err
		}
		s.dirty = true
		return map[string]any{"serial": s.serial, "key": key, "source": "adb", "stale": true}, nil
	}
	opCtx, cancel := withActionTimeout(ctx, keyTimeout)
	defer cancel()
	s.dirty = true
	if _, err := client.Shell(opCtx, "input", "keyevent", key); err != nil {
		return nil, err
	}
	return map[string]any{"serial": s.serial, "key": key, "stale": true}, nil
}

func (s *Session) Swipe(ctx context.Context, x1, y1, x2, y2, durationMS int) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("CANCELLED: %w", err)
	}
	if err := s.ensureSerial(ctx); err != nil {
		return nil, err
	}
	if durationMS <= 0 {
		durationMS = 300
	}
	client, err := s.client()
	if err != nil {
		return nil, err
	}
	if err := s.swipeLocked(ctx, client, x1, y1, x2, y2, durationMS); err != nil {
		return nil, err
	}
	s.dirty = true
	return map[string]any{"serial": s.serial, "x1": x1, "y1": y1, "x2": x2, "y2": y2, "stale": true}, nil
}

func (s *Session) swipeLocked(ctx context.Context, client *adb.Client, x1, y1, x2, y2, durationMS int) error {
	clientHelper, helperErr := s.ensureHelper(ctx)
	ctx, cancel := withActionTimeout(ctx, swipeTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("CANCELLED: %w", err)
	}
	if helperErr == nil {
		if swipeErr := clientHelper.Swipe(ctx, x1, y1, x2, y2, durationMS); swipeErr == nil {
			return nil
		} else if ctx.Err() != nil {
			return fmt.Errorf("CANCELLED: %w", ctx.Err())
		} else if !helper.IsOperationError(swipeErr) {
			s.helperFailed(swipeErr)
		}
	}
	_, err := client.Shell(ctx, "input", "swipe",
		strconv.Itoa(x1), strconv.Itoa(y1), strconv.Itoa(x2), strconv.Itoa(y2),
		strconv.Itoa(durationMS))
	return err
}

func (s *Session) scrollLocked(ctx context.Context, direction string) (map[string]any, error) {
	screen, err := s.screenInfo(ctx)
	if err != nil {
		return nil, err
	}
	client, err := s.client()
	if err != nil {
		return nil, err
	}
	centerX, centerY := screen.Width/2, screen.Height/2
	var x1, y1, x2, y2 int
	switch strings.ToLower(direction) {
	case "down":
		x1, y1, x2, y2 = centerX, screen.Height*8/10, centerX, screen.Height*2/10
	case "up":
		x1, y1, x2, y2 = centerX, screen.Height*2/10, centerX, screen.Height*8/10
	case "left":
		x1, y1, x2, y2 = screen.Width*8/10, centerY, screen.Width*2/10, centerY
	case "right":
		x1, y1, x2, y2 = screen.Width*2/10, centerY, screen.Width*8/10, centerY
	default:
		return nil, fmt.Errorf("INVALID_ARGUMENT: direction must be up, down, left, or right")
	}
	if err := s.swipeLocked(ctx, client, x1, y1, x2, y2, 300); err != nil {
		return nil, err
	}
	s.dirty = true
	return map[string]any{"serial": s.serial, "direction": direction, "x1": x1, "y1": y1, "x2": x2, "y2": y2, "stale": true}, nil
}

func (s *Session) Wait(ctx context.Context, ms int, foreground string) (map[string]any, error) {
	return s.WaitFor(ctx, ms, foreground, "", "", "", false)
}

func (s *Session) WaitFor(ctx context.Context, ms int, foreground, text, resourceID, goneText string, includeSystemUI bool) (map[string]any, error) {
	hasCondition := text != "" || resourceID != "" || goneText != ""
	if !hasCondition && foreground == "" {
		if ms > maxWaitMS {
			ms = maxWaitMS
		}
		if ms > 0 {
			timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
		return map[string]any{"waited_ms": ms}, nil
	}
	if !hasCondition && foreground != "" {
		return s.waitForeground(ctx, ms, foreground)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.waitLocked(ctx, ms, foreground, text, resourceID, goneText, includeSystemUI)
}

func (s *Session) waitForeground(ctx context.Context, ms int, foreground string) (map[string]any, error) {
	if ms <= 0 || ms > maxWaitMS {
		ms = 10000
	}
	start := time.Now()
	deadline := start.Add(time.Duration(ms) * time.Millisecond)
	for {
		s.mu.Lock()
		current, err := s.foregroundLocked(ctx)
		s.mu.Unlock()
		if err == nil && current == foreground {
			return map[string]any{
				"waited_ms":  int(time.Since(start).Milliseconds()),
				"foreground": foreground,
			}, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("TIMEOUT: foreground package did not become %s", foreground)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (s *Session) waitLocked(ctx context.Context, ms int, foreground, text, resourceID, goneText string, includeSystemUI bool) (map[string]any, error) {
	if ms > maxWaitMS {
		ms = maxWaitMS
	}
	hasCondition := text != "" || resourceID != "" || goneText != ""
	if hasCondition {
		if ms <= 0 {
			ms = 10000
		}
		deadline := time.Now().Add(time.Duration(ms) * time.Millisecond)
		for {
			snapshot, err := s.snapshotLocked(ctx, 0, false, includeSystemUI)
			if err != nil {
				return nil, err
			}
			hasText := text == ""
			hasResource := resourceID == ""
			hasGone := true // absence is satisfied until a matching element is found
			for _, element := range snapshot.Elements {
				haystack := strings.ToLower(element.Text + " " + element.Desc + " " + element.ResourceID)
				if text != "" && strings.Contains(haystack, strings.ToLower(text)) {
					hasText = true
				}
				if resourceID != "" && strings.Contains(strings.ToLower(element.ResourceID), strings.ToLower(resourceID)) {
					hasResource = true
				}
				if goneText != "" && strings.Contains(haystack, strings.ToLower(goneText)) {
					hasGone = false
				}
			}
			// A screenshot fallback has no element list; do not treat that as
			// "gone" just because the tree was unavailable.
			if goneText != "" && snapshot.Source == "screenshot" && len(snapshot.Elements) == 0 {
				hasGone = false
			}
			if hasText && hasResource && hasGone {
				return map[string]any{
					"waited_ms":   ms - int(time.Until(deadline).Milliseconds()),
					"generation":  snapshot.Generation,
					"matched":     true,
					"text":        text,
					"resource_id": resourceID,
					"gone_text":   goneText,
				}, nil
			}
			if time.Now().After(deadline) {
				return nil, fmt.Errorf("TIMEOUT: UI condition was not met within %dms", ms)
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(120 * time.Millisecond):
			}
		}
	}
	if ms > 0 {
		timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	if foreground == "" {
		return map[string]any{"waited_ms": ms}, nil
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		current, err := s.foregroundLocked(ctx)
		if err == nil && current == foreground {
			return map[string]any{"waited_ms": ms, "foreground": foreground}, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	return nil, fmt.Errorf("TIMEOUT: foreground package did not become %s", foreground)
}

func (s *Session) foregroundLocked(ctx context.Context) (string, error) {
	if clientHelper, helperErr := s.ensureHelper(ctx); helperErr == nil {
		if packageName, err := clientHelper.Foreground(ctx); err == nil {
			return packageName, nil
		} else if ctx.Err() != nil {
			return "", ctx.Err()
		} else if !helper.IsOperationError(err) {
			s.helperFailed(err)
		}
	}
	client, err := s.client()
	if err != nil {
		return "", err
	}
	return client.ForegroundPackage(ctx)
}

func (s *Session) Batch(ctx context.Context, steps []BatchStep) (*BatchOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("CANCELLED: %w", err)
	}
	if err := s.ensureSerial(ctx); err != nil {
		return nil, err
	}
	if s.cfg.A11yPort > 0 {
		// Prepare the helper before starting the batch budget; a first-time
		// install/enable must not consume the batch's own 60s window.
		_, _ = s.ensureHelper(ctx)
	}
	ctx, cancel := context.WithTimeout(ctx, batchTimeout)
	defer cancel()
	if len(steps) > 50 {
		return nil, fmt.Errorf("INVALID_ARGUMENT: batch supports at most 50 steps")
	}
	output := &BatchOutput{Results: make([]BatchResult, 0, len(steps))}
	// Seed from the pre-batch state. A wait-only or failed batch must not clear
	// a dirty flag set by an earlier tap/type/swipe.
	mutatedSinceSnapshot := s.dirty
	for index, step := range steps {
		if err := ctx.Err(); err != nil {
			output.Results = append(output.Results, BatchResult{
				Index: index, Action: step.Action, Error: "CANCELLED: " + err.Error(),
			})
			output.StoppedAt = index
			break
		}
		result := BatchResult{Index: index, Action: step.Action}
		switch step.Action {
		case "snapshot":
			snapshot, err := s.snapshotLocked(ctx, step.MaxElements, step.IncludeInvisible, step.IncludeSystemUI)
			if err != nil {
				result.Error = err.Error()
				// snapshotLocked marks the session dirty on failure; keep the
				// batch-local flag in sync so the final assignment cannot clear it.
				mutatedSinceSnapshot = true
			} else {
				result.OK = true
				result.Snapshot = snapshot
				output.Snapshot = snapshot
				mutatedSinceSnapshot = false
			}
		case "tap":
			if step.Ref != "" {
				if mutatedSinceSnapshot {
					result.Error = "STALE_REF: a mutating step happened after the last snapshot"
					break
				}
				if step.X != nil || step.Y != nil {
					result.Error = "INVALID_ARGUMENT: pass ref or x/y, not both"
					break
				}
			} else {
				if step.X == nil || step.Y == nil {
					result.Error = "INVALID_ARGUMENT: x and y are required for coordinate taps"
					break
				}
			}
			x, y := 0, 0
			if step.X != nil {
				x = *step.X
			}
			if step.Y != nil {
				y = *step.Y
			}
			generation := step.Generation
			if step.Ref != "" && generation == 0 {
				// In a batch, 0 means "use the latest snapshot taken by this
				// batch" (or the current session snapshot). This makes the
				// natural [snapshot, tap ref] flow usable without guessing
				// generation+1.
				generation = s.generation
			}
			tap, err := s.tapLocked(ctx, step.Ref, generation, x, y, false)
			if err != nil {
				result.Error = err.Error()
				// A failed tap may still have reached the device. Keep refs
				// invalid unless the failure was a pure validation error.
				if !isPureInputError(err) {
					mutatedSinceSnapshot = true
				}
			} else {
				result.OK = true
				result.Tap = tap
				mutatedSinceSnapshot = true
			}
		case "type":
			if step.Ref != "" && mutatedSinceSnapshot {
				result.Error = "STALE_REF: a mutating step happened after the last snapshot"
				break
			}
			wasDirty := s.dirty
			typeGeneration := step.Generation
			if step.Ref != "" && typeGeneration == 0 {
				typeGeneration = s.generation
			}
			_, err := s.typeLocked(ctx, step.Text, step.Clear, step.Ref, typeGeneration)
			result.OK = err == nil
			if err != nil {
				result.Error = err.Error()
				// typeLocked marks dirty only after validation and before
				// sending input. A validation-only failure must not invalidate
				// the just-taken snapshot.
				if s.dirty && !wasDirty {
					mutatedSinceSnapshot = true
				}
			} else {
				mutatedSinceSnapshot = true
			}
		case "key":
			_, err := s.keyLocked(ctx, step.Key)
			result.OK = err == nil
			if err != nil {
				result.Error = err.Error()
				if !isPureInputError(err) {
					mutatedSinceSnapshot = true
				}
			} else {
				mutatedSinceSnapshot = true
			}
		case "swipe":
			if step.X1 == nil || step.Y1 == nil || step.X2 == nil || step.Y2 == nil {
				result.Error = "INVALID_ARGUMENT: x1, y1, x2 and y2 are required"
				break
			}
			client, err := s.client()
			if err != nil {
				result.Error = err.Error()
			} else {
				duration := step.DurationMS
				if duration <= 0 {
					duration = 300
				}
				if err := s.swipeLocked(ctx, client, *step.X1, *step.Y1, *step.X2, *step.Y2, duration); err != nil {
					result.Error = err.Error()
					mutatedSinceSnapshot = true
				} else {
					result.OK = true
					mutatedSinceSnapshot = true
				}
			}
		case "scroll":
			direction := step.Direction
			if direction == "" {
				direction = step.Text
			}
			_, err := s.scrollLocked(ctx, direction)
			result.OK = err == nil
			if err != nil {
				result.Error = err.Error()
			} else {
				mutatedSinceSnapshot = true
			}
		case "wait":
			outputWait, err := s.waitLocked(ctx, step.MS, step.Foreground, step.Text, step.ResourceID, step.GoneText, step.IncludeSystemUI)
			if err != nil {
				result.Error = err.Error()
			} else {
				result.OK = true
				result.Generation = s.generation
				_ = outputWait
			}
		default:
			result.Error = fmt.Sprintf("UNSUPPORTED: batch action %q", step.Action)
		}
		result.Generation = s.generation
		output.Results = append(output.Results, result)
		if result.Error != "" {
			output.StoppedAt = index
			break
		}
	}
	output.Completed = len(output.Results) == len(steps)
	for _, result := range output.Results {
		if result.Error != "" {
			output.Completed = false
			break
		}
	}
	s.dirty = mutatedSinceSnapshot
	output.Generation = s.generation
	output.Stale = s.dirty
	return output, nil
}

func (s *Session) Capture(ctx context.Context) (*CaptureResult, error) {
	return s.CaptureWithWidth(ctx, 0)
}

func (s *Session) CaptureWithWidth(ctx context.Context, maxWidth int) (*CaptureResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("CANCELLED: %w", err)
	}
	if err := s.ensureSerial(ctx); err != nil {
		return nil, err
	}
	client, err := s.client()
	if err != nil {
		return nil, err
	}
	// The a11y helper can take a screenshot through AccessibilityService
	// (Android 11+) and downscale on-device; this avoids the ~1.2s
	// `screencap -p` transfer on MuMu. Fall back to ADB when unavailable.
	helperClient, helperErr := s.ensureHelper(ctx)
	ctx, cancel := withActionTimeout(ctx, captureTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("CANCELLED: %w", err)
	}
	var data []byte
	source := "adb"
	if helperErr == nil {
		data, err = helperClient.Screenshot(ctx, maxWidth)
		if err == nil && isNearlyBlackPNG(data) {
			// Some emulators return a black HardwareBuffer from
			// AccessibilityService.takeScreenshot even while the display is
			// on. Do not ship a misleading black screenshot; fall back to
			// screencap, which reads the real frame.
			data = nil
			source = "adb"
		} else if err == nil {
			source = "a11y"
		} else if ctx.Err() != nil {
			return nil, fmt.Errorf("CANCELLED: %w", ctx.Err())
		} else if !helper.IsOperationError(err) {
			s.helperFailed(err)
		}
	}
	imageWidth, imageHeight := pngDimensions(data)
	if data == nil {
		data, err = client.ExecOut(ctx, "screencap", "-p")
		if err != nil {
			return nil, err
		}
		if resized, width, height, resizeErr := resizePNG(data, maxWidth); resizeErr == nil {
			data = resized
			imageWidth, imageHeight = width, height
		}
	}
	if err := os.MkdirAll(s.cfg.ScreenshotDir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(s.cfg.ScreenshotDir, fmt.Sprintf("screen-%d.png", time.Now().UnixNano()))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return nil, err
	}
	screen, _ := s.screenInfo(ctx)
	return &CaptureResult{
		Path:        path,
		MIME:        "image/png",
		Bytes:       len(data),
		Data:        data,
		Serial:      s.serial,
		Screen:      screen,
		ImageWidth:  imageWidth,
		ImageHeight: imageHeight,
		Source:      source,
		Generation:  s.generation,
		Stale:       s.dirty,
	}, nil
}

func (s *Session) LogTail(ctx context.Context, lines int, tag, contains string, crash bool) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureSerial(ctx); err != nil {
		return nil, err
	}
	if lines <= 0 {
		lines = 200
	}
	if lines > 2000 {
		lines = 2000
	}
	client, err := s.client()
	if err != nil {
		return nil, err
	}
	args := []string{"logcat", "-d", "-t", strconv.Itoa(lines)}
	if crash {
		args = []string{"logcat", "-b", "crash", "-d", "-t", strconv.Itoa(lines)}
	}
	output, err := client.Shell(ctx, args...)
	if err != nil {
		return nil, err
	}
	const maxLogBytes = 64 * 1024
	byteTruncated := false
	if len(output) > maxLogBytes {
		output = output[:maxLogBytes]
		if cut := strings.LastIndexByte(output, '\n'); cut >= 0 {
			output = output[:cut]
		}
		byteTruncated = true
	}
	var rawLines []string
	if trimmed := strings.TrimRight(output, "\n"); trimmed != "" {
		rawLines = strings.Split(trimmed, "\n")
	}
	filtered := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		if tag != "" && !strings.Contains(line, tag) {
			continue
		}
		if contains != "" && !strings.Contains(line, contains) {
			continue
		}
		filtered = append(filtered, line)
	}
	return map[string]any{
		"serial":    s.serial,
		"crash":     crash,
		"lines":     filtered,
		"count":     len(filtered),
		"truncated": byteTruncated || len(rawLines) >= lines,
	}, nil
}

func (s *Session) ListApps(ctx context.Context, includeSystem bool) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureSerial(ctx); err != nil {
		return nil, err
	}
	client, err := s.client()
	if err != nil {
		return nil, err
	}
	args := []string{"pm", "list", "packages"}
	if !includeSystem {
		args = append(args, "-3")
	}
	output, err := client.Shell(ctx, args...)
	if err != nil {
		return nil, err
	}
	packages := []string{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "package:") {
			packages = append(packages, strings.TrimPrefix(line, "package:"))
		}
	}
	return map[string]any{"serial": s.serial, "packages": packages, "count": len(packages)}, nil
}

func (s *Session) AppInfo(ctx context.Context, packageName string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if packageName == "" {
		return nil, fmt.Errorf("INVALID_ARGUMENT: package is required")
	}
	if !validPackage(packageName) {
		return nil, fmt.Errorf("INVALID_ARGUMENT: invalid package name")
	}
	if err := s.ensureSerial(ctx); err != nil {
		return nil, err
	}
	client, err := s.client()
	if err != nil {
		return nil, err
	}
	output, err := client.Shell(ctx, "dumpsys", "package", packageName)
	if err != nil {
		return nil, err
	}
	info := map[string]any{"serial": s.serial, "package": packageName}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		for _, key := range []string{"versionName=", "versionCode=", "codePath=", "resourcePath="} {
			if strings.HasPrefix(line, key) {
				info[strings.TrimSuffix(key, "=")] = strings.TrimSpace(strings.TrimPrefix(line, key))
			}
		}
	}
	if len(info) == 2 {
		info["raw"] = truncateText(output, 8000)
	}
	return info, nil
}

func (s *Session) Install(ctx context.Context, apkPath string) (map[string]any, error) {
	s.mu.Lock()
	if !s.cfg.AllowInstall {
		s.mu.Unlock()
		return nil, fmt.Errorf("PERMISSION_DENIED: app.install is disabled; start aam-mcp with --allow-install")
	}
	if err := s.ensureSerial(ctx); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	info, err := os.Stat(apkPath)
	if err != nil || info.IsDir() {
		s.mu.Unlock()
		return nil, fmt.Errorf("INVALID_ARGUMENT: APK not found: %s", apkPath)
	}
	client, err := s.client()
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	serial := s.serial
	s.mu.Unlock()
	// Install can take minutes; do not hold the session lock across it.
	output, err := client.WithTimeout(installTimeout).Run(ctx, "install", "-r", apkPath)
	if err != nil {
		return nil, err
	}
	return map[string]any{"serial": serial, "apk": apkPath, "output": strings.TrimSpace(output)}, nil
}

func (s *Session) LaunchApp(ctx context.Context, packageName, activity string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !validPackage(packageName) {
		return nil, fmt.Errorf("INVALID_ARGUMENT: invalid package name")
	}
	if activity != "" {
		component := packageName + "/" + activity
		if !validComponent(component) {
			return nil, fmt.Errorf("INVALID_ARGUMENT: invalid activity component")
		}
		if err := s.ensureSerial(ctx); err != nil {
			return nil, err
		}
		client, err := s.client()
		if err != nil {
			return nil, err
		}
		output, err := client.Shell(ctx, "am", "start", "-n", shellQuote(component))
		if err != nil {
			return nil, err
		}
		trimmed := strings.TrimSpace(output)
		if strings.Contains(trimmed, "Error:") || strings.Contains(trimmed, "Error type ") {
			return nil, fmt.Errorf("APP_LAUNCH_FAILED: %s", trimmed)
		}
		s.dirty = true
		return map[string]any{
			"serial":    s.serial,
			"package":   packageName,
			"component": component,
			"output":    trimmed,
		}, nil
	}
	if err := s.ensureSerial(ctx); err != nil {
		return nil, err
	}
	client, err := s.client()
	if err != nil {
		return nil, err
	}
	component, resolveErr := client.ResolveLauncher(ctx, packageName)
	if resolveErr == nil && component != "" {
		if !validComponent(component) {
			return nil, fmt.Errorf("APP_LAUNCH_FAILED: resolve-activity returned unsafe component %q", component)
		}
		output, startErr := client.Shell(ctx, "am", "start", "-n", shellQuote(component))
		if startErr == nil {
			s.dirty = true
			return map[string]any{
				"serial":    s.serial,
				"package":   packageName,
				"component": component,
				"output":    strings.TrimSpace(output),
			}, nil
		}
	}
	output, err := client.Shell(ctx, "monkey", "-p", packageName,
		"-c", "android.intent.category.LAUNCHER", "1")
	if err != nil {
		if resolveErr != nil {
			return nil, resolveErr
		}
		return nil, err
	}
	if strings.Contains(output, "No activities found") {
		return nil, fmt.Errorf("APP_LAUNCH_FAILED: no launcher activity for %s", packageName)
	}
	s.dirty = true
	return map[string]any{"serial": s.serial, "package": packageName, "output": strings.TrimSpace(output)}, nil
}

func (s *Session) StopApp(ctx context.Context, packageName string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !validPackage(packageName) {
		return nil, fmt.Errorf("INVALID_ARGUMENT: invalid package name")
	}
	if err := s.ensureSerial(ctx); err != nil {
		return nil, err
	}
	client, err := s.client()
	if err != nil {
		return nil, err
	}
	if _, err := client.Shell(ctx, "am", "force-stop", packageName); err != nil {
		return nil, err
	}
	s.dirty = true
	return map[string]any{"serial": s.serial, "package": packageName, "stopped": true}, nil
}

func (s *Session) Foreground(ctx context.Context) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureSerial(ctx); err != nil {
		return nil, err
	}
	packageName, err := s.foregroundLocked(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{"serial": s.serial, "package": packageName}, nil
}

func (s *Session) uiBackends() []string {
	backends := make([]string, 0, 3)
	if s.cfg.A11yPort > 0 {
		backends = append(backends, "a11y")
	}
	if s.uiautomatorAvailable {
		backends = append(backends, "uiautomator")
	}
	return append(backends, "screenshot")
}

func (s *Session) preferredBackend() string {
	if s.helper != nil {
		return "a11y"
	}
	if s.uiautomatorAvailable {
		return "uiautomator"
	}
	return "screenshot"
}

func (s *Session) Status(ctx context.Context) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	version, versionErr := s.adb.WithSerial("").Version(ctx)
	devices, devicesErr := s.listDevices(ctx, false)
	status := map[string]any{
		"adb_path":              s.cfg.ADBPath,
		"adb_version":           version,
		"serial":                s.serial,
		"device_verified":       s.serialVerified,
		"ui_tree":               time.Now().After(s.uiTreeUnavailableUntil),
		"a11y_port":             s.cfg.A11yPort,
		"a11y_host_port":        s.a11yHostPort,
		"device_tracker":        s.tracker != nil,
		"device_tracker_ready":  s.tracker != nil && s.tracker.Ready(),
		"a11y_configured":       s.cfg.A11yPort > 0,
		"a11y_connected":        s.helper != nil,
		"a11y_auto_install":     s.cfg.A11yAutoInstall,
		"ui_backends":           s.uiBackends(),
		"preferred_backend":     s.preferredBackend(),
		"last_tree_source":      s.lastTreeSource,
		"uiautomator_available": s.uiautomatorAvailable,
		"generation":            s.generation,
		"stale":                 s.dirty,
		"devices":               devices,
	}
	if versionErr != nil {
		status["adb_error"] = versionErr.Error()
	}
	if devicesErr != nil {
		status["devices_error"] = devicesErr.Error()
	}
	return status, nil
}

func (s *Session) Reset() (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resetUI()
	return map[string]any{"generation": s.generation, "stale": s.dirty}, nil
}

func truncateText(value string, max int) string {
	if max <= 0 || len(value) <= max {
		return value
	}
	return value[:max] + "\n...[truncated]"
}

var (
	keyPattern       = regexp.MustCompile(`^KEYCODE_[A-Z0-9_]+$`)
	packagePattern   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$`)
	componentPattern = regexp.MustCompile(`^[A-Za-z0-9_.]+/[A-Za-z0-9_.$]+$`)
)

func validKey(key string) bool {
	return keyPattern.MatchString(key)
}

func validPackage(name string) bool {
	return packagePattern.MatchString(name)
}

func validComponent(component string) bool {
	return componentPattern.MatchString(component)
}

func isPureInputError(err error) bool {
	if err == nil {
		return false
	}
	message := err.Error()
	for _, prefix := range []string{
		"STALE_REF", "INVALID_ARGUMENT", "ELEMENT_NOT_FOUND",
		"UNSUPPORTED_UNICODE", "UNSUPPORTED",
	} {
		if strings.HasPrefix(message, prefix) {
			return true
		}
	}
	return false
}

func isUITreeMissing(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	if !strings.Contains(message, "uiautomator") {
		return false
	}
	return strings.Contains(message, "not found") ||
		strings.Contains(message, "inaccessible") ||
		strings.Contains(message, "unknown command") ||
		strings.Contains(message, "no such file")
}
