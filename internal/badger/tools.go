package badger

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// GatewayVersion is reported in the MCP clientInfo handshake to Badger.
const GatewayVersion = "0.3.0"

// BadgerInput is the schema of the single `badger` gateway tool.
type BadgerInput struct {
	Action  string         `json:"action,omitempty" jsonschema:"status, list, help, or call"`
	Tool    string         `json:"tool,omitempty" jsonschema:"Badger tool name (required for help and call)"`
	Args    map[string]any `json:"args,omitempty" jsonschema:"arguments object passed to the Badger tool"`
	Group   string         `json:"group,omitempty" jsonschema:"optional list filter: apk, source, audit, frida, traffic, automation, device, other, or overlap"`
	All     bool           `json:"all,omitempty" jsonschema:"include Badger tools that overlap with AAM in list output"`
	Refresh bool           `json:"refresh,omitempty" jsonschema:"refresh the cached Badger tool catalog"`
}

// overlapTools are Badger tools that duplicate AAM's fast device-control
// layer.  They stay callable but are hidden from the default catalog so agents
// keep using AAM's millisecond UI path.
var overlapTools = map[string]bool{
	"adb_devices":    true,
	"select_device":  true,
	"adb_connect":    true,
	"emulator_list":  true,
	"emulator_start": true,
	"emulator_wait":  true,
	"emulator_stop":  true,
	"app_list":       true,
	"app_launch":     true,
	"app_stop":       true,
	"logcat_start":   true,
	"logcat_poll":    true,
	"logcat_stop":    true,
	"ui_dump":        true,
	"ui_tap":         true,
	"ui_text":        true,
	"ui_swipe":       true,
	"screen_capture": true,
}

func isOverlap(name string) bool { return overlapTools[name] }

func validGroup(group string) bool {
	switch group {
	case "apk", "source", "audit", "frida", "traffic", "automation", "device", "other", "overlap":
		return true
	}
	return false
}

// toolGroup classifies a Badger tool into one catalog group.
func toolGroup(name string) string {
	if isOverlap(name) {
		return "overlap"
	}
	switch {
	case name == "apk_pull" || name == "apk_decompile" || name == "apk_analyze":
		return "apk"
	case strings.HasPrefix(name, "analysis_"):
		return "source"
	case strings.HasSuffix(name, "_security_audit") || name == "security_report" || name == "security_checklist":
		return "audit"
	case name == "hooks_list" || name == "hook_generate" || strings.HasPrefix(name, "frida_"):
		return "frida"
	case name == "capture_start" || name == "capture_poll" || name == "capture_stop" ||
		strings.HasPrefix(name, "proxy_") || strings.HasPrefix(name, "traffic_") ||
		strings.HasPrefix(name, "http_") || name == "api_surface" || name == "api_scan" ||
		name == "crypto_analyze" || name == "crypto_transform":
		return "traffic"
	case strings.HasPrefix(name, "auto_") || name == "pentest_workflow":
		return "automation"
	case strings.HasPrefix(name, "adbspy_") || name == "adb_shell" || name == "app_details" ||
		name == "app_install" || name == "system_status":
		return "device"
	}
	return "other"
}

// Register adds the `badger` gateway tool to an AAM MCP server.
func Register(server *mcp.Server, bridge *Bridge) {
	mcp.AddTool(server, &mcp.Tool{
		Name: "badger",
		Description: "Gateway to the optional Badger Android security workbench (APK/JADX analysis, source/device/traffic audits, " +
			"Frida hooks, MITM proxy/traffic capture, API probing, security reports). Use AAM's own tools for fast device control. " +
			"Actions: status, list (compact catalog), help (full schema for one Badger tool), call (run one Badger tool with args). " +
			"Authorized testing only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input BadgerInput) (*mcp.CallToolResult, any, error) {
		action := strings.ToLower(strings.TrimSpace(input.Action))
		if action == "" {
			action = "status"
		}
		switch action {
		case "status":
			return nil, bridge.Status(ctx), nil
		case "list":
			out, err := bridge.List(ctx, input.Group, input.All, input.Refresh)
			if err != nil {
				return nil, nil, err
			}
			return nil, out, nil
		case "help":
			out, err := bridge.Help(ctx, input.Tool)
			if err != nil {
				return nil, nil, err
			}
			return nil, out, nil
		case "call":
			out, err := bridge.Call(ctx, input.Tool, input.Args)
			if err != nil {
				return nil, nil, err
			}
			return toCallToolResult(out), nil, nil
		default:
			return nil, nil, fmt.Errorf("UNSUPPORTED: badger action %q (want status, list, help, or call)", input.Action)
		}
	})
}

// toCallToolResult converts Badger's raw MCP result into a go-sdk result while
// preserving structuredContent exactly (as raw JSON) and isError.
func toCallToolResult(res *ToolCallResult) *mcp.CallToolResult {
	out := &mcp.CallToolResult{IsError: res.IsError}
	var structured json.RawMessage
	if len(res.StructuredContent) > 0 && string(res.StructuredContent) != "null" {
		structured = json.RawMessage(res.StructuredContent)
		out.StructuredContent = structured
	}
	for _, raw := range res.Content {
		var item struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			Data     string `json:"data"`
			MIMEType string `json:"mimeType"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			continue
		}
		switch item.Type {
		case "text":
			out.Content = append(out.Content, &mcp.TextContent{Text: item.Text})
		case "image":
			// Badger sends base64 text on the wire; MCP ImageContent.Data holds
			// the raw bytes (encoding/json base64-encodes []byte again).
			raw, err := base64.StdEncoding.DecodeString(item.Data)
			if err != nil {
				raw, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(item.Data, "="))
			}
			if err != nil {
				continue
			}
			out.Content = append(out.Content, &mcp.ImageContent{MIMEType: item.MIMEType, Data: raw})
		}
	}
	if len(out.Content) == 0 {
		if len(structured) > 0 {
			if data, err := json.Marshal(structured); err == nil {
				out.Content = []mcp.Content{&mcp.TextContent{Text: string(data)}}
			}
		} else {
			out.Content = []mcp.Content{&mcp.TextContent{Text: "{}"}}
		}
	}
	return out
}
