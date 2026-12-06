package aam

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0xAmoxicillin/android-agent-fast-mcp/internal/adb"
)

const fakeADB = `#!/bin/sh
case "$*" in
  *"-s R58M123456A shell getprop ro.kernel.qemu"*) echo "" ;;
  *"getprop ro.kernel.qemu"*) echo 1 ;;
  *"devices -l"*)
    echo "List of devices attached"
    echo "emulator-5554 device product:test model:test device:test transport_id:1"
    echo "R58M123456A device product:phone model:Pixel device:phone transport_id:2"
    ;;
  *"shell getprop sys.boot_completed"*)
    echo "1"
    ;;
  *"exec-out uiautomator dump"*)
    cat <<'XML'
<?xml version="1.0" encoding="UTF-8"?>
<hierarchy rotation="0">
  <node class="android.widget.Button" text="Login" bounds="[100,900][980,1020]" clickable="true" enabled="true" visible-to-user="true"/>
  <node class="android.widget.TextView" text="Ready" bounds="[20,100][500,160]" visible-to-user="true"/>
</hierarchy>
XML
    ;;
  *"shell wm size"*)
    echo "Physical size: 1080x2400"
    ;;
  *"shell wm density"*)
    echo "Physical density: 440"
    ;;
  *"shell dumpsys window windows"*)
    echo "mCurrentFocus=Window{abc u0 com.example/.MainActivity}"
    ;;
  *)
    echo "ok"
    ;;
esac
`

func newFakeSession(t *testing.T) *Session {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "adb")
	if err := os.WriteFile(path, []byte(fakeADB), 0o700); err != nil {
		t.Fatal(err)
	}
	return NewSession(Config{
		ADBPath:       path,
		Serial:        "emulator-5554",
		ScreenshotDir: filepath.Join(dir, "screens"),
	})
}

