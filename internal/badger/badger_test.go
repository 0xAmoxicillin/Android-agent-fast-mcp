package badger

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type fakeTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

var fakeTools = []fakeTool{
	{"system_status", "Show Badger session status.", map[string]any{"type": "object", "properties": map[string]any{}}},
	{"select_device", "Select an online device by serial.", map[string]any{"type": "object", "properties": map[string]any{"serial": map[string]any{"type": "string"}}, "required": []string{"serial"}}},
	{"apk_analyze", "Analyze an APK. Runs jadx and scans strings. More text follows.", map[string]any{"type": "object", "properties": map[string]any{"apk_path": map[string]any{"type": "string"}}, "required": []string{"apk_path"}}},
	{"apk_security_audit", "Audit one or more APK files.", map[string]any{"type": "object", "properties": map[string]any{"apk_path": map[string]any{"type": "string"}}}},
	{"ui_dump", "Dump the UI hierarchy.", map[string]any{"type": "object", "properties": map[string]any{}}},
	{"ui_tap", "Tap screen coordinates.", map[string]any{"type": "object", "properties": map[string]any{}}},
	{"screen_capture", "Capture a PNG screenshot.", map[string]any{"type": "object", "properties": map[string]any{}}},
	{"proxy_start", "Start the local MITM proxy.", map[string]any{"type": "object", "properties": map[string]any{}}},
	{"crypto_transform", "Decode or decrypt a captured payload.", map[string]any{"type": "object", "properties": map[string]any{"data": map[string]any{"type": "string"}}, "required": []string{"data"}}},
	{"auto_app_pentest", "Run the automated app pentest workflow.", map[string]any{"type": "object", "properties": map[string]any{}}},
	{"adb_shell", "Run an adb shell command.", map[string]any{"type": "object", "properties": map[string]any{}}},
	{"fail_tool", "Fails on purpose.", map[string]any{"type": "object", "properties": map[string]any{}}},
}

// fakeBadger implements the small subset of the Badger MCP server that the
// gateway uses.  It is shared by the HTTP and stdio tests.
type fakeBadger struct {
	mu          sync.Mutex
	serial      string
	selectCalls []string
	callCount   int
	delay       time.Duration
	initialized int
}

func (f *fakeBadger) handle(req rpcRequest) (respond bool, payload map[string]any) {
	f.mu.Lock()
	delay := f.delay
	f.mu.Unlock()
	if delay > 0 && req.Method == "tools/call" {
		time.Sleep(delay)
	}
	switch req.Method {
	case "initialize":
		f.mu.Lock()
		f.initialized++
		f.mu.Unlock()
		return true, map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "Badger", "version": "1.3.8"},
		}
	case "notifications/initialized":
		return false, nil
	case "tools/list":
		return true, map[string]any{"tools": fakeTools}
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		raw, _ := json.Marshal(req.Params)
		_ = json.Unmarshal(raw, &params)
		f.mu.Lock()
		f.callCount++
		serial := f.serial
		f.mu.Unlock()
		switch params.Name {
		case "select_device":
			want, _ := params.Arguments["serial"].(string)
			if want == "bad" {
				return true, map[string]any{
					"content":           []any{map[string]any{"type": "text", "text": "设备不存在: bad"}},
					"structuredContent": map[string]any{"error": "设备不存在: bad"},
					"isError":           true,
				}
			}
			f.mu.Lock()
			f.serial = want
			f.selectCalls = append(f.selectCalls, want)
			f.mu.Unlock()
			return true, map[string]any{
				"content":           []any{map[string]any{"type": "text", "text": `{"selected_serial":"` + want + `"}`}},
				"structuredContent": map[string]any{"selected_serial": want},
				"isError":           false,
			}
		case "system_status":
			return true, map[string]any{
				"content":           []any{map[string]any{"type": "text", "text": `{"selected_serial":"` + serial + `"}`}},
				"structuredContent": map[string]any{"selected_serial": serial, "version": "1.3.8"},
				"isError":           false,
			}
		case "fail_tool", "apk_analyze":
			if params.Name == "fail_tool" {
				return true, map[string]any{
					"content":           []any{map[string]any{"type": "text", "text": "boom"}},
					"structuredContent": map[string]any{"error": "boom"},
					"isError":           true,
				}
			}
			return true, map[string]any{
				"content":           []any{map[string]any{"type": "text", "text": `{"ok":true}`}},
				"structuredContent": map[string]any{"ok": true, "large": int64(9007199254740993)},
				"isError":           false,
			}
		case "crypto_transform":
			return true, map[string]any{
				"content":           []any{map[string]any{"type": "text", "text": `{"ok":true,"output":"hello world!"}`}},
				"structuredContent": map[string]any{"ok": true, "output": "hello world!"},
				"isError":           false,
			}
		default:
			return true, map[string]any{
				"content":           []any{map[string]any{"type": "text", "text": fmt.Sprintf(`{"tool":%q,"serial":%q}`, params.Name, serial)}},
				"structuredContent": map[string]any{"tool": params.Name, "serial": serial},
				"isError":           false,
			}
		}
	case "image_tool":
		return true, map[string]any{}
	}
	return true, nil
}

