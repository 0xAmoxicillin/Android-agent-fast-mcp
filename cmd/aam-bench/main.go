package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type sample struct {
	Min  time.Duration
	P50  time.Duration
	P95  time.Duration
	P99  time.Duration
	Max  time.Duration
	Mean time.Duration
}

func main() {
	var (
		mcpBinary  = flag.String("mcp", "./bin/aam-mcp", "AAM MCP binary")
		adbPath    = flag.String("adb", "adb", "adb executable")
		emulator   = flag.String("emulator", "", "emulator executable")
		serial     = flag.String("serial", "", "default device serial")
		a11yPort   = flag.Int("a11y-port", 0, "optional accessibility helper port")
		iterations = flag.Int("n", 20, "number of measured calls")
		tapX       = flag.Int("tap-x", -1, "optional tap x coordinate")
		tapY       = flag.Int("tap-y", -1, "optional tap y coordinate")
		snapMode   = flag.String("mode", "auto", "snapshot mode: auto, tree, or screenshot")
	)
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	args := []string{"--adb", *adbPath}
	if *emulator != "" {
		args = append(args, "--emulator", *emulator)
	}
	if *serial != "" {
		args = append(args, "--serial", *serial)
	}
	if *a11yPort > 0 {
		args = append(args, "--a11y-port", fmt.Sprintf("%d", *a11yPort))
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "aam-bench", Version: "0.2.0"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{
		Command: exec.Command(*mcpBinary, args...),
	}, nil)
	if err != nil {
		fatal("connect: %v", err)
	}
	defer session.Close()

	if _, err := call(ctx, session, "session", map[string]any{"action": "status"}); err != nil {
		fatal("session.status: %v", err)
	}
	if _, err := call(ctx, session, "ui", map[string]any{"action": "snapshot", "max_elements": 40, "mode": *snapMode}); err != nil {
		fatal("warmup snapshot: %v", err)
	}

	samples := make([]time.Duration, 0, *iterations)
	for i := 0; i < *iterations; i++ {
		start := time.Now()
		if _, err := call(ctx, session, "ui", map[string]any{"action": "snapshot", "max_elements": 40, "mode": *snapMode}); err != nil {
			fatal("snapshot %d: %v", i, err)
		}
		samples = append(samples, time.Since(start))
	}
	fmt.Printf("ui.snapshot mode=%s n=%d %s\n", *snapMode, len(samples), stats(samples))

	if *tapX >= 0 && *tapY >= 0 {
		tapSamples := make([]time.Duration, 0, *iterations)
		for i := 0; i < *iterations; i++ {
			start := time.Now()
			if _, err := call(ctx, session, "ui", map[string]any{
				"action": "tap",
				"x":      *tapX,
				"y":      *tapY,
			}); err != nil {
				fatal("tap %d: %v", i, err)
			}
			tapSamples = append(tapSamples, time.Since(start))
		}
		fmt.Printf("ui.tap n=%d %s\n", len(tapSamples), stats(tapSamples))
	}
}

func call(ctx context.Context, session *mcp.ClientSession, name string, arguments map[string]any) (map[string]any, error) {
	result, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      name,
		Arguments: arguments,
	})
	if err != nil {
		return nil, err
	}
	if result.IsError {
		return nil, fmt.Errorf("tool error: %s", text(result))
	}
	if value, ok := result.StructuredContent.(map[string]any); ok {
		return value, nil
	}
	encoded, _ := json.Marshal(result.StructuredContent)
	var value map[string]any
	_ = json.Unmarshal(encoded, &value)
	return value, nil
}

func text(result *mcp.CallToolResult) string {
	for _, content := range result.Content {
		if value, ok := content.(*mcp.TextContent); ok {
			return value.Text
		}
	}
	return ""
}

func stats(values []time.Duration) string {
	if len(values) == 0 {
		return "no samples"
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	var total time.Duration
	for _, value := range values {
		total += value
	}
	return fmt.Sprintf("min=%s p50=%s p95=%s p99=%s max=%s mean=%s",
		values[0].Round(time.Millisecond),
		percentile(values, 0.50).Round(time.Millisecond),
		percentile(values, 0.95).Round(time.Millisecond),
		percentile(values, 0.99).Round(time.Millisecond),
		values[len(values)-1].Round(time.Millisecond),
		(total / time.Duration(len(values))).Round(time.Millisecond),
	)
}

func percentile(values []time.Duration, p float64) time.Duration {
	if len(values) == 1 {
		return values[0]
	}
	index := int(float64(len(values)-1) * p)
	return values[index]
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