func TestSnapshotTapAndBatch(t *testing.T) {
	session := newFakeSession(t)
	ctx := context.Background()

	snapshot, err := session.Snapshot(ctx, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Generation != 1 || len(snapshot.Elements) != 2 {
		t.Fatalf("unexpected snapshot: %+v", snapshot)
	}
	if snapshot.Screen.Width != 1080 || snapshot.Screen.Height != 2400 {
		t.Fatalf("unexpected screen: %+v", snapshot.Screen)
	}

	tap, err := session.Tap(ctx, "e1", snapshot.Generation, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if tap.X != 540 || tap.Y != 960 {
		t.Fatalf("unexpected tap: %+v", tap)
	}
	if _, err := session.Tap(ctx, "e1", snapshot.Generation, 0, 0); err == nil {
		t.Fatal("expected STALE_REF after a modifying action")
	}

	batch, err := session.Batch(ctx, []BatchStep{
		{Action: "snapshot", MaxElements: 10},
		{Action: "tap", Ref: "e1", Generation: 2},
		{Action: "wait", MS: 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Results) != 3 || !batch.Results[0].OK || !batch.Results[1].OK {
		t.Fatalf("unexpected batch: %+v", batch)
	}
}

func TestBatchDoesNotReuseStaleRef(t *testing.T) {
	session := newFakeSession(t)
	ctx := context.Background()
	batch, err := session.Batch(ctx, []BatchStep{
		{Action: "snapshot", MaxElements: 10},
		{Action: "tap", Ref: "e1", Generation: 1},
		{Action: "tap", Ref: "e1", Generation: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Results) != 3 {
		t.Fatalf("unexpected batch: %+v", batch)
	}
	if batch.Results[1].Error != "" {
		t.Fatalf("first tap should succeed: %+v", batch.Results[1])
	}
	if batch.Results[2].Error == "" {
		t.Fatalf("second ref tap must fail after mutation: %+v", batch.Results[2])
	}
	if !strings.Contains(batch.Results[2].Error, "STALE_REF") {
		t.Fatalf("expected STALE_REF, got %q", batch.Results[2].Error)
	}
}

func TestRefTapRequiresGeneration(t *testing.T) {
	session := newFakeSession(t)
	ctx := context.Background()
	snapshot, err := session.Snapshot(ctx, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Tap(ctx, "e1", 0, 0, 0); err == nil {
		t.Fatalf("expected generation validation, snapshot=%+v", snapshot)
	}
}

func TestRefTapRejectsExpiredSnapshot(t *testing.T) {
	session := newFakeSession(t)
	ctx := context.Background()
	snapshot, err := session.Snapshot(ctx, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	session.snapshotAt = time.Now().Add(-time.Minute)
	if _, err := session.Tap(ctx, "e1", snapshot.Generation, 0, 0); err == nil || !strings.Contains(err.Error(), "older than") {
		t.Fatalf("expected expired snapshot rejection, got %v", err)
	}
}

func TestBatchWaitOnlyPreservesDirty(t *testing.T) {
	session := newFakeSession(t)
	ctx := context.Background()
	snapshot, err := session.Snapshot(ctx, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Tap(ctx, "e1", snapshot.Generation, 0, 0); err != nil {
		t.Fatal(err)
	}
	batch, err := session.Batch(ctx, []BatchStep{{Action: "wait", MS: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if !batch.Stale {
		t.Fatalf("wait-only batch must preserve dirty state: %+v", batch)
	}
	if _, err := session.Tap(ctx, "e1", snapshot.Generation, 0, 0); err == nil || !strings.Contains(err.Error(), "STALE_REF") {
		t.Fatalf("expected STALE_REF after wait-only batch, got %v", err)
	}
}

func TestBatchFailedStepPreservesDirty(t *testing.T) {
	session := newFakeSession(t)
	ctx := context.Background()
	snapshot, err := session.Snapshot(ctx, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Tap(ctx, "e1", snapshot.Generation, 0, 0); err != nil {
		t.Fatal(err)
	}
	batch, err := session.Batch(ctx, []BatchStep{
		{Action: "tap", Ref: "e1", Generation: snapshot.Generation},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !batch.Stale {
		t.Fatalf("failed batch must preserve dirty state: %+v", batch)
	}
	if batch.Completed {
		t.Fatalf("failed batch must not report completed: %+v", batch)
	}
	if _, err := session.Tap(ctx, "e1", snapshot.Generation, 0, 0); err == nil || !strings.Contains(err.Error(), "STALE_REF") {
		t.Fatalf("expected STALE_REF after failed batch, got %v", err)
	}
}

func TestEmulatorWaitRejectsRealDevice(t *testing.T) {
	session := newFakeSession(t)
	_, err := session.EmulatorWait(context.Background(), "R58M123456A", "", time.Second)
	if err == nil || !strings.Contains(err.Error(), "DEVICE_NOT_SUPPORTED") {
		t.Fatalf("expected DEVICE_NOT_SUPPORTED for a real device, got %v", err)
	}
}

func TestShellQuote(t *testing.T) {
	got := shellQuote("a'b;c")
	want := `'a'\''b;c'`
	if got != want {
		t.Fatalf("shellQuote = %q, want %q", got, want)
	}
}

func TestSnapshotFailureInvalidatesOldRefs(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "snap.state")
	path := filepath.Join(dir, "adb")
	script := `#!/bin/sh
case "$*" in
  *"getprop ro.kernel.qemu"*) echo 1 ;;
  *"devices -l"*)
    echo "List of devices attached"
    echo "emulator-5554 device product:test model:test device:test transport_id:1"
    ;;
  *"shell wm size"*) echo "Physical size: 1080x2400" ;;
  *"shell wm density"*) echo "Physical density: 440" ;;
  *"uiautomator dump"*)
    if [ -f "$AAM_SNAP_STATE" ]; then
      echo '<?xml version="1.0"?><hierarchy><node class="android.widget.TextView" text="broken"'
    else
      : > "$AAM_SNAP_STATE"
      echo '<?xml version="1.0"?><hierarchy><node class="android.widget.TextView" text="ok" bounds="[0,0][10,10]"/></hierarchy>'
    fi
    ;;
  *) echo "ok" ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AAM_SNAP_STATE", state)
	session := NewSession(Config{ADBPath: path, Serial: "emulator-5554", ScreenshotDir: filepath.Join(dir, "screens")})
	ctx := context.Background()
	first, err := session.Snapshot(ctx, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Snapshot(ctx, 0, false); err == nil {
		t.Fatal("expected malformed XML to fail")
	}
	if _, err := session.Tap(ctx, "e1", first.Generation, 0, 0); err == nil || !strings.Contains(err.Error(), "STALE_REF") {
		t.Fatalf("old ref must be invalid after a failed snapshot, got %v", err)
	}
}

func TestBatchSnapshotFailurePreservesDirty(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "snap.state")
	path := filepath.Join(dir, "adb")
	script := `#!/bin/sh
case "$*" in
  *"getprop ro.kernel.qemu"*) echo 1 ;;
  *"devices -l"*)
    echo "List of devices attached"
    echo "emulator-5554 device product:test model:test device:test transport_id:1"
    ;;
  *"shell wm size"*) echo "Physical size: 1080x2400" ;;
  *"shell wm density"*) echo "Physical density: 440" ;;
  *"uiautomator dump"*)
    if [ -f "$AAM_SNAP_STATE" ]; then
      echo '<?xml version="1.0"?><hierarchy><node class="android.widget.TextView" text="broken"'
    else
      : > "$AAM_SNAP_STATE"
      echo '<?xml version="1.0"?><hierarchy><node class="android.widget.TextView" text="ok" bounds="[0,0][10,10]"/></hierarchy>'
    fi
    ;;
  *) echo "ok" ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AAM_SNAP_STATE", state)
	session := NewSession(Config{ADBPath: path, Serial: "emulator-5554", ScreenshotDir: filepath.Join(dir, "screens")})
	ctx := context.Background()
	first, err := session.Snapshot(ctx, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := session.Batch(ctx, []BatchStep{{Action: "snapshot"}})
	if err != nil {
		t.Fatal(err)
	}
	if batch.Stale != true {
		t.Fatalf("failed batch snapshot must leave stale=true: %+v", batch)
	}
	if _, err := session.Tap(ctx, "e1", first.Generation, 0, 0); err == nil || !strings.Contains(err.Error(), "STALE_REF") {
		t.Fatalf("old ref must be invalid after failed batch snapshot, got %v", err)
	}
}

func TestSnapshotAndTapUseAccessibilityHelper(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		writer := bufio.NewWriter(conn)
		for i := 0; i < 2; i++ {
			line, err := reader.ReadBytes('\n')
			if err != nil {
				return
			}
			var request map[string]any
			_ = json.Unmarshal(line, &request)
			response := map[string]any{"ok": true}
			if request["action"] == "dump" {
				response["xml"] = `<?xml version="1.0"?><hierarchy><node class="android.widget.Button" text="Login" bounds="[100,900][980,1020]" clickable="true" enabled="true" visible-to-user="true"/></hierarchy>`
			}
			data, _ := json.Marshal(response)
			_, _ = writer.Write(append(data, '\n'))
			_ = writer.Flush()
		}
	}()
	dir := t.TempDir()
	path := filepath.Join(dir, "adb")
	script := `#!/bin/sh
case "$*" in
  *"getprop ro.kernel.qemu"*) echo 1 ;;
  *"devices -l"*)
    echo "List of devices attached"
    echo "emulator-5554 device product:test model:test device:test transport_id:1"
    ;;
  *"shell wm size"*) echo "Physical size: 1080x2400" ;;
  *"shell wm density"*) echo "Physical density: 440" ;;
  *) echo "ok" ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	session := NewSession(Config{ADBPath: path, Serial: "emulator-5554", ScreenshotDir: filepath.Join(dir, "screens"), A11yPort: port})
	ctx := context.Background()
	snapshot, err := session.Snapshot(ctx, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Source != "a11y" || len(snapshot.Elements) != 1 {
		t.Fatalf("expected helper snapshot, got %+v", snapshot)
	}
	tap, err := session.Tap(ctx, "e1", snapshot.Generation, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if tap.X != 540 || tap.Y != 960 {
		t.Fatalf("unexpected tap: %+v", tap)
	}
	<-done
}

func TestScreenCacheRefreshesOnDeviceSwitch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "adb")
	script := `#!/bin/sh
case "$*" in
  *"getprop ro.kernel.qemu"*) echo 1 ;;
  *"devices -l"*)
    echo "List of devices attached"
    echo "emulator-5554 device product:test model:test device:test transport_id:1"
    echo "emulator-5556 device product:test model:test device:test transport_id:2"
    ;;
  *"-s emulator-5554 shell wm size"*) echo "Physical size: 1080x2400" ;;
  *"-s emulator-5556 shell wm size"*) echo "Physical size: 720x1280" ;;
  *"shell wm density"*) echo "Physical density: 440" ;;
  *"uiautomator dump"*)
    echo '<?xml version="1.0"?><hierarchy><node class="android.widget.TextView" text="ok" bounds="[0,0][10,10]"/></hierarchy>'
    ;;
  *) echo "ok" ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	session := NewSession(Config{ADBPath: path, Serial: "emulator-5554", ScreenshotDir: filepath.Join(dir, "screens")})
	ctx := context.Background()
	first, err := session.Snapshot(ctx, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if first.Screen.Width != 1080 {
		t.Fatalf("unexpected first screen: %+v", first.Screen)
	}
	if _, err := session.Select(ctx, "emulator-5556"); err != nil {
		t.Fatal(err)
	}
	second, err := session.Snapshot(ctx, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if second.Screen.Width != 720 || second.Screen.Height != 1280 {
		t.Fatalf("screen cache was not refreshed on device switch: %+v", second.Screen)
	}
}

func TestLogTailByteCap(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "adb")
	script := `#!/bin/sh
case "$*" in
  *"getprop ro.kernel.qemu"*) echo 1 ;;
  *"devices -l"*)
    echo "List of devices attached"
    echo "emulator-5554 device product:test model:test device:test transport_id:1"
    ;;
  *"shell logcat"*)
    i=0
    while [ $i -lt 2000 ]; do
      printf '%0300d\n' "$i"
      i=$((i+1))
    done
    ;;
  *) echo "ok" ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	session := NewSession(Config{ADBPath: path, Serial: "emulator-5554", ScreenshotDir: filepath.Join(dir, "screens")})
	result, err := session.LogTail(context.Background(), 2000, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	lines, _ := result["lines"].([]string)
	var bytes int
	for _, line := range lines {
		bytes += len(line)
	}
	if bytes > 64*1024 {
		t.Fatalf("log output was not byte-capped: %d bytes", bytes)
	}
	if truncated, _ := result["truncated"].(bool); !truncated {
		t.Fatalf("expected truncated=true, got %+v", result)
	}
}

func TestTypeQuotesShellMetacharacters(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "args.log")
	path := filepath.Join(dir, "adb")
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$AAM_ARGS_LOG"
case "$*" in
  *"getprop ro.kernel.qemu"*) echo 1 ;;
  *"devices -l"*)
    echo "List of devices attached"
    echo "emulator-5554 device product:test model:test device:test transport_id:1"
    ;;
  *"shell wm size"*) echo "Physical size: 1080x2400" ;;
  *"shell wm density"*) echo "Physical density: 440" ;;
  *) echo "ok" ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AAM_ARGS_LOG", logPath)
	session := NewSession(Config{ADBPath: path, Serial: "emulator-5554", ScreenshotDir: filepath.Join(dir, "screens")})
	if _, err := session.Type(context.Background(), "a;b'c", false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `input text 'a;b'\''c'`) {
		t.Fatalf("typed text was not shell-quoted: %s", raw)
	}
	if _, err := session.Type(context.Background(), "100%s", false); err == nil || !strings.Contains(err.Error(), "literal %s") {
		t.Fatalf("expected literal %%s rejection, got %v", err)
	}
}

func TestTapTimeoutStartsAfterLock(t *testing.T) {
	session := newFakeSession(t)
	ctx := context.Background()
	session.mu.Lock()
	go func() {
		time.Sleep(2200 * time.Millisecond)
		session.mu.Unlock()
	}()
	start := time.Now()
	if _, err := session.Tap(ctx, "", 0, 10, 20); err != nil {
		t.Fatalf("tap should get a fresh budget after waiting for the lock: %v", err)
	}
	if time.Since(start) < 2*time.Second {
		t.Fatalf("test did not actually wait for the lock: %s", time.Since(start))
	}
}

func TestBatchTapUsesCurrentGeneration(t *testing.T) {
	session := newFakeSession(t)
	ctx := context.Background()
	batch, err := session.Batch(ctx, []BatchStep{
		{Action: "snapshot", MaxElements: 10},
		{Action: "tap", Ref: "e1", Generation: 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Results) != 2 || !batch.Results[0].OK || !batch.Results[1].OK {
		t.Fatalf("batch should accept generation=0 after snapshot: %+v", batch)
	}
	if batch.Results[1].Generation != batch.Generation {
		t.Fatalf("batch result generation not populated: %+v", batch)
	}
}

func TestTypeUnicodeUsesHelperAppend(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	got := make(chan string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		writer := bufio.NewWriter(conn)
		line, err := reader.ReadBytes('\n')
		if err != nil {
			return
		}
		var request map[string]any
		_ = json.Unmarshal(line, &request)
		if action, _ := request["action"].(string); action != "" {
			got <- action
		}
		response, _ := json.Marshal(map[string]any{"ok": true})
		_, _ = writer.Write(append(response, '\n'))
		_ = writer.Flush()
	}()
	dir := t.TempDir()
	path := filepath.Join(dir, "adb")
	script := `#!/bin/sh
case "$*" in
  *"getprop ro.kernel.qemu"*) echo 1 ;;
  *"devices -l"*) echo "List of devices attached"; echo "emulator-5554 device product:test model:test device:test transport_id:1" ;;
  *"shell wm size"*) echo "Physical size: 1080x2400" ;;
  *"shell wm density"*) echo "Physical density: 440" ;;
  *) echo "ok" ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	session := NewSession(Config{ADBPath: path, Serial: "emulator-5554", ScreenshotDir: filepath.Join(dir, "screens"), A11yPort: port})
	if _, err := session.Type(context.Background(), "你好", false); err != nil {
		t.Fatalf("unicode should use helper append: %v", err)
	}
	select {
	case action := <-got:
		if action != "append" {
			t.Fatalf("expected helper append, got %q", action)
		}
	case <-time.After(time.Second):
		t.Fatal("helper did not receive append")
	}
}

func TestBatchValidationFailureDoesNotInvalidateRefs(t *testing.T) {
	session := newFakeSession(t)
	ctx := context.Background()
	snapshot, err := session.Snapshot(ctx, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := session.Batch(ctx, []BatchStep{{Action: "type", Text: "你好"}})
	if err != nil {
		t.Fatal(err)
	}
	if batch.Stale {
		t.Fatalf("validation-only batch failure must not mark stale: %+v", batch)
	}
	if _, err := session.Tap(ctx, "e1", snapshot.Generation, 0, 0); err != nil {
		t.Fatalf("refs should remain valid after validation-only failure: %v", err)
	}
}

func TestTypeRuneLimitNotByteLimit(t *testing.T) {
	session := newFakeSession(t)
	_, err := session.Type(context.Background(), strings.Repeat("你", 400), false)
	if err == nil {
		t.Fatal("expected pure-ADB Unicode rejection")
	}
	if strings.Contains(err.Error(), "exceeds 1024 characters") {
		t.Fatalf("400 Chinese characters must not hit the byte-based limit: %v", err)
	}
	if !strings.Contains(err.Error(), "UNSUPPORTED_UNICODE") {
		t.Fatalf("expected UNSUPPORTED_UNICODE, got %v", err)
	}
}

func TestAutoConnectRejectsLoopbackRealDevice(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "adb")
	script := `#!/bin/sh
case "$*" in
  *"getprop ro.kernel.qemu"*) echo "" ;;
  *"devices -l"*) echo "List of devices attached"; echo "127.0.0.1:5555 device product:shiba model:Pixel_8 device:shiba transport_id:1" ;;
  *"shell getprop"*) echo "ro.product.model=Pixel 8" ;;
  *) echo "ok" ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	client := adb.New(path, "")
	if err := verifyEmulatorSerialWith(context.Background(), client, "127.0.0.1:5555"); err == nil {
		t.Fatal("loopback-forwarded real device must be rejected")
	}
}

