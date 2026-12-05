package adb

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseDevices(t *testing.T) {
	output := `List of devices attached
emulator-5554          device product:sdk_gphone64_arm64 model:sdk_gphone64_arm64 device:emu64a transport_id:1
R58M123456A            unauthorized usb:1-1 transport_id:2
127.0.0.1:16384        device product:MuMu model:MuMu device:MuMu transport_id:3
`
	devices := ParseDevices(output)
	if len(devices) != 3 {
		t.Fatalf("expected 3 devices, got %d", len(devices))
	}
	if devices[0].Serial != "emulator-5554" || devices[0].State != "device" {
		t.Fatalf("unexpected first device: %+v", devices[0])
	}
	if devices[0].Model != "sdk_gphone64_arm64" || !devices[0].Emulator {
		t.Fatalf("unexpected emulator metadata: %+v", devices[0])
	}
	if devices[1].State != "unauthorized" || devices[1].TransportID != "2" {
		t.Fatalf("unexpected second device: %+v", devices[1])
	}
	if !devices[2].Emulator {
		t.Fatalf("MuMu device should be recognized as emulator: %+v", devices[2])
	}
}

func TestIsEmulatorTreatsLoopbackAsCandidate(t *testing.T) {
	real := Device{Serial: "127.0.0.1:5555", State: "device", Model: "Pixel 8", Product: "shiba", Device: "shiba"}
	if !IsEmulator(real) {
		t.Fatalf("loopback ADB endpoints are emulator candidates verified at session level: %+v", real)
	}
	mumu := Device{Serial: "127.0.0.1:16384", State: "device", Model: "MuMu"}
	if !IsEmulator(mumu) {
		t.Fatalf("MuMu should be recognized as emulator: %+v", mumu)
	}
}

func TestUIHierarchyFallsBackWhenTTYHasNoXML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fake-adb")
	script := `#!/bin/sh
case "$*" in
  *"exec-out uiautomator dump"*)
    echo "UI hierchary dumped to: /dev/tty"
    ;;
  *"shell rm -f /sdcard/aam_ui_"*)
    :
    ;;
  *"shell uiautomator dump"*)
    echo "UI hierchary dumped to: /sdcard/aam_ui_test.xml"
    ;;
  *"exec-out cat /sdcard/aam_ui_"*)
    echo '<?xml version="1.0"?><hierarchy><node class="android.widget.TextView" text="ok" bounds="[0,0][10,10]"/></hierarchy>'
    ;;
  *)
    echo "unexpected: $*" >&2
    exit 1
    ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	client := New(path, "")
	client.Timeout = time.Second
	data, err := client.UIHierarchy(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `text="ok"`) {
		t.Fatalf("unexpected XML: %s", data)
	}
}

func TestRunTimeout(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "slow-adb")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nsleep 2\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	client := New(path, "")
	client.Timeout = 100 * time.Millisecond
	start := time.Now()
	_, err := client.Run(context.Background(), "version")
	if err == nil || !strings.Contains(err.Error(), "timeout") {
		t.Fatalf("expected timeout error, got %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("timeout took too long: %s", time.Since(start))
	}
}

func TestScreenSizePrefersOverride(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fake-adb")
	script := `#!/bin/sh
echo "Physical size: 1080x2400"
echo "Override size: 720x1280"
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	client := New(path, "")
	width, height, err := client.ScreenSize(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if width != 720 || height != 1280 {
		t.Fatalf("override size ignored: %dx%d", width, height)
	}
}

func TestForegroundUnknownReturnsError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fake-adb")
	script := "#!/bin/sh\necho 'no focus here'\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	client := New(path, "")
	if _, err := client.ForegroundPackage(context.Background()); err == nil {
		t.Fatal("expected FOREGROUND_UNKNOWN error")
	}
}

func TestDensityPrefersOverride(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fake-adb")
	script := `#!/bin/sh
echo "Physical density: 440"
echo "Override density: 320"
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	client := New(path, "")
	density, err := client.Density(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if density != 320 {
		t.Fatalf("override density ignored: %d", density)
	}
}

func TestRunCancelledContext(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "slow-adb")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nsleep 2\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	client := New(path, "")
	client.Timeout = 10 * time.Second
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.Run(ctx, "version"); err == nil || !strings.Contains(err.Error(), "CANCELLED") {
		t.Fatalf("expected CANCELLED, got %v", err)
	}
}
