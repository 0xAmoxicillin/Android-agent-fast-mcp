# Phase 1 Benchmark

Environment:

- MuMuPlayer
- Android 12
- ADB over local emulator port
- `aam-bench`, 10 measured calls after warmup

Results:

| Operation | p50 | p95 | p99 | max |
|---|---:|---:|---:|---:|
| `ui.snapshot` screenshot fallback | 229ms | 234ms | 234ms | 235ms |
| `ui.tap` by coordinates | 18ms | 22ms | 22ms | 23ms |

Notes:

- MuMuPlayer does not expose the `uiautomator` command, so `ui.snapshot` used the screenshot fallback.
- On an Android AVD with `uiautomator` available, the normal accessibility-tree path should be measured separately.
- The click path is already in the low-millisecond range for a local emulator.
- The first cold screenshot was slower (about 840ms); the figures above are after the emulator and ADB path were warm.

Reproduce:

```bash
bin/aam-bench --n 20 --tap-x 720 --tap-y 850 \
  --adb /opt/homebrew/bin/adb \
  --emulator /path/to/Android/sdk/emulator/emulator
```

## 2026-12-04 二次实测（当前工作树）

Environment:

- AVD `Medium_Phone_API_36.0`, Android API 36, 1080x2400, headless.
- MuMuPlayer, Android 12, 1440x2560, already running while the AVD was started on `emulator-5556`.
- Client: Python stdio MCP client; each sample is a full JSON-RPC `tools/call` round trip.
- Screenshot samples include base64 image transfer; `mode=tree` samples include the uiautomator dump.
- No same-device competitor benchmark has been run yet.

Results:

| Device | Operation | n | p50 | p95 | max |
|---|---|---:|---:|---:|---:|
| AVD | `ui.tap` by coordinates | 10 | 21ms | 31ms | 41ms |
| AVD | `ui.snapshot` `mode=screenshot` | 8 | 288ms | 394ms | 1662ms |
| AVD | `ui.snapshot` `mode=tree` (uiautomator) | 3 | 2020ms | 2020ms | 2094ms |
| AVD | `screen.capture` (raw path) | 3 | 169ms | 169ms | 185ms |
| AVD | 5-step batch (5 coordinate taps) | 5 | 403ms | 434ms | 639ms |
| AVD | `emulator.start` with `wait=true` | 3 | ~2.6–3.2s | — | — |
| MuMu | `ui.tap` by coordinates | 10 | 33ms | 36ms | 40ms |
| MuMu | `ui.snapshot` `mode=screenshot` | 10 | 659ms | 694ms | 703ms |
| MuMu | `ui.snapshot` `mode=auto` (uiautomator missing → screenshot) | 3 | 700ms | 700ms | 781ms |
| MuMu | 5-step batch (5 coordinate taps) | 5 | 171ms | 172ms | 263ms |
| MuMu + a11y helper | `ui.snapshot mode=tree` (warm) | 10 | 33ms | 78ms | 81ms |
| MuMu + a11y helper | `ui.tap` by ref | 10 | 5ms | 6ms | 8ms |

Notes:

- `uiautomator dump` is the slow path on this AVD: raw adb measurements were ~2.0s with `--compressed` and ~2.3–2.6s without; MCP `mode=tree` ranged 2.0–3.2s depending on the page. `screencap -p` was ~0.16s raw, but MCP screenshot mode ranged ~0.29–0.89s with image transfer and page complexity. `mode=screenshot` is therefore the fast observation path; `mode=tree` is for element refs.
- MuMu's raw `screencap -p` is currently ~0.63s at 1440x2560, so the earlier 229ms number was not reproduced in this environment. It is kept above as historical data, not as a current claim.
- The 5-step batch row is five coordinate taps, not a tree snapshot batch; a batch that starts with `mode=tree` is dominated by the ~2s uiautomator dump. An earlier 138ms batch sample was a failed/partial batch and is not a valid 5-step success metric.
- The a11y-helper rows use the optional `tools/a11y-helper` APK and `--a11y-port 27183`; the first call includes adb forward + connect and can be ~270ms; warm calls were 30–81ms (p50 33ms in the n=10 run; 26–53ms in earlier pages). This mode is opt-in and falls back to pure ADB.
- AVD and MuMu can coexist: the second test started the AVD on `emulator-5556` while MuMu occupied `emulator-5554`, and `emulator.stop` stopped only the AVD.
- `ui.tap` is the millisecond path: 18–38ms warm via pure ADB, ~5ms via the optional a11y helper. Pure-ADB snapshot/tree remains dominated by Android's `uiautomator` process startup and UI idle wait; the helper brings warm tree dumps to ~33ms (30–81ms).