func TestVerifyAcceptsIPv6LoopbackEmulator(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "adb")
	script := `#!/bin/sh
case "$*" in
  *"getprop ro.kernel.qemu"*) echo "" ;;
  *"devices -l"*) echo "List of devices attached"; echo "[::1]:5555 device product:MuMu model:MuMu device:MuMu transport_id:1" ;;
  *"shell getprop"*) echo "ro.product.model=MuMu" ;;
  *) echo "ok" ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	client := adb.New(path, "")
	if err := verifyEmulatorSerialWith(context.Background(), client, "[::1]:5555"); err != nil {
		t.Fatalf("IPv6 loopback emulator should be accepted: %v", err)
	}
}

func TestTypeHelperBusinessErrorDoesNotKillHelper(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		writer := bufio.NewWriter(conn)
		for i := 0; i < 2; i++ {
			if _, err := reader.ReadBytes('\n'); err != nil {
				return
			}
			response := map[string]any{"ok": true}
			if i == 0 {
				response = map[string]any{"ok": false, "error": "password field does not support append"}
			}
			data, _ := json.Marshal(response)
			_, _ = writer.Write(append(data, '\n'))
			_ = writer.Flush()
		}
	}()
	dir := t.TempDir()
	path := filepath.Join(dir, "adb")
	script := `#!/bin/sh
