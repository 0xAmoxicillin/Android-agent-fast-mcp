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

- `uiautomator dump` is the slow path on this AVD: raw adb measurements were ~2.0s with `--compressed` and ~2.3–2.6s without; MCP `mode=tree` ranged 2.0–3.2s depending on the page. `screencap -p` was ~0.16s raw, but MCP screenshot mode ranged ~0.29–0.89s with image transfer and page complexity. `mode=screenshot` is the fallback/visual path; with the a11y helper, `mode=tree` is the fast path (tens of ms). Without the helper, AVD tree is the ~2s platform cost.
- MuMu's raw `screencap -p` is currently ~0.63s at 1440x2560, so the earlier 229ms number was not reproduced in this environment. It is kept above as historical data, not as a current claim.
- The 5-step batch row is five coordinate taps, not a tree snapshot batch; a batch that starts with `mode=tree` is dominated by the ~2s uiautomator dump. An earlier 138ms batch sample was a failed/partial batch and is not a valid 5-step success metric.
- The a11y-helper rows use the optional `tools/a11y-helper` APK and `--a11y-port 27183`; the first call includes adb forward + connect and can be ~270ms; warm calls were 30–81ms (p50 33ms in the n=10 run; 26–53ms in earlier pages). This mode is opt-in and falls back to pure ADB.
- AVD and MuMu can coexist: the second test started the AVD on `emulator-5556` while MuMu occupied `emulator-5554`, and `emulator.stop` stopped only the AVD.
- `ui.tap` is the millisecond path: 18–38ms warm via pure ADB, ~5ms via the optional a11y helper. Pure-ADB snapshot/tree remains dominated by Android's `uiautomator` process startup and UI idle wait; the helper brings warm tree dumps to ~33ms (30–81ms).

## 2026-12-04 三次实测（Codex 接入 / a11y helper 热态）

Environment:

- MuMu `emulator-5554`, Android 12, 1440x2560, density 480, model 2304FPN6DC.
- `bin/aam-mcp 0.1.0`, args `--adb /opt/homebrew/bin/adb --emulator ... --a11y-mode on`; helper APK 已安装且 `aam.helper/AamAccessibilityService` 已绑定（`session.status` 返回 `a11y_connected=true`、`preferred_backend=a11y`）。
- Client: Python stdio MCP client, each sample is a full JSON-RPC `tools/call` round trip; no LLM time included.
- 与上节 AVD/MuMu 不同机，本表只反映这台 MuMu 当前状态。

Results:

| Operation | n | p50 | p90 | p99 | max | payload |
|---|---:|---:|---:|---:|---:|---:|
| cold spawn → `initialize` | 1 | 37ms | — | — | — | — |
| `device.list` | 20 | 11ms | 12ms | 14ms | 14ms | 0.5KB |
| `session.status` | 10 | 24ms | — | 40ms | 40ms | 1.3KB |
| `ui.snapshot mode=tree`（a11y） | 30 | 55ms | 61ms | 429ms | 429ms | 26KB |
| `ui.tap` 坐标 | 30 | 0.9ms | 2.5ms | 7.4ms | 7.4ms | 0.3KB |
| `ui.tap` by ref | 10 | 1.3ms | — | — | — | 0.3KB |
| `ui.batch` 5 taps | 5 | 12ms | 24ms | — | 24ms | 1.6KB |
| `ui.swipe` 300ms | 6 | 2.3ms | 5.8ms | — | 5.8ms | 0.3KB |
| `ui.key KEYCODE_HOME` | 8 | 52ms | 102ms | — | 102ms | 0.2KB |
| `screen.capture`（白底设置页） | 6 | 164ms | 167ms | 292ms | 292ms | 337KB |
| `screen.capture`（壁纸桌面） | 8 | 1991ms | — | 3293ms | 3293ms | 3.3MB |
| `app.foreground` | 5 | 207ms | 244ms | — | 244ms | 0.2KB |
| `app.launch` 设置 | 1 | 242ms | — | — | — | — |
| `log.tail 50` | 5 | 36ms | 42ms | — | 42ms | 29KB |
| 30-step loop（tree + tap） | 30 | **57ms/step** | — | — | — | 17.5 step/s |

