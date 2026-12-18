// Package badger is an optional gateway that exposes the Badger Android
// security workbench (APK/JADX analysis, Frida hooks, MITM proxy, traffic and
// API auditing, reports) through a single MCP tool on the AAM server.
//
// The gateway talks JSON-RPC 2.0 to a Badger MCP server, either as a lazily
// spawned stdio child process or over Badger's local HTTP endpoint.  It is
// disabled unless configured, so AAM keeps its 7-tool footprint by default.
package badger

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	DefaultTimeout    = 300 * time.Second
	initTimeout       = 30 * time.Second
	serialSyncTimeout = 30 * time.Second
	maxResponseBytes  = 32 << 20
	maxStderrLine     = 512
)

// Config configures a Bridge.
type Config struct {
	// BinaryPath is the Badger MCP executable (for example
	// /Applications/Badger.app/Contents/MacOS/Badger on macOS, Badger.exe on
	// Windows, or a wrapper script around `python main.py`).  Used when URL is
	// empty.
	BinaryPath string
	// URL is a running Badger MCP HTTP endpoint (for example
	// http://127.0.0.1:8765/mcp).  Takes precedence over BinaryPath.
	URL string
	// ADBPath is forwarded to the spawned Badger process as `--adb`.
	ADBPath string
	// EmulatorPath is forwarded to the spawned Badger process as `--emulator`.
	EmulatorPath string
	// Timeout bounds a single Badger tool call.  Defaults to DefaultTimeout.
	Timeout time.Duration
	// Serial returns AAM's currently selected device serial (may be empty).
	// When it changes, the bridge syncs it with Badger via select_device.
	Serial func() string
	// Logf receives lifecycle diagnostics; defaults to log.Printf.
	Logf func(format string, args ...any)
}

