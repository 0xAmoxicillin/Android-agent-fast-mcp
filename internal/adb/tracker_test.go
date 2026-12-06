package adb

import (
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"testing"
	"time"
)

func TestParseTrackDevices(t *testing.T) {
	devices := parseTrackDevices([]byte("emulator-5554\tdevice\n127.0.0.1:16417\toffline\n"))
	if len(devices) != 2 {
		t.Fatalf("expected two devices: %+v", devices)
	}
	if devices[0].Serial != "emulator-5554" || devices[0].State != "device" || !devices[0].Emulator {
		t.Fatalf("unexpected first device: %+v", devices[0])
	}
	if devices[1].State != "offline" || !devices[1].Emulator {
		t.Fatalf("unexpected second device: %+v", devices[1])
	}
}

func TestDeviceTrackerStreamsFrames(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		header := make([]byte, 4)
		if _, err := io.ReadFull(conn, header); err != nil {
			return
		}
		length, err := strconv.ParseInt(string(header), 16, 32)
		if err != nil {
			return
		}
		request := make([]byte, length)
		if _, err := io.ReadFull(conn, request); err != nil {
			return
		}
		_, _ = conn.Write([]byte("OKAY"))
		payload := "emulator-5554\tdevice\n127.0.0.1:16416\toffline\n"
		_, _ = conn.Write([]byte(fmt.Sprintf("%04x%s", len(payload), payload)))
		time.Sleep(500 * time.Millisecond)
	}()
	tracker := startDeviceTrackerAt(context.Background(), listener.Addr().String())
	defer tracker.Close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if devices, ok := tracker.Snapshot(); ok {
			if len(devices) != 2 || devices[0].Serial != "emulator-5554" {
				t.Fatalf("unexpected devices: %+v", devices)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("tracker did not become ready: %v", tracker.LastError())
}