对比（同一台 MuMu，`--a11y-mode off`，无 helper）：

| Operation | p50 | payload |
|---|---:|---:|
| `ui.snapshot mode=tree`（screenshot fallback） | 1296ms | 2.55MB |
| `ui.snapshot mode=auto` | 988ms | 2.55MB |
| `ui.snapshot mode=screenshot` | 857ms | 2.55MB |
| `ui.tap` 坐标 | 41ms | 0.3KB |

Notes:

- helper 开/关差距约 **24x**（tree 55ms vs 1296ms）和 **45x**（tap 0.9ms vs 41ms）；纯 ADB 的点击在这一版 MuMu 上也退化到 ~41ms（上节记录为 33ms）。
- `screen.capture` 的延迟由 PNG 内容决定，不只看分辨率：纯色设置页 164ms / 337KB，复杂壁纸桌面 1.5–2.0s / 3.3MB（raw `adb exec-out screencap -p` 本身就要 665–877ms）。Agent 循环应优先 `mode=tree`，只在必须看画面时截图。
- tree 的 p99 有 429ms 长尾（helper 偶发重连/空闲等待），p50 稳定在 55ms 左右；`bin/aam-bench --n 20` 交叉验证得到 auto p50 55ms、tap p50 1ms。
- 2 次 tap 在 1ms 级别，说明坐标点击走的是 helper 的 `dispatchGesture`，不再受 `adb shell input` 进程启动成本影响。

## 2026-12-05 第三方 Agent 复测（MuMu）

来自独立 Agent 的实测，环境同样是 MuMu + `aam-mcp`：

| Operation | Result |
|---|---:|
| `aam-mcp` 启动 + `initialize` + `tools/list` | 7.1ms |
| `device.select` | 12.2ms |
| `ui.snapshot mode=tree` 冷启动 | 704.8ms |
| `ui.snapshot mode=tree` 热路径 | **10.2ms** |
| `screen.capture` 全屏 PNG（1440×2560，约 1.7MB） | **977–1031ms** |
| 19 个 App 顺序启动平均 | ~2.9s/个 |
| 5 次 swipe batch（helper） | **17ms** |
| 5 次单独 swipe | 217ms |

结论：MCP 协议/调度层不是瓶颈；tree 热路径已经进入 10ms 级。全屏截图比 tree 慢约 30–100 倍，所以 **tree 是默认观察路径，截图只做 fallback/视觉证据**。

设备侧注意：连续拉起 19 个 App 且不清理后台时，MuMu 的 `dumpsys` / `uiautomator` 可能触发 15s 超时。上层编排应在每个 App 后 `app.stop`，或分批测试；这不是 MCP 单方面延迟问题。

## 2026-12-05 当前版本压力测试（MuMu）

19 个用户 App 逐个 `launch → tree 识别 → 点击 App 内控件 → screenshot → HOME → app.stop`，12 次拟人滑动；随后 1000 次 MCP 调用压测（tap/tree/key/batch 混合）。

| 操作 | n | 成功 | p50 | p95 | p99 | max |
|---|---:|---:|---:|---:|---:|---:|
| tap | 400 | 400 | **2.0ms** | 3.3ms | 13.2ms | 69.2ms |
| tree snapshot | 300 | 300 | **48.3ms** | 52.2ms | 59.1ms | 198.6ms |
| keyevent | 200 | 200 | 25.7ms | 39.4ms | 77.5ms | 602.5ms |
| batch(5 taps) | 100 | 100 | **6.4ms** | 8.4ms | 11.2ms | 13.9ms |