// Tool mirrors one entry of Badger's tools/list response.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// ToolCallResult mirrors Badger's MCP tools/call result.
type ToolCallResult struct {
	Content           []json.RawMessage `json:"content"`
	StructuredContent json.RawMessage   `json:"structuredContent"`
	IsError           bool              `json:"isError"`
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      *int64 `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method,omitempty"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("Badger RPC error %d: %s", e.Code, e.Message)
}

type transport interface {
	mode() string
	endpoint() string
	alive() bool
	call(ctx context.Context, req *rpcRequest) (*rpcResponse, error)
	notify(ctx context.Context, req *rpcRequest) error
	close() error
}

// Bridge is the stateful client behind the `badger` gateway tool.
type Bridge struct {
	cfg     Config
	timeout time.Duration
	logf    func(string, ...any)

	// sem (cap 1) serializes all RPC traffic and guards every field below.
	// It is context-aware so callers waiting on a slow Badger tool can cancel.
	sem           chan struct{}
	tr            transport
	nextID        int64
	connected     bool
	serverName    string
	serverVersion string
	tools         []Tool
	toolByName    map[string]Tool
	lastSerial    string
	lastSyncErr   string
	lastErr       string
}

// New creates a Bridge.  Call Close when the MCP server exits.
func New(cfg Config) *Bridge {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	logf := cfg.Logf
	if logf == nil {
		logf = log.Printf
	}
	if cfg.Serial == nil {
		cfg.Serial = func() string { return "" }
	}
	if strings.TrimSpace(cfg.URL) != "" {
		cfg.BinaryPath = ""
	}
	return &Bridge{cfg: cfg, timeout: timeout, logf: logf, sem: make(chan struct{}, 1)}
}

// lock acquires the bridge semaphore or returns when ctx is done.
func (b *Bridge) lock(ctx context.Context) error {
	select {
	case b.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (b *Bridge) unlock() { <-b.sem }

// Close terminates the spawned Badger process (if any).
func (b *Bridge) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.lock(ctx); err != nil {
		return err
	}
	defer b.unlock()
	return b.closeLocked()
}

func (b *Bridge) closeLocked() error {
	tr := b.tr
	b.connected = false
	b.tr = nil
	b.tools = nil
	b.toolByName = nil
	b.lastSerial = ""
	if tr == nil {
		return nil
	}
	return tr.close()
}

func (b *Bridge) dropTransportLocked(err error) {
	if err != nil {
		b.lastErr = err.Error()
	}
	if b.tr != nil {
		_ = b.tr.close()
	}
	b.tr = nil
	b.connected = false
	b.tools = nil
	b.toolByName = nil
	b.lastSerial = ""
}

// Mode reports "stdio", "http", or "" when unconfigured.
func (b *Bridge) Mode() string {
	if strings.TrimSpace(b.cfg.URL) != "" {
		return "http"
	}
	if strings.TrimSpace(b.cfg.BinaryPath) != "" {
		return "stdio"
	}
	return ""
}

// Endpoint returns the configured URL or binary path (safe to show to users).
func (b *Bridge) Endpoint() string {
	if strings.TrimSpace(b.cfg.URL) != "" {
		return b.cfg.URL
	}
	return b.cfg.BinaryPath
}

func (b *Bridge) newTransport() (transport, error) {
	if u := strings.TrimSpace(b.cfg.URL); u != "" {
		return newHTTPTransport(u)
	}
	path := strings.TrimSpace(b.cfg.BinaryPath)
	if path == "" {
		return nil, errors.New("Badger gateway is not configured")
	}
	return newStdioTransport(path, b.cfg.ADBPath, b.cfg.EmulatorPath), nil
}

// ensureLocked connects and performs the MCP initialize handshake.
func (b *Bridge) ensureLocked(ctx context.Context) error {
	if b.tr != nil && b.connected {
		if b.tr.alive() {
			return nil
		}
		b.dropTransportLocked(errors.New("Badger MCP process exited"))
	}
	tr, err := b.newTransport()
	if err != nil {
		b.lastErr = err.Error()
		return err
	}
	b.tr = tr
	initCtx, cancel := context.WithTimeout(ctx, initTimeout)
	defer cancel()
	resp, err := b.callLocked(initCtx, "initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "aam-badger-gateway", "version": GatewayVersion},
	})
	if err != nil {
		b.dropTransportLocked(fmt.Errorf("connect to Badger MCP (%s): %w", tr.mode(), err))
		return fmt.Errorf("connect to Badger MCP (%s): %w", tr.mode(), err)
	}
	var init struct {
		ServerInfo struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"serverInfo"`
	}
	if len(resp.Result) > 0 {
		_ = json.Unmarshal(resp.Result, &init)
	}
	b.serverName = init.ServerInfo.Name
	b.serverVersion = init.ServerInfo.Version
	if err := b.tr.notify(initCtx, &rpcRequest{JSONRPC: "2.0", Method: "notifications/initialized"}); err != nil {
		b.logf("badger gateway: initialized notification failed: %v", err)
	}
	b.connected = true
	b.lastErr = ""
	b.lastSerial = ""
	b.logf("badger gateway connected via %s (%s %s)", tr.mode(), b.serverName, b.serverVersion)
	return nil
}

func (b *Bridge) callLocked(ctx context.Context, method string, params any) (*rpcResponse, error) {
	if b.tr == nil {
		return nil, errors.New("Badger gateway is not connected")
	}
	b.nextID++
	id := b.nextID
	req := &rpcRequest{JSONRPC: "2.0", ID: &id, Method: method, Params: params}
	resp, err := b.tr.call(ctx, req)
	if err != nil {
		return nil, err
	}
	if resp == nil {
		return nil, fmt.Errorf("empty response for %s", method)
	}
	if resp.Error != nil {
		return nil, resp.Error
	}
	return resp, nil
}

func (b *Bridge) loadToolsLocked(ctx context.Context, refresh bool) error {
	if len(b.tools) > 0 && !refresh {
		return nil
	}
	resp, err := b.callLocked(ctx, "tools/list", map[string]any{})
	if err != nil {
		return fmt.Errorf("badger tools/list: %w", err)
	}
	var parsed struct {
		Tools []Tool `json:"tools"`
	}
	if err := json.Unmarshal(resp.Result, &parsed); err != nil {
		return fmt.Errorf("badger tools/list: %w", err)
	}
	b.tools = parsed.Tools
	b.toolByName = make(map[string]Tool, len(parsed.Tools))
	for _, tool := range parsed.Tools {
		b.toolByName[tool.Name] = tool
	}
	return nil
}

