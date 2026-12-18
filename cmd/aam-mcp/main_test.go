package main

import "testing"

func TestResolveBadgerGateway(t *testing.T) {
	t.Setenv("BADGER_MCP_BIN", "")
	t.Setenv("BADGER_MCP_URL", "")

	if bin, url := resolveBadgerGateway("/x/Badger", "", true); bin != "" || url != "" {
		t.Fatalf("--no-badger should disable: %q %q", bin, url)
	}
	if bin, url := resolveBadgerGateway("/x/Badger", "", false); bin != "/x/Badger" || url != "" {
		t.Fatalf("bin flag = %q %q", bin, url)
	}
	if bin, url := resolveBadgerGateway("", "http://127.0.0.1:8765/mcp", false); bin != "" || url != "http://127.0.0.1:8765/mcp" {
		t.Fatalf("url flag = %q %q", bin, url)
	}
	// URL wins when both are supplied.
	if bin, url := resolveBadgerGateway("/x/Badger", "http://127.0.0.1:8765", false); bin != "" || url != "http://127.0.0.1:8765" {
		t.Fatalf("url precedence = %q %q", bin, url)
	}
	t.Setenv("BADGER_MCP_BIN", "/env/Badger")
	if bin, url := resolveBadgerGateway("", "", false); bin != "/env/Badger" || url != "" {
		t.Fatalf("env bin = %q %q", bin, url)
	}
	t.Setenv("BADGER_MCP_BIN", "")
	t.Setenv("BADGER_MCP_URL", "http://127.0.0.1:9999/mcp")
	if bin, url := resolveBadgerGateway("", "", false); bin != "" || url != "http://127.0.0.1:9999/mcp" {
		t.Fatalf("env url = %q %q", bin, url)
	}
	// Explicit flags beat environment variables.
	if bin, url := resolveBadgerGateway("/flag/Badger", "", false); bin != "/flag/Badger" || url != "" {
		t.Fatalf("flag beats env = %q %q", bin, url)
	}
	// Nothing configured -> gateway stays off (no implicit auto-enable).
	t.Setenv("BADGER_MCP_BIN", "")
	t.Setenv("BADGER_MCP_URL", "")
	if bin, url := resolveBadgerGateway("", "", false); bin != "" || url != "" {
		t.Fatalf("unconfigured gateway should stay off: %q %q", bin, url)
	}
}