case "$*" in
  *"getprop ro.kernel.qemu"*) echo 1 ;;
  *"devices -l"*) echo "List of devices attached"; echo "emulator-5554 device product:test model:test device:test transport_id:1" ;;
  *"shell wm size"*) echo "Physical size: 1080x2400" ;;
  *"shell wm density"*) echo "Physical density: 440" ;;
  *) echo "ok" ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	session := NewSession(Config{ADBPath: path, Serial: "emulator-5554", ScreenshotDir: filepath.Join(dir, "screens"), A11yPort: port})
	if _, err := session.Type(context.Background(), "你", false); err == nil || !strings.Contains(err.Error(), "INPUT_FAILED") {
		t.Fatalf("expected INPUT_FAILED, got %v", err)
	}
	if session.helper == nil {
		t.Fatal("business error must not tear down a healthy helper connection")
	}
	if _, err := session.Type(context.Background(), "好", false); err != nil {
		t.Fatalf("helper should remain usable after a business error: %v", err)
	}
	<-done
}

func TestTypeAtRefUsesCurrentGeneration(t *testing.T) {
	session := newFakeSession(t)
	ctx := context.Background()
	snapshot, err := session.Snapshot(ctx, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.TypeAt(ctx, "hello", false, "e1", snapshot.Generation); err != nil {
		t.Fatalf("type by ref should focus and type: %v", err)
	}
}

func TestWaitForTextAndGoneText(t *testing.T) {
	session := newFakeSession(t)
	ctx := context.Background()
	if _, err := session.WaitFor(ctx, 500, "", "Login", "", "", false); err != nil {
		t.Fatalf("wait text should find Login: %v", err)
	}
	if _, err := session.WaitFor(ctx, 60, "", "", "", "Login", false); err == nil || !strings.Contains(err.Error(), "TIMEOUT") {
		t.Fatalf("gone_text should time out for a present element: %v", err)
	}
}

func TestBatchScroll(t *testing.T) {
	session := newFakeSession(t)
	batch, err := session.Batch(context.Background(), []BatchStep{{Action: "scroll", Direction: "up"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Results) != 1 || !batch.Results[0].OK {
		t.Fatalf("batch scroll failed: %+v", batch)
	}
}

func TestHelperForwardFallsBackWhenConfiguredPortIsOwned(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "adb")
	script := `#!/bin/sh
case "$*" in
  *"getprop ro.kernel.qemu"*) echo 1 ;;
  *"devices -l"*) echo "List of devices attached"; echo "emulator-5554 device product:test model:test device:test transport_id:1" ;;
  *"forward --list"*) echo "emulator-5554 tcp:27183 tcp:27183" ;;
  *"forward tcp:"*) echo "ok" ;;
  *) echo "ok" ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	session := NewSession(Config{ADBPath: path, Serial: "emulator-5554", ScreenshotDir: filepath.Join(dir, "screens"), A11yPort: 27183})
	port, err := session.ensureHelperForward(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if port == 27183 {
		t.Fatalf("configured port was owned; expected a private port, got %d", port)
	}
}

func TestLaunchAppWithExplicitActivity(t *testing.T) {
	session := newFakeSession(t)
	output, err := session.LaunchApp(context.Background(), "com.example", ".MainActivity")
	if err != nil {
		t.Fatal(err)
	}
	if output["component"] != "com.example/.MainActivity" {
		t.Fatalf("unexpected component: %+v", output)
	}
}

func TestWaitForCombinedTextAndGoneText(t *testing.T) {
	session := newFakeSession(t)
	ctx := context.Background()
	// Both conditions must hold: Login present, Ready absent.
	if _, err := session.WaitFor(ctx, 80, "", "Login", "", "Ready", false); err == nil || !strings.Contains(err.Error(), "TIMEOUT") {
		t.Fatalf("text + present gone_text must not match: %v", err)
	}
	if _, err := session.WaitFor(ctx, 500, "", "Login", "", "Missing", false); err != nil {
		t.Fatalf("text + absent gone_text should match: %v", err)
	}
}

func TestBatchTypeRefRejectsAfterMutation(t *testing.T) {
	session := newFakeSession(t)
	ctx := context.Background()
	batch, err := session.Batch(ctx, []BatchStep{
		{Action: "snapshot", MaxElements: 10},
		{Action: "tap", Ref: "e1", Generation: 0},
		{Action: "type", Text: "abc", Ref: "e1", Generation: 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Results) != 3 || !strings.Contains(batch.Results[2].Error, "STALE_REF") {
		t.Fatalf("type ref after mutation must be stale: %+v", batch)
	}
}

func TestBatchKeyFailureMarksStale(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "adb")
	script := `#!/bin/sh
case "$*" in
  *"getprop ro.kernel.qemu"*) echo 1 ;;
  *"devices -l"*) echo "List of devices attached"; echo "emulator-5554 device product:test model:test device:test transport_id:1" ;;
  *"exec-out uiautomator dump"*) cat <<'XML'