// ensureAndLoadLocked connects and loads the tool catalog, resetting the
// connection once if the child process died.
func (b *Bridge) ensureAndLoadLocked(ctx context.Context, refresh bool) error {
	if err := b.ensureLocked(ctx); err != nil {
		return err
	}
	if err := b.loadToolsLocked(ctx, refresh); err != nil {
		// The process may have exited between calls; retry once on a fresh connection.
		b.dropTransportLocked(err)
		if err2 := b.ensureLocked(ctx); err2 != nil {
			return err2
		}
		if err2 := b.loadToolsLocked(ctx, refresh); err2 != nil {
			b.dropTransportLocked(err2)
			return err2
		}
	}
	return nil
}

// Status returns gateway diagnostics without failing the MCP call.
func (b *Bridge) Status(ctx context.Context) map[string]any {
	mode := b.Mode()
	out := map[string]any{
		"configured": mode != "",
		"mode":       mode,
		"endpoint":   b.Endpoint(),
		"timeout_s":  int(b.timeout / time.Second),
	}
	if mode == "" {
		return out
	}
	if err := b.lock(ctx); err != nil {
		out["connected"] = false
		out["error"] = err.Error()
		return out
	}
	defer b.unlock()
	callCtx, cancel := context.WithTimeout(ctx, initTimeout)
	defer cancel()
	if err := b.ensureAndLoadLocked(callCtx, false); err != nil {
		out["connected"] = false
		out["error"] = err.Error()
		return out
	}
	out["connected"] = true
	out["server_name"] = b.serverName
	out["server_version"] = b.serverVersion
	out["tool_count"] = len(b.tools)
	out["aam_serial"] = b.cfg.Serial()
	out["synced_serial"] = b.lastSerial
	if b.lastSyncErr != "" {
		out["serial_sync_error"] = b.lastSyncErr
	}
	return out
}

// syncSerialLocked mirrors AAM's selected serial into the Badger session.
// Failure is recorded but never blocks the requested tool call.
func (b *Bridge) syncSerialLocked(ctx context.Context) {
	serial := strings.TrimSpace(b.cfg.Serial())
	if serial == "" || serial == b.lastSerial {
		return
	}
	if _, ok := b.toolByName["select_device"]; !ok {
		return
	}
	if ctx.Err() != nil {
		return
	}
	syncCtx, cancel := context.WithTimeout(ctx, serialSyncTimeout)
	defer cancel()
	resp, err := b.callLocked(syncCtx, "tools/call", map[string]any{
		"name":      "select_device",
		"arguments": map[string]any{"serial": serial},
	})
	if err != nil {
		b.lastSyncErr = err.Error()
		b.logf("badger gateway: select_device(%s) failed: %v", serial, err)
		return
	}
	var result ToolCallResult
	if len(resp.Result) > 0 {
		_ = json.Unmarshal(resp.Result, &result)
	}
	if result.IsError {
		msg := contentText(result)
		if msg == "" {
			msg = "select_device returned isError"
		}
		b.lastSyncErr = msg
		b.logf("badger gateway: select_device(%s) error: %s", serial, msg)
		return
	}
	b.lastSerial = serial
	b.lastSyncErr = ""
	b.logf("badger gateway: synced serial %s to Badger", serial)
}

// Call runs one Badger tool and returns its raw MCP result.
func (b *Bridge) Call(ctx context.Context, tool string, args map[string]any) (*ToolCallResult, error) {
	tool = strings.TrimSpace(tool)
	if tool == "" {
		return nil, errors.New("INVALID_ARGUMENT: tool is required for action=call")
	}
	if args == nil {
		args = map[string]any{}
	}
	callCtx, cancel := context.WithTimeout(ctx, b.timeout)
	defer cancel()
	if err := b.lock(callCtx); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("BADGER_TIMEOUT: tool %q waited %s for a busy gateway", tool, b.timeout)
		}
		return nil, fmt.Errorf("BADGER_CANCELED: tool %q: %w", tool, err)
	}
	defer b.unlock()
	if err := b.ensureAndLoadLocked(callCtx, false); err != nil {
		return nil, err
	}
	if _, ok := b.toolByName[tool]; !ok {
		return nil, fmt.Errorf("UNKNOWN_TOOL: Badger has no tool %q; call badger(action=\"list\") to see available tools", tool)
	}
	b.syncSerialLocked(callCtx)
	resp, err := b.callLocked(callCtx, "tools/call", map[string]any{
		"name":      tool,
		"arguments": args,
	})
	if err != nil {
		if callCtx.Err() != nil {
			b.dropTransportLocked(err)
			if errors.Is(callCtx.Err(), context.DeadlineExceeded) {
				return nil, fmt.Errorf("BADGER_TIMEOUT: tool %q exceeded %s", tool, b.timeout)
			}
			return nil, fmt.Errorf("BADGER_CANCELED: tool %q: %w", tool, ctx.Err())
		}
		if b.tr != nil && b.tr.mode() == "stdio" {
			// A dead child process poisons only this call; reconnect next time.
			b.dropTransportLocked(err)
		}
		return nil, fmt.Errorf("BADGER_ERROR: tool %q: %w", tool, err)
	}
	var result ToolCallResult
	if len(resp.Result) > 0 {
		if err := json.Unmarshal(resp.Result, &result); err != nil {
			return nil, fmt.Errorf("BADGER_ERROR: invalid tools/call result: %w", err)
		}
	}
	return &result, nil
}