func writeRPC(w io.Writer, id json.RawMessage, payload map[string]any) error {
	resp := map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(id), "result": payload}
	data, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	_, err = w.Write(append(data, '\n'))
	return err
}

func newHTTPFake(t *testing.T) (*httptest.Server, *fakeBadger) {
	t.Helper()
	fake := &fakeBadger{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp" || r.Method != http.MethodPost {
			http.Error(w, "bad path", http.StatusNotFound)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var req rpcRequest
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		if req.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		_, payload := fake.handle(req)
		w.Header().Set("Content-Type", "application/json")
		_ = writeRPC(w, mustID(req.ID), payload)
	}))
	t.Cleanup(srv.Close)
	return srv, fake
}

func mustID(id *int64) json.RawMessage {
	data, _ := json.Marshal(*id)
	return data
}

func newHTTPBridge(t *testing.T, url string, serial func() string) *Bridge {
	t.Helper()
	b := New(Config{URL: url, Timeout: 5 * time.Second, Serial: serial, Logf: func(string, ...any) {}})
	t.Cleanup(func() { _ = b.Close() })
	return b
}

func TestHTTPBridgeStatusListHelpAndCall(t *testing.T) {
	srv, fake := newHTTPFake(t)
	serial := "127.0.0.1:16417"
	b := newHTTPBridge(t, srv.URL+"/mcp", func() string { return serial })
	ctx := context.Background()

	status := b.Status(ctx)
	if status["connected"] != true || status["mode"] != "http" || status["server_version"] != "1.3.8" {
		t.Fatalf("unexpected status: %#v", status)
	}
	if status["tool_count"] != len(fakeTools) {
		t.Fatalf("tool_count = %v, want %d", status["tool_count"], len(fakeTools))
	}

	list, err := b.List(ctx, "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	groups := list["groups"].(map[string][]map[string]any)
	// Default catalog hides overlapping AAM tools and keeps security tools.
	if _, ok := groups["overlap"]; ok {
		t.Fatalf("overlap group should be hidden by default")
	}
	if hidden, ok := list["hidden_overlaps"].([]string); !ok || len(hidden) != 4 {
		t.Fatalf("hidden_overlaps = %#v, want 4 entries", list["hidden_overlaps"])
	}
	names := map[string]bool{}
	for _, items := range groups {
		for _, item := range items {
			names[item["name"].(string)] = true
		}
	}
	for _, want := range []string{"apk_analyze", "apk_security_audit", "proxy_start", "crypto_transform", "auto_app_pentest", "adb_shell"} {
		if !names[want] {
			t.Fatalf("list is missing %s: %v", want, names)
		}
	}
	for _, hidden := range []string{"ui_dump", "ui_tap", "screen_capture", "select_device"} {
		if names[hidden] {
			t.Fatalf("%s should be hidden from default list", hidden)
		}
	}
	summary := groups["apk"][0]["summary"].(string)
	if strings.Contains(summary, "More text") || !strings.Contains(summary, "Analyze an APK") {
		t.Fatalf("summary not truncated: %q", summary)
	}

	all, err := b.List(ctx, "", true, false)
	if err != nil {
		t.Fatal(err)
	}
	allGroups := all["groups"].(map[string][]map[string]any)
	if len(allGroups["overlap"]) != 4 {
		t.Fatalf("all=true overlap count = %d, want 4", len(allGroups["overlap"]))
	}
	filtered, err := b.List(ctx, "traffic", false, false)
	if err != nil {
		t.Fatal(err)
	}
	fg := filtered["groups"].(map[string][]map[string]any)
	if len(fg) != 1 || len(fg["traffic"]) != 2 {
		t.Fatalf("traffic filter = %#v", fg)
	}
	if _, err := b.List(ctx, "bogus", false, false); err == nil {
		t.Fatal("expected error for unknown group")
	}

	help, err := b.Help(ctx, "apk_analyze")
	if err != nil {
		t.Fatal(err)
	}
	schema := help["input_schema"].(map[string]any)
	if schema["type"] != "object" {
		t.Fatalf("schema = %#v", schema)
	}
	if _, err := b.Help(ctx, "nope"); err == nil || !strings.Contains(err.Error(), "UNKNOWN_TOOL") {
		t.Fatalf("help unknown err = %v", err)
	}

	// First device call syncs AAM's serial into Badger via select_device.
	res, err := b.Call(ctx, "system_status", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("system_status isError: %s", contentText(*res))
	}
	if !strings.Contains(string(res.StructuredContent), `"selected_serial":"`+serial+`"`) {
		t.Fatalf("structured = %s", res.StructuredContent)
	}
	fake.mu.Lock()
	syncs := len(fake.selectCalls)
	fake.mu.Unlock()
	if syncs != 1 || fake.selectCalls[0] != serial {
		t.Fatalf("selectCalls = %v", fake.selectCalls)
	}

	// An unchanged serial must not trigger another select_device.
	if _, err := b.Call(ctx, "crypto_transform", map[string]any{"data": "aGVsbG8gd29ybGQh"}); err != nil {
		t.Fatal(err)
	}
	// Changing the serial triggers a fresh sync before the next call.
	serial = "emulator-5556"
	res, err = b.Call(ctx, "system_status", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(res.StructuredContent), `"selected_serial":"emulator-5556"`) {
		t.Fatalf("structured after serial change = %s", res.StructuredContent)
	}
	fake.mu.Lock()
	if len(fake.selectCalls) != 2 || fake.selectCalls[1] != "emulator-5556" {
		t.Fatalf("selectCalls = %v", fake.selectCalls)
	}
	fake.mu.Unlock()

	errRes, err := b.Call(ctx, "apk_analyze", map[string]any{"apk_path": "/tmp/x.apk"})
	if err != nil {
		t.Fatal(err)
	}
	// exact large int must survive as raw JSON
	if !bytes.Contains(errRes.StructuredContent, []byte("9007199254740993")) {
		t.Fatalf("large int lost: %s", errRes.StructuredContent)
	}
	// isError is preserved, including content text.
	failRes, err := b.Call(ctx, "fail_tool", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !failRes.IsError || contentText(*failRes) != "boom" {
		t.Fatalf("fail result = %#v text=%q", failRes, contentText(*failRes))
	}
	if _, err := b.Call(ctx, "does_not_exist", nil); err == nil || !strings.Contains(err.Error(), "UNKNOWN_TOOL") {
		t.Fatalf("unknown call err = %v", err)
	}

	// select_device failure is recorded but does not block the call.
	serial = "bad"
	res, err = b.Call(ctx, "system_status", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(res.StructuredContent), `"selected_serial":"emulator-5556"`) {
		t.Fatalf("serial should stay at last synced value, got %s", res.StructuredContent)
	}
	status = b.Status(ctx)
	if status["serial_sync_error"] == nil {
		t.Fatalf("expected serial_sync_error in %#v", status)
	}
}

func TestHTTPBridgeTimeout(t *testing.T) {
	srv, fake := newHTTPFake(t)
	fake.delay = 400 * time.Millisecond
	b := New(Config{URL: srv.URL, Timeout: 80 * time.Millisecond, Logf: func(string, ...any) {}})
	t.Cleanup(func() { _ = b.Close() })
	_, err := b.Call(context.Background(), "system_status", nil)
	if err == nil || !strings.Contains(err.Error(), "BADGER_TIMEOUT") {
		t.Fatalf("expected timeout error, got %v", err)
	}
}

func TestHTTPBridgeConnectionFailureIsReported(t *testing.T) {
	b := newHTTPBridge(t, "http://127.0.0.1:1/mcp", func() string { return "" })
	status := b.Status(context.Background())
	if status["connected"] != false || status["error"] == nil {
		t.Fatalf("status = %#v", status)
	}
	if _, err := b.List(context.Background(), "", false, false); err == nil {
		t.Fatal("expected connection error from List")
	}
}

func TestToCallToolResultPreservesRawStructuredAndImage(t *testing.T) {
	res := &ToolCallResult{
		IsError:           true,
		StructuredContent: json.RawMessage(`{"n":9007199254740993}`),
		Content: []json.RawMessage{
			json.RawMessage(`{"type":"text","text":"hi"}`),
			json.RawMessage(`{"type":"image","data":"aGVsbG8=","mimeType":"image/png"}`),
		},
	}
	out := toCallToolResult(res)
	if !out.IsError || len(out.Content) != 2 {
		t.Fatalf("out = %#v", out)
	}
	img, ok := out.Content[1].(*mcp.ImageContent)
	if !ok || string(img.Data) != "hello" || img.MIMEType != "image/png" {
		t.Fatalf("image data must be decoded raw bytes (no double base64): %#v", out.Content[1])
	}
	if raw, ok := out.StructuredContent.(json.RawMessage); !ok || !bytes.Contains(raw, []byte("9007199254740993")) {
		t.Fatalf("structured = %#v", out.StructuredContent)
	}
}

func TestGroupClassificationAndSummarize(t *testing.T) {
	cases := map[string]string{
		"apk_analyze":            "apk",
		"analysis_read":          "source",
		"traffic_security_audit": "audit",
		"security_report":        "audit",
		"hook_generate":          "frida",
		"proxy_start":            "traffic",
		"auto_reverse":           "automation",
		"adb_shell":              "device",
		"ui_tap":                 "overlap",
		"some_future_tool":       "other",
	}
	for name, want := range cases {
		if got := toolGroup(name); got != want {
			t.Errorf("toolGroup(%q) = %q, want %q", name, got, want)
		}
	}
	if got := summarize("First sentence. Second sentence."); got != "First sentence." {
		t.Errorf("summarize = %q", got)
	}
	if got := summarize("第一行\n第二行"); got != "第一行" {
		t.Errorf("summarize newline = %q", got)
	}
	long := strings.Repeat("长", 200)
	if got := summarize(long); len([]rune(got)) != 140 {
		t.Errorf("summarize long len = %d", len([]rune(got)))
	}
}

func TestRegisterExposesGatewayToolSchema(t *testing.T) {
	srv, _ := newHTTPFake(t)
	b := newHTTPBridge(t, srv.URL, func() string { return "" })
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	Register(server, b) // panics if the input schema cannot be derived
	ct, st := mcp.NewInMemoryTransports()
	clientSession, err := server.Connect(context.Background(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer clientSession.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, nil)
	cs, err := client.Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tools, err := cs.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 1 || tools.Tools[0].Name != "badger" {
		t.Fatalf("tools = %#v", tools.Tools)
	}
	raw, _ := json.Marshal(tools.Tools[0].InputSchema)
	if !bytes.Contains(raw, []byte(`"action"`)) || !bytes.Contains(raw, []byte(`"tool"`)) || !bytes.Contains(raw, []byte(`"args"`)) {
		t.Fatalf("schema missing fields: %s", raw)
	}
}

// ── stdio transport tests ────────────────────────────────────────────

// TestBadgerHelperProcess is a tiny fake Badger MCP server over stdio.  It is
// only active when GO_WANT_BADGER_HELPER=1 (set by the stdio tests).
func TestBadgerHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_BADGER_HELPER") != "1" {
		return
	}
	fake := &fakeBadger{}
	reader := bufio.NewReaderSize(os.Stdin, 1<<20)
	for {
		line, err := reader.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			var req struct {
				JSONRPC string          `json:"jsonrpc"`
				ID      json.RawMessage `json:"id"`
				Method  string          `json:"method"`
				Params  json.RawMessage `json:"params"`
			}
			if json.Unmarshal(trimmed, &req) == nil && req.Method != "" {
				rpcReq := rpcRequest{Method: req.Method, Params: json.RawMessage(req.Params)}
				respond, payload := fake.handle(rpcReq)
				if respond && len(req.ID) > 0 && string(req.ID) != "null" {
					_ = writeRPC(os.Stdout, req.ID, payload)
				}
				if os.Getenv("GO_WANT_BADGER_WEDGE") == "1" && req.Method == "tools/list" {
					// Simulate a wedged child that stops reading stdin.
					time.Sleep(30 * time.Second)
					os.Exit(0)
				}
			}
		}
		if err != nil {
			os.Exit(0)
		}
	}
}

