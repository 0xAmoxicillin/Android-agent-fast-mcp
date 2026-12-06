package aam

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type SessionInput struct {
	Action string `json:"action,omitempty" jsonschema:"status or reset"`
}

type DeviceInput struct {
	Action  string `json:"action,omitempty" jsonschema:"list, select, connect, autoconnect, disconnect, or info"`
	Serial  string `json:"serial,omitempty"`
	Address string `json:"address,omitempty"`
	Timeout int    `json:"timeout,omitempty" jsonschema:"timeout in seconds"`
}

type EmulatorInput struct {
	Action   string `json:"action,omitempty" jsonschema:"list, start, stop, or wait"`
	AVD      string `json:"avd,omitempty"`
	Serial   string `json:"serial,omitempty"`
	NoWindow bool   `json:"no_window,omitempty"`
	WipeData bool   `json:"wipe_data,omitempty"`
	Wait     bool   `json:"wait,omitempty"`
	Timeout  int    `json:"timeout,omitempty" jsonschema:"timeout in seconds"`
}

type AppInput struct {
	Action        string `json:"action,omitempty" jsonschema:"list, info, install, launch, stop, or foreground"`
	Package       string `json:"package,omitempty"`
	Activity      string `json:"activity,omitempty" jsonschema:"optional explicit launcher activity, e.g. .MainActivity"`
	APKPath       string `json:"apk_path,omitempty"`
	IncludeSystem bool   `json:"include_system,omitempty"`
}

type UIInput struct {
	Action           string      `json:"action,omitempty" jsonschema:"snapshot, tap, type, key, swipe, scroll, wait, or batch"`
	Mode             string      `json:"mode,omitempty" jsonschema:"snapshot mode: auto, tree, or screenshot; prefer tree when helper/uiautomator is available"`
	Ref              string      `json:"ref,omitempty" jsonschema:"element ref from snapshot mode=tree; requires generation"`
	Generation       int         `json:"generation,omitempty" jsonschema:"generation returned by snapshot; required when ref is set"`
	X                *int        `json:"x,omitempty" jsonschema:"device pixel x for coordinate tap"`
	Y                *int        `json:"y,omitempty" jsonschema:"device pixel y for coordinate tap"`
	Text             string      `json:"text,omitempty" jsonschema:"text to type; Unicode is supported when the optional a11y helper is connected, printable ASCII only in pure-ADB fallback"`
	Clear            bool        `json:"clear,omitempty" jsonschema:"clear the focused field before typing"`
	Key              string      `json:"key,omitempty" jsonschema:"Android key name such as KEYCODE_ENTER"`
	X1               *int        `json:"x1,omitempty" jsonschema:"swipe start x in device pixels"`
	Y1               *int        `json:"y1,omitempty" jsonschema:"swipe start y in device pixels"`
	X2               *int        `json:"x2,omitempty" jsonschema:"swipe end x in device pixels"`
	Y2               *int        `json:"y2,omitempty" jsonschema:"swipe end y in device pixels"`
	DurationMS       int         `json:"duration_ms,omitempty" jsonschema:"swipe duration in milliseconds"`
	MS               int         `json:"ms,omitempty" jsonschema:"wait duration in milliseconds"`
	Foreground       string      `json:"foreground,omitempty" jsonschema:"wait until this package is foreground"`
	Direction        string      `json:"direction,omitempty" jsonschema:"scroll direction: up, down, left, or right"`
	ResourceID       string      `json:"resource_id,omitempty" jsonschema:"wait until an element with this resource id appears"`
	GoneText         string      `json:"gone_text,omitempty" jsonschema:"wait until this text disappears from the UI tree"`
	MaxElements      int         `json:"max_elements,omitempty" jsonschema:"maximum elements returned by tree snapshot"`
	MaxWidth         int         `json:"max_width,omitempty" jsonschema:"downscale screenshot/tree fallback image to this width; 0 keeps full resolution"`
	IncludeInvisible bool        `json:"include_invisible,omitempty"`
	IncludeSystemUI  bool        `json:"include_system_ui,omitempty" jsonschema:"include com.android.systemui status bar/clock/notification nodes; default false"`
	Steps            []BatchStep `json:"steps,omitempty"`
}

type ScreenInput struct {
	Action   string `json:"action,omitempty" jsonschema:"capture"`
	MaxWidth int    `json:"max_width,omitempty" jsonschema:"downscale the PNG to this width; 0 keeps full resolution"`
}

type LogInput struct {
	Action   string `json:"action,omitempty" jsonschema:"tail or crash"`
	Lines    int    `json:"lines,omitempty"`
	Tag      string `json:"tag,omitempty"`
	Contains string `json:"contains,omitempty"`
}