func contentText(result ToolCallResult) string {
	var buf strings.Builder
	for _, raw := range result.Content {
		var item struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(raw, &item) == nil && item.Type == "text" {
			buf.WriteString(item.Text)
			buf.WriteString("\n")
		}
	}
	return strings.TrimSpace(buf.String())
}

// Help returns the full description and input schema of one Badger tool.
func (b *Bridge) Help(ctx context.Context, tool string) (map[string]any, error) {
	tool = strings.TrimSpace(tool)
	if tool == "" {
		return nil, errors.New("INVALID_ARGUMENT: tool is required for action=help")
	}
	callCtx, cancel := context.WithTimeout(ctx, b.timeout)
	defer cancel()
	if err := b.lock(callCtx); err != nil {
		return nil, err
	}
	defer b.unlock()
	if err := b.ensureAndLoadLocked(callCtx, false); err != nil {
		return nil, err
	}
	entry, ok := b.toolByName[tool]
	if !ok {
		return nil, fmt.Errorf("UNKNOWN_TOOL: Badger has no tool %q; call badger(action=\"list\") to see available tools", tool)
	}
	var schema any
	if len(entry.InputSchema) > 0 {
		if err := json.Unmarshal(entry.InputSchema, &schema); err != nil {
			schema = json.RawMessage(entry.InputSchema)
		}
	}
	return map[string]any{
		"name":         entry.Name,
		"group":        toolGroup(entry.Name),
		"overlaps_aam": isOverlap(entry.Name),
		"description":  entry.Description,
		"input_schema": schema,
		"usage": map[string]any{
			"gateway_action": "call",
			"tool":           entry.Name,
			"args":           "object matching input_schema",
		},
	}, nil
}

// List returns the compact Badger tool catalog grouped by capability.
func (b *Bridge) List(ctx context.Context, group string, all bool, refresh bool) (map[string]any, error) {
	group = strings.ToLower(strings.TrimSpace(group))
	callCtx, cancel := context.WithTimeout(ctx, b.timeout)
	defer cancel()
	if err := b.lock(callCtx); err != nil {
		return nil, err
	}
	defer b.unlock()
	if err := b.ensureAndLoadLocked(callCtx, refresh); err != nil {
		return nil, err
	}
	groups := make(map[string][]map[string]any)
	var hidden []string
	showOverlap := all || group == "overlap" || group == "all"
	for _, tool := range b.tools {
		g := toolGroup(tool.Name)
		if g == "overlap" && !showOverlap {
			hidden = append(hidden, tool.Name)
			continue
		}
		if group != "" && group != "all" && g != group {
			continue
		}
		groups[g] = append(groups[g], map[string]any{
			"name":         tool.Name,
			"summary":      summarize(tool.Description),
			"overlaps_aam": g == "overlap",
		})
	}
	if group != "" && group != "all" && !validGroup(group) {
		return nil, fmt.Errorf("INVALID_ARGUMENT: unknown group %q (want apk, source, audit, frida, traffic, automation, device, other, overlap)", group)
	}
	out := map[string]any{
		"badger": map[string]any{
			"name":          b.serverName,
			"version":       b.serverVersion,
			"mode":          b.Mode(),
			"tool_count":    len(b.tools),
			"synced_serial": b.lastSerial,
		},
		"groups": groups,
		"hint": "Call badger(action=\"help\", tool=\"<name>\") for the full JSON schema, then badger(action=\"call\", tool=\"<name>\", args={...}). " +
			"Prefer AAM's own session/device/emulator/app/ui/screen/log tools for fast device control; use Badger for APK/JADX analysis, source/device/traffic audits, Frida hooks, proxy/traffic capture, API probing and reports. Authorized testing only.",
	}
	if len(hidden) > 0 {
		out["hidden_overlaps"] = hidden
		out["hidden_note"] = "These Badger tools duplicate AAM's fast device-control tools and are hidden; pass all=true (or group=\"overlap\") to list them. They remain callable with action=\"call\"."
	}
	return out, nil
}

