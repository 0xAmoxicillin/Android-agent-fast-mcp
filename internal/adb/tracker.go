package adb

import (
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DeviceTracker keeps a live host:track-devices connection to the local ADB
// server. It avoids forking `adb devices -l` on every serial verification and
// notices emulator port changes immediately. When the server is unavailable,
// callers fall back to the normal `adb devices -l` path.
type DeviceTracker struct {
	address string
	mu      sync.RWMutex
	devices []Device
	ready   bool
	lastErr error
	conn    net.Conn
	cancel  context.CancelFunc
	done    chan struct{}
}

func StartDeviceTracker(parent context.Context) *DeviceTracker {
	return startDeviceTrackerAt(parent, "127.0.0.1:5037")
}

func startDeviceTrackerAt(parent context.Context, address string) *DeviceTracker {
	ctx, cancel := context.WithCancel(parent)
	tracker := &DeviceTracker{address: address, cancel: cancel, done: make(chan struct{})}
	go tracker.loop(ctx)
	return tracker
}

func (t *DeviceTracker) Close() {
	if t == nil {
		return
	}
	t.cancel()
	t.mu.Lock()
	if t.conn != nil {
		_ = t.conn.Close()
	}
	t.mu.Unlock()
	<-t.done
}

func (t *DeviceTracker) Snapshot() ([]Device, bool) {
	if t == nil {
		return nil, false
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	if !t.ready {
		return nil, false
	}
	devices := make([]Device, len(t.devices))
	copy(devices, t.devices)
	return devices, true
}

func (t *DeviceTracker) Ready() bool {
	if t == nil {
		return false
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.ready
}

func (t *DeviceTracker) LastError() error {
	if t == nil {
		return nil
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.lastErr
}

func (t *DeviceTracker) loop(ctx context.Context) {
	defer close(t.done)
	backoff := 500 * time.Millisecond
	for {
		if ctx.Err() != nil {
			return
		}
		err := t.stream(ctx)
		t.mu.Lock()
		t.lastErr = err
		t.ready = false
		t.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
		if backoff > 30*time.Second {
			backoff = 30 * time.Second
		}
	}
}

func (t *DeviceTracker) stream(ctx context.Context) error {
	dialer := net.Dialer{Timeout: 2 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", t.address)
	if err != nil {
		return err
	}
	t.mu.Lock()
	t.conn = conn
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		if t.conn == conn {
			t.conn = nil
		}
		t.mu.Unlock()
		_ = conn.Close()
	}()
	if err := writeAdbRequest(conn, "host:track-devices"); err != nil {
		return err
	}
	if err := readAdbStatus(conn, "OKAY"); err != nil {
		return err
	}
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		payload, err := readAdbFrame(conn)
		if err != nil {
			return err
		}
		devices := parseTrackDevices(payload)
		t.mu.Lock()
		t.devices = devices
		t.ready = true
		t.lastErr = nil
		t.mu.Unlock()
	}
}

func writeAdbRequest(conn net.Conn, request string) error {
	_, err := fmt.Fprintf(conn, "%04x%s", len(request), request)
	return err
}

func readAdbStatus(conn net.Conn, expected string) error {
	status := make([]byte, 4)
	if _, err := io.ReadFull(conn, status); err != nil {
		return err
	}
	if string(status) == expected {
		return nil
	}
	if string(status) == "FAIL" {
		length, err := readAdbLength(conn)
		if err != nil {
			return err
		}
		message := make([]byte, length)
		if _, err := io.ReadFull(conn, message); err != nil {
			return err
		}
		return fmt.Errorf("adb %s", strings.TrimSpace(string(message)))
	}
	return fmt.Errorf("unexpected adb status %q", status)
}

func readAdbLength(conn net.Conn) (int, error) {
	header := make([]byte, 4)
	if _, err := io.ReadFull(conn, header); err != nil {
		return 0, err
	}
	length, err := strconv.ParseInt(string(header), 16, 32)
	if err != nil || length < 0 || length > 1<<20 {
		return 0, fmt.Errorf("invalid adb frame length %q", header)
	}
	return int(length), nil
}

func readAdbFrame(conn net.Conn) ([]byte, error) {
	length, err := readAdbLength(conn)
	if err != nil {
		return nil, err
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(conn, payload); err != nil {
		return nil, err
	}
	return payload, nil
}

func parseTrackDevices(payload []byte) []Device {
	devices := []Device{}
	for _, line := range strings.Split(string(payload), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		device := Device{Serial: fields[0], State: fields[1]}
		device.Emulator = IsEmulator(device)
		devices = append(devices, device)
	}
	return devices
}