1000 次调用、1800 个内部动作，0 失败。原始本机演示目录已在最终验收后清理，仓库保留汇总数据与 `docs/assets` 媒体。

App 全量操作：19/19 打开，19/19 点击成功，其中 17/19 使用 UI 树 ref 点击；12 次滑动全部成功。截图接触表：`docs/assets/stress-contact-sheet.jpg`。

## 2026-12-05 Round B：重启后复跑（MuMu）

第一轮复跑中 MuMu（已连续运行 1 天 8 小时）在 ADB 层挂死：进程 CPU 99%、ADB 端口拒绝连接。按约定直接重启 MuMu 进程后，它换到 `127.0.0.1:16416` 端口。AAM 已补上 loopback 模拟器候选识别与 serial 复核，当前版本会在重启换端口后重新校验设备身份。

用新端口在同一台 MuMu 上完整复跑，每个 App 后 `app.stop`：

| 项 | 结果 |
|---|---:|
| 用户 App | 19 |
| 成功打开 | 19/19 |
| App 内控件点击 | 19/19（17 用 ref） |
| 拟人滑动 | 12/12 |

1000 次操作压测（tap 400 / tree 300 / key 200 / batch5 100）：

| 操作 | p50 | p95 | p99 | max | 失败 |
|---|---:|---:|---:|---:|---:|
| tap | **2.2ms** | 3.5ms | 13.9ms | 63.6ms | 0/400 |
| tree | **50.8ms** | 56.8ms | 80.4ms | 114.1ms | 0/300 |
| key | 26.6ms | 38.2ms | 42.3ms | 358.7ms | 0/200 |
| batch(5 taps) | **5.6ms** | 7.3ms | 7.8ms | 55.3ms | 0/100 |

结论：重复性与第一轮一致；MuMu 挂死后重启换端口也能被 AAM 正确识别。现在遇到模拟器 ADB 挂死时，可以直接 kill 并重启 MuMu 进程。

## 2026-12-05 最终构建：同机竞品对比（MuMu）

同一台 MuMu（`127.0.0.1:16417`，Android 12，1440x2560），同一页面，完整 MCP `tools/call` 往返；每个数字都是本机实测，不是 README 估算。

| 操作 | AAM | adb-mcp v0.25.0 | mobile-mcp v1.0.21 |
|---|---:|---:|---:|
| 冷启动 initialize | **39.3ms** | 41.4ms | 2436ms |
| tree p50 / 成功率 | **52.5ms** / 30/30 | 1611ms / **0/30**（MuMu 无 `uiautomator`） | 174.8ms / 30/30 |
| tap p50 / 成功率 | **2.3ms** / 50/50 | 31.1ms / 50/50 | 25.6ms / 50/50 |
| screenshot p50 | 1–4s（黑帧回退 ADB） | 1198ms | **170ms** |
| batch 5 taps p50 | 218ms | 152ms | **130ms** |
| swipe 300ms p50 | **307ms** | 350ms | 1038ms |

说明：

- AAM 的 tree/tap/batch 走 a11y helper；截图会先尝试 `AccessibilityService.takeScreenshot`，但 MuMu 会返回黑帧，AAM 检测后回退 `screencap -p`，实测约 1–4s。mobile-mcp 截图更快，是因为它在设备上常驻了 `mobilecli` 服务；AAM 不引入额外常驻进程。
- adb-mcp 的 tree 在 MuMu 上完全不可用（`uiautomator: inaccessible or not found`）；它的 tap/screenshot/batch/swipe 仍可用。
- 三方 swipe 语义不完全相同：AAM 和 adb-mcp 是 300ms 坐标 swipe，mobile-mcp 是方向 + 距离；mobile-mcp 的 1038ms 包含其自身等待策略。

### 最终构建 1000 次压测