func Register(server *mcp.Server, session *Session) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "session",
		Description: "Inspect or reset the Android MCP session. Call session.status first.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input SessionInput) (*mcp.CallToolResult, any, error) {
		switch input.Action {
		case "", "status":
			output, err := session.Status(ctx)
			return nil, output, err
		case "reset":
			output, err := session.Reset()
			return nil, output, err
		default:
			return nil, nil, fmt.Errorf("UNSUPPORTED: session action %q", input.Action)
		}
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "device",
		Description: "List, select, connect, autoconnect common emulator ports, disconnect, or inspect Android devices.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input DeviceInput) (*mcp.CallToolResult, any, error) {
		switch input.Action {
		case "", "list":
			devices, err := session.ListDevices(ctx)
			return nil, map[string]any{"devices": devices}, err
		case "select":
			output, err := session.Select(ctx, input.Serial)
			return nil, output, err
		case "connect":
			timeout := time.Duration(input.Timeout) * time.Second
			if timeout <= 0 {
				timeout = 30 * time.Second
			}
			output, err := session.Connect(ctx, input.Address, timeout)
			return nil, output, err
		case "autoconnect":
			output, err := session.AutoConnect(ctx)
			return nil, output, err
		case "disconnect":
			output, err := session.Disconnect(ctx, input.Serial)
			return nil, output, err
		case "info":
			output, err := session.DeviceInfo(ctx)
			return nil, output, err
		default:
			return nil, nil, fmt.Errorf("UNSUPPORTED: device action %q", input.Action)
		}
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "emulator",
		Description: "List, start, stop, or wait for Android emulators/AVDs.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input EmulatorInput) (*mcp.CallToolResult, any, error) {
		timeout := time.Duration(input.Timeout) * time.Second
		switch input.Action {
		case "", "list":
			output, err := session.EmulatorList(ctx)
			return nil, output, err
		case "start":
			output, err := session.EmulatorStart(ctx, input.AVD, input.NoWindow, input.WipeData, input.Wait, timeout)
			return nil, output, err
		case "wait":
			output, err := session.EmulatorWait(ctx, input.Serial, input.AVD, timeout)
			return nil, output, err
		case "stop":
			output, err := session.EmulatorStop(ctx, input.Serial)
			return nil, output, err
		default:
			return nil, nil, fmt.Errorf("UNSUPPORTED: emulator action %q", input.Action)
		}
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "app",
		Description: "List, inspect, install, launch, stop, or query Android apps. app.install is disabled by default.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input AppInput) (*mcp.CallToolResult, any, error) {
		switch input.Action {
		case "", "list":
			output, err := session.ListApps(ctx, input.IncludeSystem)
			return nil, output, err
		case "info":
			output, err := session.AppInfo(ctx, input.Package)
			return nil, output, err
		case "install":
			output, err := session.Install(ctx, input.APKPath)
			return nil, output, err
		case "launch":
			output, err := session.LaunchApp(ctx, input.Package, input.Activity)
			return nil, output, err
		case "stop":
			output, err := session.StopApp(ctx, input.Package)
			return nil, output, err
		case "foreground":
			output, err := session.Foreground(ctx)
			return nil, output, err
		default:
			return nil, nil, fmt.Errorf("UNSUPPORTED: app action %q", input.Action)
		}
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "ui",
		Description: "Observe and control the Android UI. Prefer snapshot mode=tree when the accessibility helper or uiautomator is available; use mode=screenshot only when the tree is unavailable, for canvas/WebView/game content, or for visual evidence. Use batch for multi-step flows.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input UIInput) (*mcp.CallToolResult, any, error) {
		switch input.Action {
		case "snapshot":
			mode := strings.ToLower(input.Mode)
			if mode != "" && mode != "auto" && mode != "tree" && mode != "screenshot" {
				return nil, nil, fmt.Errorf("INVALID_ARGUMENT: snapshot mode must be auto, tree, or screenshot")
			}
			if mode == "screenshot" {
				capture, err := session.CaptureWithWidth(ctx, input.MaxWidth)
				if err != nil {
					return nil, nil, err
				}
				return screenshotResult(capture, "screenshot", "screenshot snapshot; prefer tree when available, use coordinates for visual-only UI"), nil, nil
			}
			output, err := session.SnapshotFiltered(ctx, input.MaxElements, input.IncludeInvisible, input.IncludeSystemUI)
			if err != nil && isUIUnavailable(err) {
				capture, captureErr := session.CaptureWithWidth(ctx, input.MaxWidth)
				if captureErr == nil {
					return screenshotResult(capture, "screenshot_fallback", fmt.Sprintf("UI tree unavailable (%v)", err)), nil, nil
				}
			}
			return nil, output, err
		case "tap":
			if input.Ref == "" {
				if input.X == nil || input.Y == nil {
					return nil, nil, fmt.Errorf("INVALID_ARGUMENT: pass ref or both x and y")
				}
			} else if input.X != nil || input.Y != nil {
				return nil, nil, fmt.Errorf("INVALID_ARGUMENT: pass ref or x/y, not both")
			}
			x, y := 0, 0
			if input.X != nil {
				x = *input.X
			}
			if input.Y != nil {
				y = *input.Y
			}
			output, err := session.Tap(ctx, input.Ref, input.Generation, x, y)
			return nil, output, err
		case "type":
			output, err := session.TypeAt(ctx, input.Text, input.Clear, input.Ref, input.Generation)
			return nil, output, err
		case "key":
			output, err := session.Key(ctx, input.Key)
			return nil, output, err
		case "swipe":
			if input.X1 == nil || input.Y1 == nil || input.X2 == nil || input.Y2 == nil {
				return nil, nil, fmt.Errorf("INVALID_ARGUMENT: x1, y1, x2 and y2 are required")
			}
			output, err := session.Swipe(ctx, *input.X1, *input.Y1, *input.X2, *input.Y2, input.DurationMS)
			return nil, output, err
		case "scroll":
			return session.scroll(ctx, input.Direction)
		case "wait":
			output, err := session.WaitFor(ctx, input.MS, input.Foreground, input.Text, input.ResourceID, input.GoneText, input.IncludeSystemUI)
			return nil, output, err
		case "batch":
			if len(input.Steps) == 0 {
				return nil, nil, fmt.Errorf("INVALID_ARGUMENT: steps must not be empty")
			}
			output, err := session.Batch(ctx, input.Steps)
			if err == nil && output != nil {
				for _, result := range output.Results {
					if isUIUnavailableText(result.Error) {
						capture, captureErr := session.Capture(ctx)
						if captureErr == nil {
							body, _ := json.Marshal(output)
							payload := map[string]any{
								"mode":       "screenshot_fallback",
								"path":       capture.Path,
								"mime":       capture.MIME,
								"bytes":      capture.Bytes,
								"serial":     capture.Serial,
								"screen":     capture.Screen,
								"generation": capture.Generation,
								"stale":      capture.Stale,
								"batch":      output,
							}
							return &mcp.CallToolResult{
								StructuredContent: payload,
								Content: []mcp.Content{
									&mcp.ImageContent{MIMEType: capture.MIME, Data: capture.Data},
									&mcp.TextContent{Text: fmt.Sprintf("UI tree unavailable during batch; screenshot fallback: %s; batch: %s", capture.Path, string(body))},
								},
							}, nil, nil
						}
					}
				}
				for _, result := range output.Results {
					if result.Error != "" {
						body, _ := json.Marshal(output)
						return &mcp.CallToolResult{
							IsError:           true,
							StructuredContent: output,
							Content:           []mcp.Content{&mcp.TextContent{Text: string(body)}},
						}, nil, nil
					}
				}
			}
			return nil, output, err
		default:
			return nil, nil, fmt.Errorf("UNSUPPORTED: ui action %q", input.Action)
		}
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "screen",
		Description: "Capture a PNG screenshot with screen size and generation metadata. Use only when the UI tree is unavailable, for canvas/WebView/game content, or when visual evidence is needed.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input ScreenInput) (*mcp.CallToolResult, any, error) {
		if input.Action != "" && input.Action != "capture" {
			return nil, nil, fmt.Errorf("UNSUPPORTED: screen action %q", input.Action)
		}
		capture, err := session.CaptureWithWidth(ctx, input.MaxWidth)
		if err != nil {
			return nil, nil, err
		}
		return screenshotResult(capture, "capture", ""), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "log",
		Description: "Read bounded Android logcat output on demand. v1 does not keep a streaming log process.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input LogInput) (*mcp.CallToolResult, any, error) {
		crash := input.Action == "crash"
		if input.Action != "" && input.Action != "tail" && input.Action != "crash" {
			return nil, nil, fmt.Errorf("UNSUPPORTED: log action %q", input.Action)
		}
		output, err := session.LogTail(ctx, input.Lines, input.Tag, input.Contains, crash)
		return nil, output, err
	})
}

