# android-agent-fast-mcp

One-command npm/npx launcher for **Android Agent Fast MCP** (AAM).

```bash
npx -y android-agent-fast-mcp@0.2.0 --a11y-mode on
npx -y android-agent-fast-mcp@0.2.0 helper setup
```

MCP client configuration:

```json
{
  "mcpServers": {
    "android-agent-fast-mcp": {
      "command": "npx",
      "args": ["-y", "android-agent-fast-mcp@0.2.0", "--a11y-mode", "on"]
    }
  }
}
```

The package bundles native binaries for macOS arm64/amd64, Linux amd64/arm64,
and Windows amd64. It does not download anything at runtime. Source and
documentation: https://github.com/0xAmoxicillin/Android-agent-fast-mcp


License: MIT