| 操作 | n | 成功 | p50 | p95 | p99 | max |
|---|---:|---:|---:|---:|---:|---:|
| tap | 400 | 400 | **2.2ms** | 3.7ms | 8.9ms | 66.2ms |
| tree | 300 | 300 | **50.4ms** | 58.4ms | 94.9ms | 276.2ms |
| key | 200 | 200 | 24.5ms | 41.8ms | 49.2ms | 332.2ms |
| batch(5 taps) | 100 | 100 | **218ms** | 225ms | 382ms | 382ms |

1000 次调用 / 1800 个内部动作，0 失败。19 个可启动用户 App 打开 19/19、点击 19/19（部分通过 UI 树 ref），另 1 个包无 launcher Activity；12 次滑动全过；`com.android.adbkeyboard` 无启动 Activity，按预期报 `APP_LAUNCH_FAILED`。

> 旧数据中的“5 次 swipe batch 17ms”是异步派发耗时，不代表手势完成；现在 helper 默认等待 `onCompleted`，5 次 300ms swipe 约 1.6s，这是正确的物理耗时。

## 2026-12-06 第二批 helper/控制层冒烟（MuMu）

最新 helper APK 重装后，同一台 MuMu（`127.0.0.1:16416`）验证：

| 项目 | 结果 |
|---|---|
| `app.foreground` | helper 快路径返回 `app.lawnchair` |
| `ui.key HOME/BACK` | 走 helper `global_action`，返回 `source=a11y` |
| `ui.wait text=设置` | 423ms 命中 |
| `ui.wait gone_text=设置` | 150ms 超时，返回 `TIMEOUT` |
| `ui.batch scroll` | 成功，generation 3 |
| `include_system_ui` | 默认 39 个元素；显式包含后 50 个 |
| `app.launch activity=.Settings` | 成功启动 `com.android.settings/.Settings` |
| 双 MCP 客户端（都请求 27183） | 自动分配 60711 / 60750，两个客户端 tree 均成功 |
| `ui.type ref`（Browser URL 栏） | 成功输入 `example.com`，返回 typed=11 |

说明：`foreground`/导航键/条件 wait/scroll/SystemUI 过滤/动态端口/type ref 都是真实 MCP 调用；type ref 在 Browser 的 URL 栏上完成了真实输入。

## 2026-12-06 最终 19-App + 1000 次回归（第二批构建）

同一台 MuMu（`127.0.0.1:16416`），最新 helper APK，`include_system_ui=false`：

| 项 | 结果 |
|---|---:|
| 包总数 | 20 |
| 可启动 App | 19 |
| 成功打开 | 19/19 |
| 点击成功 | 19/19（部分坐标兜底） |
| `app.stop` | 19/19 |
| tree 非空 | 17/20 |
| 通过 ref 点击 | 6 个 |

1000 次混合操作（batch 5 taps / tree / tap / HOME）：

```text
1000 次调用
1000 成功
0 失败
p50 66.7ms（batch 串行手势与 tree 长尾拉高了混合中位数）
```

说明：batch 5 taps 约 218ms 是手势串行的物理成本；单次 tap 仍约 2–3ms。tree 为空的 3 个包按设计回退坐标点击，未失败。


## 2026-12-18 Badger 网关实测（单 MCP 入口：AAM 手 + Badger 安全工具箱）

Environment:

- MuMuPlayer（`127.0.0.1:16417`，Android 12，1440×2560，2304FPN6DC），a11y helper 已启用。
- 新 `aam-mcp`（本工作树，`--a11y-mode on --badger-mcp <Badger v1.3.8 wrapper> --badger-timeout 180`）。
- Badger v1.3.8 以源码模式（`.venv/bin/python main.py --mcp`）运行；同一套实验结果也和 HTTP 模式（`--http 127.0.0.1:18765`）核对过。
- Client：Python stdio MCP client；每个样本是完整 JSON-RPC `tools/call` 往返。

### 入口与懒启动