<?xml version="1.0"?><hierarchy><node class="android.widget.Button" text="Login" bounds="[0,0][100,100]" clickable="true" visible-to-user="true"/></hierarchy>
XML
  ;;
  *"shell wm size"*) echo "Physical size: 1080x2400" ;;
  *"shell wm density"*) echo "Physical density: 440" ;;
  *"input keyevent"*) echo "keyevent failed" >&2; exit 1 ;;
  *) echo ok ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	session := NewSession(Config{ADBPath: path, Serial: "emulator-5554", ScreenshotDir: filepath.Join(dir, "screens")})
	batch, err := session.Batch(context.Background(), []BatchStep{
		{Action: "snapshot"},
		{Action: "key", Key: "KEYCODE_HOME"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if batch.Results[1].Error == "" || !batch.Stale {
		t.Fatalf("failed key must invalidate refs: %+v", batch)
	}
}

func TestLaunchAppExplicitActivityDetectsAmStartError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "adb")
	script := `#!/bin/sh
case "$*" in
  *"am start -n"*) echo "Error type 3"; echo "Error: Activity class does not exist." ;;
  *"devices -l"*) echo "List of devices attached"; echo "emulator-5554 device product:test model:test device:test transport_id:1" ;;
  *"getprop ro.kernel.qemu"*) echo 1 ;;
  *) echo ok ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	session := NewSession(Config{ADBPath: path, Serial: "emulator-5554", ScreenshotDir: filepath.Join(dir, "screens")})
	_, err := session.LaunchApp(context.Background(), "com.example", ".Missing")
	if err == nil || !strings.Contains(err.Error(), "APP_LAUNCH_FAILED") {
		t.Fatalf("am start error must fail: %v", err)
	}
	if session.dirty {
		t.Fatal("failed launch must not invalidate the UI")
	}
}

func TestForwardListContainsPortExactToken(t *testing.T) {
	if forwardListContainsPort("emulator-5554 tcp:27183 tcp:27183", 2718) {
		t.Fatal("tcp:2718 must not match tcp:27183")
	}
	if !forwardListContainsPort("emulator-5554 tcp:27183 tcp:27183", 27183) {
		t.Fatal("exact tcp:27183 should match")
	}
}

func TestWaitForPureDelayDoesNotHoldSessionLock(t *testing.T) {
	session := newFakeSession(t)
	ctx := context.Background()
	done := make(chan struct{})
	go func() {
		_, _ = session.WaitFor(ctx, 400, "", "", "", "", false)
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	if _, err := session.Status(ctx); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 200*time.Millisecond {
		t.Fatalf("status blocked behind pure wait: %s", time.Since(start))
	}
	<-done
}
