<div align="center">

# Android Agent Fast MCP

**A fast, stable, precise pair of hands for Android agents.**

![Go](https://img.shields.io/badge/Go-1.24-00ADD8?style=flat-square&logo=go)
![MCP](https://img.shields.io/badge/MCP-stdio-7C3AED?style=flat-square&logo=go)
![Tools](https://img.shields.io/badge/tools-7-111827?style=flat-square)

<p>
  <a href="README.md">中文</a> · <b>English</b> · <a href="README.ko.md">한국어</a>
</p>

</div>

Android Agent Fast MCP (AAM) is a lightweight MCP server that gives an agent **7 tools** to observe and control Android emulators over pure ADB, with an optional accessibility helper for emulators without `uiautomator`.

An optional **`badger` gateway** turns AAM into a single MCP entry point: the same 7 fast control tools, plus on-demand access to the Badger Android security workbench (APK/JADX analysis, Frida hooks, MITM proxy, traffic/API audits, reports) through one extra `badger` tool.

## Why

- `uiautomator dump` takes ~2s on AVD and blocks the agent's observation loop.
- MuMu / LDPlayer often lack `uiautomator`, leaving ordinary MCPs without a UI tree.
- Other Android MCPs expose 35–81 tools; AAM exposes 7 aggregated tools.
- Stale refs silently tap old coordinates; adb commands can hang without timeouts.

## Highlights

| Area | Result |
|---|---|
| Tool surface | 7 tools: `session/device/emulator/app/ui/screen/log` |
| Tap | **2–3ms** via helper, ~21–38ms pure ADB |
| Tree | **50–66ms** with helper; AVD uiautomator ~2s |
| Batch | 5 taps batch **~218ms** (serialized gestures) |
| Screenshot | ~1–4s on MuMu (helper black-frame fallback to ADB) |
| Safety | generation + dirty + TTL, no silent stale-ref taps |
| Fallback | `a11y > uiautomator > screenshot`; automatic fallback |
| Security gateway (optional) | 1 `badger` tool -> 68 Badger tools on demand; lazy start, +0.2 ms proxy overhead; 7 tools unless explicitly configured (flag or `BADGER_MCP_*` env) |

## Demo

A real MuMu screen recording: Settings → Network → back → `app.stop`; Gmail → `app.stop`; Developer Tools → CPU → `app.stop`.

![AAM live demo](docs/assets/aam-live.gif)

## Benchmarks

- 19/19 launchable user apps opened and clicked (partly via UI-tree refs), then `app.stop`.
- 1000 MCP calls / 1800 internal actions: **0 failures**.
- tap p50 **2.2ms**, tree p50 **50.8ms**, batch(5 taps) p50 **218ms**.

See [BENCHMARK.md](BENCHMARK.md), [COMPARISON.md](COMPARISON.md), and the [Chinese README](README.md) for full details.

## Quick start

```bash
go build -o bin/aam-mcp ./cmd/aam-mcp
go build -o bin/aam-helper ./cmd/aam-helper
bin/aam-helper setup
```

Use `mcp-config.example.json` as the MCP client config. Prefer `ui.snapshot mode=tree`; use screenshot only for Canvas/WebView/game UI or visual evidence.

### Optional: Badger security gateway

```json
{
  "mcpServers": {
    "android-agent-fast-mcp": {
      "command": "npx",
      "args": ["-y", "android-agent-fast-mcp@0.3.0", "--a11y-mode", "on",
               "--badger-mcp", "/Applications/Badger.app/Contents/MacOS/Badger"]
    }
  }
}
```

> The `badger` gateway flags are available from 0.3.0; see [mcp-config.badger.example.json](mcp-config.badger.example.json).
- `--badger-mcp <path>` (stdio child, lazy start) or `--badger-url http://127.0.0.1:8765/mcp` (running Badger GUI MCP HTTP); the gateway is opt-in and stays off unless configured; `--no-badger` ignores env/flag configuration. Enabling it delegates Badger's full toolset (adb shell, local file reads, install, Frida/proxy) to the MCP client — authorized test emulators only.
- `badger` actions: `status`, `list` (compact grouped catalog; 18 overlapping device-control tools hidden by default), `help` (full schema), `call` (pass-through with `structuredContent` / `isError` preserved).
- AAM syncs its selected serial into Badger automatically; an `apk_security_audit` result via the gateway is byte-identical to direct Badger.

## Contributors

- [0xAmoxicillin](https://github.com/0xAmoxicillin)

## Star History

[![Star History Chart](https://api.star-history.com/svg?repos=0xAmoxicillin/Android-agent-fast-mcp&type=Date)](https://star-history.com/#0xAmoxicillin/Android-agent-fast-mcp&Date)

> Star History is provided by star-history.com. The repository is public; the chart will fill in as stars arrive.