| 项 | 结果 |
|---|---:|
| 冷启动 initialize（网关已配置，尚未调 `badger`） | **13–33 ms**（两次实测；无网关基线 10 ms；`badger` 子进程数 0） |
| `tools/list` | **8 个 / 6.8 KB**（基线 7 个 / 5.7 KB；Badger 68 个 / 43 KB） |
| 首次 `badger(action="status")`（懒启动 Badger + 握手 + tools/list） | 478–540 ms |
| 热态 `badger(status)` | 0.8–0.9 ms |
| 首次 `badger(action="call")`（含一次 `select_device` 同步） | 291–333 ms；Badger 子进程数 1 → 结束时 0 |

### 目录与透传开销

| 项 | 结果 |
|---|---:|
| `badger(list)` 默认（50 个工具，隐藏 18 个与 AAM 重复的设备控制工具：ui/app/logcat/adb/emulator/screen） | 2.0–2.9 ms / 17.2 KB |
| `badger(list, group="audit")` | 1.1 ms / 4.5 KB |
| `badger(list, all=true)`（68 个工具） | 1.4 ms / 20.1 KB |
| `badger(help, tool="apk_analyze")` | 0.4 ms，返回完整 input schema |
| 网关透传净开销（`crypto_transform`，n=20，p50） | **+0.2 ms**（两次：0.37–0.42 ms vs 直连 0.19–0.20 ms；0.56 ms vs 0.32 ms） |
| `select_device` 同步次数（多次调用 / serial 不变） | 1 次（缓存） |

### 质量一致性

- `apk_security_audit(apk_path=trinea.apk)`：经网关 26–47 ms，直连 17 ms；两边 `structuredContent` JSON **完全相等**（`gateway_apk_audit.json == direct_apk_audit.json`），summary 为 high 5 / total 5。
- 缺少必填参数（`apk_analyze {}`）：Badger 的 `package 与 apk_path 至少提供一个` 以 `isError` 原样返回。
- `screen_capture` 的 image 内容经网关后是**单层 base64 的合法 PNG**（`\x89PNG` 头，解码后字节数与 `structuredContent.bytes` 一致）。
- 未知工具：网关本地返回 `UNKNOWN_TOOL` 并提示先调 `list`。

### 单入口混合工作流（同一 AAM stdio 会话）

| 步骤 | 工具 | 耗时 |
|---|---|---:|
| 选择设备 | `device select` | 123 ms |
| 启动 Settings | `app launch` | 176 ms |
| 观察页面 | `ui snapshot mode=auto` | 340 ms（63 元素，source=a11y） |
| 5 次点击 | `ui tap` | 3–45 ms（helper；设备状态相关） |
| 回桌面 | `ui key KEYCODE_HOME` | 2.3 ms |
| 设备审计 | `badger call device_security_audit` | 884 ms（serial 已自动同步，ok，2 findings） |
| 安全清单 | `badger call security_checklist` | 3.9 ms（41 项） |
| APK 审计 | `badger call apk_security_audit` | 32 ms |

### HTTP 模式（连接运行中的 Badger GUI MCP）

- `--badger-url http://127.0.0.1:18765/mcp`：`badger status` 6.7–7.7 ms，`list(group=audit)` 4.5 KB，`call system_status` 128–133 ms（serial 同步成功），`call crypto_transform` 1.3–1.5 ms 输出 `hello world!`。
- 注意：`127.0.0.1:8765` 在测试机被其它服务占用，测试改用 18765；文档示例仍用 Badger 默认 8765。

结论：AAM 保持 7 个原生工具与毫秒级热路径；`badger` 网关只在需要时懒启动 Badger，透传开销约 0.2 ms，`apk_security_audit` 的结果与直连逐字节一致（其余工具未逐一做字节级比对；错误/缺参、未知工具、image 内容透传均已验证），因此“速度由 AAM 承担、安全能力由 Badger 补齐、Agent 按需调用”的单入口架构成立。