func newStdioBridge(t *testing.T, serial string) *Bridge {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("stdio test wrapper uses a POSIX shell script")
	}
	t.Setenv("GO_WANT_BADGER_HELPER", "1")
	dir := t.TempDir()
	script := filepath.Join(dir, "fake-badger.sh")
	body := fmt.Sprintf("#!/bin/sh\nexec '%s' -test.run=^TestBadgerHelperProcess$ -- \"$@\"\n", strings.ReplaceAll(os.Args[0], "'", `'\''`))
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	b := New(Config{
		BinaryPath: script,
		ADBPath:    "/opt/homebrew/bin/adb",
		Timeout:    5 * time.Second,
		Serial:     func() string { return serial },
		Logf:       func(string, ...any) {},
	})
	t.Cleanup(func() { _ = b.Close() })
	return b
}

func TestStdioBridgeLifecycleAndCalls(t *testing.T) {
	b := newStdioBridge(t, "emulator-5554")
	ctx := context.Background()

	status := b.Status(ctx)
	if status["connected"] != true || status["mode"] != "stdio" || status["server_version"] != "1.3.8" {
		t.Fatalf("status = %#v", status)
	}
	list, err := b.List(ctx, "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := list["groups"].(map[string][]map[string]any)["audit"]; !ok {
		t.Fatalf("missing audit group: %#v", list)
	}
	res, err := b.Call(ctx, "system_status", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError || !strings.Contains(string(res.StructuredContent), `"selected_serial":"emulator-5554"`) {
		t.Fatalf("result = %#v content=%s", res, res.StructuredContent)
	}
	// Close then call again: bridge must reconnect transparently.
	if err := b.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	res, err = b.Call(ctx, "system_status", nil)
	if err != nil {
		t.Fatalf("call after close: %v", err)
	}
	if res.IsError {
		t.Fatal("call after close returned isError")
	}
}

func TestStdioBridgeReportsMissingBinary(t *testing.T) {
	b := New(Config{BinaryPath: filepath.Join(t.TempDir(), "missing-badger"), Logf: func(string, ...any) {}})
	t.Cleanup(func() { _ = b.Close() })
	if _, err := b.Call(context.Background(), "system_status", nil); err == nil {
		t.Fatal("expected error for missing binary")
	}
}

func TestStdioBridgeReconnectsAfterChildExit(t *testing.T) {
	b := newStdioBridge(t, "emulator-5554")
	ctx := context.Background()
	if _, err := b.Call(ctx, "system_status", nil); err != nil {
		t.Fatal(err)
	}
	if err := b.lock(ctx); err != nil {
		t.Fatal(err)
	}
	old := b.tr.(*stdioTransport)
	b.unlock()
	if err := old.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-old.done:
	case <-time.After(3 * time.Second):
		t.Fatal("child did not exit")
	}
	// The next call must notice the dead child and reconnect before sending.
	res, err := b.Call(ctx, "system_status", nil)
	if err != nil {
		t.Fatalf("call after child exit: %v", err)
	}
	if res.IsError {
		t.Fatal("call after child exit returned isError")
	}
	if err := b.lock(ctx); err != nil {
		t.Fatal(err)
	}
	newTr := b.tr
	b.unlock()
	if newTr == transport(old) {
		t.Fatal("transport was not replaced after child exit")
	}
}