func summarize(description string) string {
	text := strings.TrimSpace(description)
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		text = text[:i]
	}
	if i := strings.Index(text, ". "); i > 0 {
		text = text[:i+1]
	}
	runes := []rune(text)
	if len(runes) > 140 {
		text = string(runes[:137]) + "..."
	}
	return text
}

// ── stdio transport ──────────────────────────────────────────────────

type stdioTransport struct {
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	ch       chan *rpcResponse
	done     chan struct{}
	doneOnce sync.Once
	writeMu  sync.Mutex
	readErr  error
	closed   sync.Once
}

func (t *stdioTransport) markDone() {
	t.doneOnce.Do(func() { close(t.done) })
}

func newStdioTransport(binaryPath, adbPath, emulatorPath string) *stdioTransport {
	t := &stdioTransport{
		ch:   make(chan *rpcResponse, 16),
		done: make(chan struct{}),
	}
	args := []string{"--mcp"}
	if strings.TrimSpace(adbPath) != "" {
		args = append(args, "--adb", adbPath)
	}
	if strings.TrimSpace(emulatorPath) != "" {
		args = append(args, "--emulator", emulatorPath)
	}
	cmd := exec.Command(binaryPath, args...)
	configureProcess(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.readErr = err
		t.markDone()
		return t
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.readErr = err
		t.markDone()
		return t
	}
	cmd.Stderr = os.Stderr
	t.cmd = cmd
	t.stdin = stdin
	if err := cmd.Start(); err != nil {
		t.readErr = fmt.Errorf("start %s: %w", binaryPath, err)
		t.markDone()
		return t
	}
	go t.readLoop(stdout)
	return t
}

func (t *stdioTransport) mode() string { return "stdio" }

func (t *stdioTransport) alive() bool {
	if t.cmd == nil || t.cmd.Process == nil {
		return false
	}
	select {
	case <-t.done:
		return false
	default:
		return true
	}
}

func (t *stdioTransport) endpoint() string {
	if t.cmd != nil {
		return t.cmd.Path
	}
	return ""
}

func (t *stdioTransport) readLoop(stdout io.Reader) {
	reader := bufio.NewReaderSize(stdout, 1<<20)
	for {
		line, err := reader.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			var resp rpcResponse
			if json.Unmarshal(trimmed, &resp) == nil && resp.Method == "" && len(resp.ID) > 0 && string(resp.ID) != "null" {
				select {
				case t.ch <- &resp:
				case <-t.done:
					return
				}
			}
		}
		if err != nil {
			t.readErr = err
			t.markDone()
			return
		}
	}
}

// writeLine writes one request line without letting a wedged child block past
// ctx: the write happens in a goroutine and the process is killed on expiry.
func (t *stdioTransport) writeLine(ctx context.Context, data []byte) error {
	if t.cmd == nil || t.cmd.Process == nil {
		return t.startError()
	}
	payload := append(append([]byte(nil), data...), '\n')
	done := make(chan error, 1)
	go func() {
		t.writeMu.Lock()
		_, err := t.stdin.Write(payload)
		t.writeMu.Unlock()
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("write to Badger MCP: %w", err)
		}
		return nil
	case <-ctx.Done():
		killProcessTree(t.cmd)
		t.markDone()
		return ctx.Err()
	case <-t.done:
		select {
		case err := <-done:
			if err != nil {
				return fmt.Errorf("write to Badger MCP: %w", err)
			}
		case <-time.After(100 * time.Millisecond):
		}
		return t.exitError()
	}
}

