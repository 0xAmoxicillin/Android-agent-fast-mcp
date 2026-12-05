package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type demo struct {
	client  *mcp.ClientSession
	outDir  string
	report  *os.File
	actions *os.File
	index   int
}

func main() {
	var (
		mcpBinary = flag.String("mcp", "./bin/aam-mcp", "AAM MCP binary")
		adbPath   = flag.String("adb", "adb", "adb executable")
		emulator  = flag.String("emulator", "", "emulator executable")
		outDir    = flag.String("out", "", "output directory")
		maxApps   = flag.Int("max-apps", 0, "maximum apps to launch, 0 means all")
		swipes    = flag.Int("swipes", 8, "number of human-like swipes")
	)
	flag.Parse()

	if *outDir == "" {
		*outDir = filepath.Join("demo-runs", time.Now().Format("20060102-150405"))
	}
	if err := os.MkdirAll(filepath.Join(*outDir, "screens"), 0o755); err != nil {
		fatal("%v", err)
	}
	report, err := os.Create(filepath.Join(*outDir, "report.md"))
	if err != nil {
		fatal("%v", err)
	}
	defer report.Close()
	actions, err := os.Create(filepath.Join(*outDir, "actions.jsonl"))
	if err != nil {
		fatal("%v", err)
	}
	defer actions.Close()
	fmt.Fprintln(report, "# AAM MuMu Demo")
	fmt.Fprintln(report)
	fmt.Fprintf(report, "Started: %s\n\n", time.Now().Format(time.RFC3339))

	args := []string{"--adb", *adbPath}
	if *emulator != "" {
		args = append(args, "--emulator", *emulator)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "aam-demo", Version: "0.1.0"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{
		Command: exec.Command(*mcpBinary, args...),
	}, nil)
	if err != nil {
		fatal("connect: %v", err)
	}
	defer session.Close()

	d := &demo{client: session, outDir: *outDir, report: report, actions: actions}
	if err := d.ensureDevice(ctx); err != nil {
		fatal("device: %v", err)
	}

	home, err := d.capture(ctx, "00-home")
	if err != nil {
		fatal("initial screenshot: %v", err)
	}
	fmt.Fprintf(report, "Initial screen: `%s`\n\n", filepath.Base(home))

	apps, err := d.listApps(ctx)
	if err != nil {
		fatal("app.list: %v", err)
	}
	if *maxApps > 0 && len(apps) > *maxApps {
		apps = apps[:*maxApps]
	}
	fmt.Fprintf(report, "Third-party apps: **%d**\n\n", len(apps))

	for i, pkg := range apps {
		select {
		case <-ctx.Done():
			fatal("demo cancelled: %v", ctx.Err())
		default:
		}
		if err := d.launch(ctx, pkg); err != nil {
			d.logAction(map[string]any{"type": "launch", "package": pkg, "ok": false, "error": err.Error()})
			fmt.Fprintf(d.report, "- `%s` launch failed: %v\n", pkg, err)
			continue
		}
		time.Sleep(1200 * time.Millisecond)
		path, capErr := d.capture(ctx, fmt.Sprintf("app-%02d-%s", i+1, safeName(pkg)))
		if capErr != nil {
			fmt.Fprintf(d.report, "- `%s` screenshot failed: %v\n", pkg, capErr)
		} else {
			fmt.Fprintf(d.report, "- `%s` → `%s`\n", pkg, filepath.Base(path))
		}
		d.logAction(map[string]any{"type": "launch", "package": pkg, "ok": true, "screenshot": path})
		// Do not leave every demo app running: MuMu/AVD system load from
		// accumulated background apps is what makes dumpsys/uiautomator time out.
		if _, err := d.call(ctx, "app", map[string]any{"action": "stop", "package": pkg}); err != nil {
			fmt.Fprintf(d.report, "- `%s` stop failed: %v\n", pkg, err)
		}
	}

	_ = d.key(ctx, "KEYCODE_HOME")
	time.Sleep(500 * time.Millisecond)
	info, err := d.deviceInfo(ctx)
	if err != nil {
		fatal("device.info: %v", err)
	}
	screen := info.Screen
	if screen.Width <= 0 || screen.Height <= 0 {
		screen = screenInfo{Width: 1440, Height: 2560}
	}
	fmt.Fprintln(report, "\n## Human-like swipes")
	for i := 0; i < *swipes; i++ {
		x1, y1, x2, y2, duration := swipePath(screen, i)
		if _, err := d.call(ctx, "ui", map[string]any{
			"action":      "swipe",
			"x1":          x1,
			"y1":          y1,
			"x2":          x2,
			"y2":          y2,
			"duration_ms": duration,
		}); err != nil {
			fmt.Fprintf(report, "- swipe %d failed: %v\n", i+1, err)
			continue
		}
		time.Sleep(time.Duration(350+rand.Intn(500)) * time.Millisecond)
		path, capErr := d.capture(ctx, fmt.Sprintf("swipe-%02d", i+1))
		if capErr != nil {
			fmt.Fprintf(report, "- swipe %d screenshot failed: %v\n", i+1, capErr)
		} else {
			fmt.Fprintf(report, "- swipe %d: (%d,%d)→(%d,%d), %dms, screenshot `%s`\n",
				i+1, x1, y1, x2, y2, duration, filepath.Base(path))
			d.logAction(map[string]any{
				"type": "swipe", "index": i + 1, "x1": x1, "y1": y1,
				"x2": x2, "y2": y2, "duration_ms": duration, "screenshot": path,
			})
		}
	}
	fmt.Fprintln(report, "\n## Output")
	fmt.Fprintln(report, "- `screens/` PNG captures")
	fmt.Fprintln(report, "- `actions.jsonl` action log")
	fmt.Fprintln(report, "- `demo.gif` generated from the captures")
}