func TestBridgeCallRespectsContextWhileLocked(t *testing.T) {
	srv, _ := newHTTPFake(t)
	b := newHTTPBridge(t, srv.URL, func() string { return "" })
	ctx := context.Background()
	if err := b.lock(ctx); err != nil {
		t.Fatal(err)
	}
	defer b.unlock()
	cctx, cancel := context.WithTimeout(ctx, 60*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := b.Call(cctx, "system_status", nil)
	if err == nil || !strings.Contains(err.Error(), "BADGER_TIMEOUT") {
		t.Fatalf("expected BADGER_TIMEOUT while bridge is busy, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Call blocked past context deadline: %s", elapsed)
	}
}

func TestStdioBridgeWedgedChildWriteTimesOut(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("stdio test wrapper uses a POSIX shell script")
	}
	t.Setenv("GO_WANT_BADGER_WEDGE", "1")
	b := newStdioBridge(t, "")
	b.timeout = 400 * time.Millisecond
	ctx := context.Background()
	if _, err := b.List(ctx, "", false, false); err != nil {
		t.Fatalf("list before wedge: %v", err)
	}
	// A payload larger than the pipe buffer blocks unless writeLine honours ctx.
	huge := strings.Repeat("x", 512*1024)
	start := time.Now()
	_, err := b.Call(ctx, "system_status", map[string]any{"pad": huge})
	if err == nil || !strings.Contains(err.Error(), "BADGER_TIMEOUT") {
		t.Fatalf("expected BADGER_TIMEOUT for wedged child, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("Call blocked on write past timeout: %s", elapsed)
	}
}