func (t *stdioTransport) call(ctx context.Context, req *rpcRequest) (*rpcResponse, error) {
	if t.cmd == nil || t.cmd.Process == nil {
		return nil, t.startError()
	}
	data, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if err := t.writeLine(ctx, data); err != nil {
		return nil, err
	}
	for {
		select {
		case resp := <-t.ch:
			if resp == nil {
				return nil, t.exitError()
			}
			if idMatches(resp.ID, req.ID) {
				return resp, nil
			}
		case <-t.done:
			// Drain a response that raced with process exit.
			select {
			case resp := <-t.ch:
				if resp != nil && idMatches(resp.ID, req.ID) {
					return resp, nil
				}
			default:
			}
			return nil, t.exitError()
		case <-ctx.Done():
			// Kill the whole process tree immediately so a timed-out long tool
			// cannot keep running; the caller reconnects lazily on the next call.
			killProcessTree(t.cmd)
			t.markDone()
			return nil, ctx.Err()
		}
	}
}

func (t *stdioTransport) notify(ctx context.Context, req *rpcRequest) error {
	data, err := json.Marshal(req)
	if err != nil {
		return err
	}
	return t.writeLine(ctx, data)
}

func (t *stdioTransport) startError() error {
	if t.readErr != nil {
		return t.readErr
	}
	return errors.New("Badger MCP process was not started")
}

func (t *stdioTransport) exitError() error {
	if t.readErr != nil && !errors.Is(t.readErr, io.EOF) {
		return fmt.Errorf("Badger MCP process exited: %w", t.readErr)
	}
	return errors.New("Badger MCP process exited")
}

func (t *stdioTransport) close() error {
	var firstErr error
	t.closed.Do(func() {
		if t.stdin != nil {
			_ = t.stdin.Close()
		}
		if t.cmd != nil && t.cmd.Process != nil {
			waitCh := make(chan error, 1)
			go func() { waitCh <- t.cmd.Wait() }()
			select {
			case err := <-waitCh:
				if err != nil && !errors.Is(err, os.ErrProcessDone) {
					firstErr = err
				}
			case <-time.After(3 * time.Second):
				killProcessTree(t.cmd)
				<-waitCh
			}
		}
		t.markDone()
	})
	return firstErr
}

func idMatches(raw json.RawMessage, want *int64) bool {
	if want == nil {
		return false
	}
	var got int64
	if err := json.Unmarshal(raw, &got); err == nil {
		return got == *want
	}
	return string(bytes.TrimSpace(raw)) == fmt.Sprintf("%d", *want)
}

// ── HTTP transport ───────────────────────────────────────────────────

type httpTransport struct {
	url    string
	client *http.Client
}

func newHTTPTransport(endpoint string) (*httpTransport, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("invalid Badger URL %q", endpoint)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("invalid Badger URL scheme %q", parsed.Scheme)
	}
	if parsed.Path == "" || parsed.Path == "/" {
		parsed.Path = "/mcp"
	}
	return &httpTransport{url: parsed.String(), client: &http.Client{}}, nil
}

func (t *httpTransport) mode() string     { return "http" }
func (t *httpTransport) endpoint() string { return t.url }
func (t *httpTransport) alive() bool      { return true }

func (t *httpTransport) call(ctx context.Context, req *rpcRequest) (*rpcResponse, error) {
	data, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, t.url, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	resp, err := t.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxResponseBytes {
		return nil, fmt.Errorf("Badger HTTP response exceeds %d bytes", maxResponseBytes)
	}
	if resp.StatusCode != http.StatusOK {
		text := strings.TrimSpace(string(body))
		if len(text) > maxStderrLine {
			text = text[:maxStderrLine]
		}
		return nil, fmt.Errorf("Badger HTTP %d: %s", resp.StatusCode, text)
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, errors.New("Badger HTTP returned an empty response")
	}
	var out rpcResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("Badger HTTP response is not JSON: %w", err)
	}
	return &out, nil
}

func (t *httpTransport) notify(ctx context.Context, req *rpcRequest) error {
	data, err := json.Marshal(req)
	if err != nil {
		return err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, t.url, bytes.NewReader(data))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := t.client.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("Badger HTTP %d for notification", resp.StatusCode)
	}
	return nil
}

func (t *httpTransport) close() error { return nil }