func screenshotResult(capture *CaptureResult, mode, note string) *mcp.CallToolResult {
	payload := map[string]any{
		"mode":         mode,
		"path":         capture.Path,
		"mime":         capture.MIME,
		"bytes":        capture.Bytes,
		"serial":       capture.Serial,
		"screen":       capture.Screen,
		"image_width":  capture.ImageWidth,
		"image_height": capture.ImageHeight,
		"source":       capture.Source,
		"generation":   capture.Generation,
		"stale":        capture.Stale,
	}
	if note != "" {
		payload["note"] = note
	}
	body, _ := json.Marshal(payload)
	return &mcp.CallToolResult{
		StructuredContent: payload,
		Content: []mcp.Content{
			&mcp.ImageContent{MIMEType: capture.MIME, Data: capture.Data},
			&mcp.TextContent{Text: string(body)},
		},
	}
}

func isUIUnavailable(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "uiautomator") ||
		strings.Contains(message, "ui_hierarchy_unavailable") ||
		strings.Contains(message, "null root node")
}

func isUIUnavailableText(message string) bool {
	message = strings.ToLower(message)
	return strings.Contains(message, "uiautomator") ||
		strings.Contains(message, "ui_hierarchy_unavailable") ||
		strings.Contains(message, "null root node")
}

func (s *Session) scroll(ctx context.Context, direction string) (*mcp.CallToolResult, any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	output, err := s.scrollLocked(ctx, direction)
	return nil, output, err
}