func (d *demo) ensureDevice(ctx context.Context) error {
	result, err := d.call(ctx, "session", map[string]any{"action": "status"})
	if err != nil {
		return err
	}
	if serial, _ := result["serial"].(string); serial != "" {
		fmt.Fprintf(d.report, "Selected device: `%s`\n\n", serial)
		return nil
	}
	if _, err := d.call(ctx, "device", map[string]any{"action": "autoconnect"}); err == nil {
		return nil
	}
	devices, err := d.call(ctx, "device", map[string]any{"action": "list"})
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(devices["devices"])
	var list []struct {
		Serial   string `json:"serial"`
		State    string `json:"state"`
		Emulator bool   `json:"emulator"`
	}
	_ = json.Unmarshal(raw, &list)
	for _, device := range list {
		if device.State == "device" && device.Emulator {
			_, err := d.call(ctx, "device", map[string]any{"action": "select", "serial": device.Serial})
			return err
		}
	}
	return fmt.Errorf("no online emulator")
}

func (d *demo) listApps(ctx context.Context) ([]string, error) {
	result, err := d.call(ctx, "app", map[string]any{"action": "list", "include_system": false})
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(result["packages"])
	var apps []string
	if err := json.Unmarshal(raw, &apps); err != nil {
		return nil, err
	}
	sort.Strings(apps)
	return apps, nil
}

func (d *demo) launch(ctx context.Context, packageName string) error {
	_, err := d.call(ctx, "app", map[string]any{"action": "launch", "package": packageName})
	return err
}

func (d *demo) key(ctx context.Context, key string) error {
	_, err := d.call(ctx, "ui", map[string]any{"action": "key", "key": key})
	return err
}

func (d *demo) capture(ctx context.Context, name string) (string, error) {
	result, err := d.callRaw(ctx, "screen", map[string]any{"action": "capture"})
	if err != nil {
		return "", err
	}
	var image []byte
	for _, content := range result.Content {
		if value, ok := content.(*mcp.ImageContent); ok {
			image = value.Data
			break
		}
	}
	if len(image) == 0 {
		return "", fmt.Errorf("screen returned no image")
	}
	path := filepath.Join(d.outDir, "screens", fmt.Sprintf("%02d-%s.png", d.index, name))
	d.index++
	if err := os.WriteFile(path, image, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

func (d *demo) call(ctx context.Context, name string, arguments map[string]any) (map[string]any, error) {
	result, err := d.callRaw(ctx, name, arguments)
	if err != nil {
		return nil, err
	}
	if value, ok := result.StructuredContent.(map[string]any); ok {
		return value, nil
	}
	raw, _ := json.Marshal(result.StructuredContent)
	var value map[string]any
	_ = json.Unmarshal(raw, &value)
	return value, nil
}

func (d *demo) callRaw(ctx context.Context, name string, arguments map[string]any) (*mcp.CallToolResult, error) {
	result, err := d.client.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		return nil, err
	}
	if result.IsError {
		return nil, fmt.Errorf("%s", firstText(result))
	}
	return result, nil
}

func (d *demo) logAction(value map[string]any) {
	value["time"] = time.Now().Format(time.RFC3339Nano)
	raw, _ := json.Marshal(value)
	fmt.Fprintln(d.actions, string(raw))
}

type screenInfo struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

type deviceInfoResult struct {
	Screen screenInfo `json:"screen"`
}

func (d *demo) deviceInfo(ctx context.Context) (deviceInfoResult, error) {
	result, err := d.call(ctx, "device", map[string]any{"action": "info"})
	if err != nil {
		return deviceInfoResult{}, err
	}
	raw, _ := json.Marshal(result["screen"])
	var info deviceInfoResult
	_ = json.Unmarshal(raw, &info.Screen)
	return info, nil
}

func firstText(result *mcp.CallToolResult) string {
	for _, content := range result.Content {
		if value, ok := content.(*mcp.TextContent); ok {
			return value.Text
		}
	}
	return "MCP tool failed"
}

func safeName(value string) string {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, "/", "_")
	return value
}

func swipePath(screen screenInfo, index int) (int, int, int, int, int) {
	w, h := screen.Width, screen.Height
	if w <= 0 {
		w = 1440
	}
	if h <= 0 {
		h = 2560
	}
	duration := 260 + rand.Intn(360)
	switch index % 6 {
	case 0:
		return w * 4 / 5, h / 2, w / 5, h / 2, duration
	case 1:
		return w / 2, h * 4 / 5, w / 2, h / 3, duration
	case 2:
		return w / 2, h / 3, w / 2, h * 4 / 5, duration
	case 3:
		return w / 5, h / 2, w * 4 / 5, h / 2, duration
	case 4:
		return w * 3 / 4, h * 3 / 4, w / 4, h / 4, duration
	default:
		return w / 2, h / 2, w * 3 / 4, h / 2, duration
	}
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
