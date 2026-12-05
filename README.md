<div align="center">

# Android Agent Fast MCP

**给 Agent 一双快速、稳定、精准的 Android 手。**

![Go](https://img.shields.io/badge/Go-1.24-00ADD8?style=flat-square&logo=go)
![MCP](https://img.shields.io/badge/MCP-stdio-7C3AED?style=flat-square)
![Tools](https://img.shields.io/badge/tools-7-111827?style=flat-square)
![License](https://img.shields.io/badge/license-private-gray?style=flat-square)

</div>

<p align="center">
  <b>中文</b> · <a href="#english">English</a> · <a href="#한국어">한국어</a>
</p>

一个面向 Android 模拟器的轻量 MCP：**7 个工具、纯 ADB 默认、可选无障碍 helper**。它不负责反编译、Frida、抓包；它只负责让 Agent 连得快、看得快、点得准、出错能恢复。

## TL;DR

把 Agent 的大脑接到 Android 模拟器上：

```text
Agent (brain)
   -- MCP / JSON-RPC -->
AAM (hand)
   -- ADB / a11y helper -->
Emulator (AVD / MuMu / LDPlayer)
```

- 7 个工具：`session` / `device` / `emulator` / `app` / `ui` / `screen` / `log`
- 默认纯 ADB；MuMu 没 `uiautomator` 时可显式启用 a11y helper
- 优先 tree + ref；截图只是 fallback / 视觉证据
- 热路径实测：tap **2–5ms**，tree **10–57ms**，batch 5 taps **6ms**

## 为什么做这个

Agent 已经很会思考，但操作 Android 经常卡在“手”上：

- `uiautomator dump` 在 AVD 上约 2 秒，观察一次就打断节奏。
- MuMu / LDPlayer 等第三方模拟器没有 `uiautomator`，很多 MCP 直接失去 UI 树。
- 市面 Android MCP 工具面偏大（mobile-mcp 约 35、Badger 59、iksnerd 81），Agent 选择成本高。
- Appium 稳但重，启动慢，不适合临时快速控制。
- 旧 ref / 旧坐标会静默误点；后台 App 堆积会把模拟器拖死；adb 卡住没有超时和恢复。

Android Agent Fast MCP（AAM）只做一件事：**把 Agent 的意图，用尽可能短的链路落到模拟器上，并把结果快速、结构化地还给 Agent。**

## 核心优势

| 优势 | 实现 / 实测 |
|---|---|
| **工具面极小** | 7 个顶层工具：`session/device/emulator/app/ui/screen/log`，用 action 枚举展开 |
| **点击快** | 纯 ADB `ui.tap` p50 约 **21–38ms**；a11y helper p50 约 **5ms** |
| **观察快** | AVD screenshot 约 **0.3s**；MuMu screenshot 约 **0.66s**；MuMu a11y tree 热态约 **33ms** |
| **MuMu 可用** | 没有 `uiautomator` 也能用：可选 a11y helper 提供 UI 树/手势，失败自动回退截图 |
| **批量执行** | 5 次坐标 tap batch：MuMu p50 **171ms**，AVD p50 **403ms** |
| **陈旧 ref 不静默误点** | generation + dirty + batch mutation tracking + 30s snapshot TTL，旧 ref 返回 `STALE_REF` |
| **稳定兜底** | 每个动作独立超时、设备身份校验、helper 指数退避、多模拟器端口分配、ADB/helper 自动回退 |
| **默认安全** | 仅模拟器、纯 ADB 默认、install 默认关闭、wipe/helper 需显式能力 |
| **不重的边界** | 不把 JADX/Frida/Burp/Ghidra 塞进 MCP；它们作为 sidecar/CLI |

> 竞品数据来自公开文档/源码，尚未完成同一设备同机 benchmark。AAM 的数字是真实 MCP 工具往返实测，不宣称“全面快于竞品”。详见 [BENCHMARK.md](BENCHMARK.md) 与 [COMPARISON.md](COMPARISON.md)。

## 压力测试（2026-12-05）

用当前版本在 MuMu 上完成两轮实战：

### 19 个用户 App 全量操作

打开 → `mode=tree` 识别 → 点击 App 内控件 → 截图 → HOME → `app.stop`；执行 12 次拟人滑动。

| 项 | 结果 |
|---|---:|
| 用户 App | 19 |
| 成功打开 | **19 / 19** |
| 成功点击 App 内控件 | **19 / 19**（其中 17 个用 ref） |
| 拟人滑动 | 12 / 12 |
| 每个 App 后清理 | 已执行 `app.stop` |

[![Stress contact sheet](docs/assets/stress-contact-sheet.jpg)](docs/assets/stress-contact-sheet.jpg)

- [Stress apps GIF](docs/assets/stress-apps.gif)
- [Stress swipes GIF](docs/assets/stress-swipes.gif)

### 1000 次操作压测

| 操作 | n | 成功 | p50 | p95 | p99 | max |
|---|---:|---:|---:|---:|---:|---:|
| tap | 400 | 400 | **2.0ms** | 3.3ms | 13.2ms | 69.2ms |
| tree snapshot | 300 | 300 | **48.3ms** | 52.2ms | 59.1ms | 198.6ms |
| keyevent | 200 | 200 | 25.7ms | 39.4ms | 77.5ms | 602.5ms |
| batch(5 taps) | 100 | 100 | **6.4ms** | 8.4ms | 11.2ms | 13.9ms |

总计 1000 次 MCP 调用 / 1800 个内部动作，**0 失败**。

## 演示

在 MuMu 上，a11y helper 识别到欢迎页按钮，通过 ref tap（约 5ms）完成页面切换：

| 点击前 | 点击后 |
|---|---|
| ![Before](docs/assets/gmail-before.png) | ![After](docs/assets/gmail-after.png) |

完整的系统设置与常用工具 App 操作录像（仅演示 MCP 操作流，不代表对任何第三方服务的偏好）：

![AAM live demo](docs/assets/aam-live.gif)

全第三方 App 逐个打开、点击、HOME、force-stop 的接触表：

[![App contact sheet](docs/assets/app-contact-sheet.jpg)](docs/assets/app-contact-sheet.jpg)

- [Apps GIF](docs/assets/apps.gif)
- [Human-like swipes GIF](docs/assets/swipes.gif)

## 实测数据

环境：AVD `Medium_Phone_API_36.0`（1080×2400，API 36，headless）与 MuMu（1440×2560，Android 12）同时在线；MCP stdio；每次采样是完整 JSON-RPC `tools/call` 往返。

| 操作 | AVD | MuMu |
|---|---:|---:|
| `ui.tap` 坐标点击 p50 | **21ms** | **33ms** |
| `ui.snapshot mode=screenshot` p50 | **288ms** | **659ms** |
| `ui.snapshot mode=tree` p50 | ~2.0s（uiautomator） | ~0.7s（无 uiautomator，截图回退） |
| MuMu + a11y helper `mode=tree` p50 | — | **33ms**（30–81ms） |
| MuMu + a11y helper `ui.tap` p50 | — | **5ms**（3–8ms） |
| 5 次坐标 tap batch p50 | **403ms** | **171ms** |

关键结论：**能走 tree 就优先走 tree**。MuMu 安装可选 helper 后 tree 热路径约 33ms（实测也有 10ms 级），远快于全屏截图（0.3–1s）；AVD 的 `uiautomator` tree 约 2s，这是平台成本。截图只在 tree 不可用、自绘/WebView/游戏内容或需要视觉证据时使用。

## 它是怎么工作的

```mermaid
flowchart LR
    A[Agent / LLM<br/>brain] -->|MCP stdio<br/>JSON-RPC| B[AAM<br/>Go server]
    B -->|pure ADB| C[uiautomator / input<br/>screencap / logcat]
    B -->|loopback socket| D[a11y helper APK<br/>AccessibilityService]
    C --> E[AVD / MuMu / LDPlayer]
    D --> E
    B --> F[Session state<br/>generation / refs / capabilities]
    F --> B
```

后端优先级：

```text
UI 树：  a11y helper  >  uiautomator  >  screenshot
点击：   a11y helper  >  adb input tap
滑动：   a11y helper  >  adb input swipe
输入：   clear=true 走 helper ACTION_SET_TEXT；append 走 ADB
按键/截图：继续 ADB
```

`session.status` 会返回 `ui_backends`、`preferred_backend`、`last_tree_source`、`a11y_connected`、`uiautomator_available`，Agent 能知道当前走哪条路；helper 失败会自动退避并回退。

## 快速开始

### 构建

```bash
go build -o bin/aam-mcp ./cmd/aam-mcp
go build -o bin/aam-helper ./cmd/aam-helper
```

### MCP 客户端配置（JSON）

适用于 Claude Desktop / Cursor / Windsurf / Cline 等标准 `mcpServers` 配置。复制 [mcp-config.example.json](mcp-config.example.json)，把路径换成你的实际路径：

```json
{
  "mcpServers": {
    "android-agent-fast-mcp": {
      "command": "/absolute/path/to/Android-agent-fast-mcp/bin/aam-mcp",
      "args": [
        "--adb",
        "/opt/homebrew/bin/adb",
        "--emulator",
        "/path/to/Android/sdk/emulator/emulator",
        "--a11y-mode",
        "on"
      ],
      "env": {}
    }
  }
}
```

- `--emulator` 只有用 `emulator list/start/stop` 时才需要。
- `--a11y-mode on` 表示优先使用 helper；不想用改成 `off`，或删掉该参数。
- AAM 运行时配置 `~/.aam/config.json` 与 MCP 客户端配置是两份文件。

### Codex 配置（TOML）

```toml
[mcp_servers.android-agent-fast-mcp]
command = "/absolute/path/to/Android-agent-fast-mcp/bin/aam-mcp"
args = ["--adb", "/opt/homebrew/bin/adb", "--emulator", "/path/to/Android/sdk/emulator/emulator"]
```

### 可选 a11y helper（MuMu 等无 uiautomator 环境）

```bash
# JDK 11+；构建一次
JAVA_HOME=/opt/homebrew/opt/openjdk@21 tools/a11y-helper/build.sh

# 交互式安装/启用并记住选择
bin/aam-helper setup

# 查看状态
bin/aam-helper status

# 启动 MCP（读取 ~/.aam/config.json）
bin/aam-mcp
```

模式：

```bash
bin/aam-mcp --a11y-mode ask   # 首次询问；客户端支持 elicitation 时弹表单
bin/aam-mcp --a11y-mode on    # 优先 helper；缺失时自动安装/启用
bin/aam-mcp --a11y-mode off   # 纯 ADB
bin/aam-mcp --a11y-port 27183 # 显式端口，等价于 on
```

helper 是高权限无障碍服务：能读取全屏、注入手势。只在测试模拟器使用；卸载/恢复方法见 [tools/a11y-helper/README.md](tools/a11y-helper/README.md)。

## 稳定性细节

- 动作超时在拿到 session 锁之后才开始计时；排队等待慢截图不会把后续 tap 的预算耗尽。
- 请求取消/超时不会误杀健康的 a11y helper；只有真实的 helper 调用失败才进入退避。
- Unicode 输入在有 helper 时走 `ACTION_SET_TEXT` / append；纯 ADB 模式仍只支持 printable ASCII。
- batch 的 swipe 也走 helper；`generation=0` 在 batch 内表示“用最近一次 snapshot”。
- MuMu 连续拉起大量 App 后请及时 `app.stop`，否则设备侧 `dumpsys` / `uiautomator` 会被系统负载拖到超时。

## 工具面

| 工具 | actions |
|---|---|
| `session` | `status`, `reset` |
| `device` | `list`, `select`, `connect`, `autoconnect`, `disconnect`, `info` |
| `emulator` | `list`, `start`, `stop`, `wait` |
| `app` | `list`, `info`, `install`, `launch`, `stop`, `foreground` |
| `ui` | `snapshot`, `tap`, `type`, `key`, `swipe`, `scroll`, `wait`, `batch` |
| `screen` | `capture` |
| `log` | `tail`, `crash` |

`ui.snapshot` 两种模式：

- `mode=tree`（首选）：元素 ref + generation，适合精确点击；MuMu 上走 helper（热态约 33ms），AVD 上走 uiautomator（约 2s）。
- `mode=screenshot`：PNG + `screen/generation/stale/bytes` 元数据，只在 tree 不可用、自绘/WebView/游戏内容或需要视觉证据时使用。
- `mode=auto`（默认）：能走 tree 就走 tree，不能才走 screenshot。

## 安全边界

- v1 只接受 Android 模拟器；真机 serial 会被拒绝。
- 默认 stdio、无网络监听、单活动设备。
- `app.install` 默认关闭，需 `--allow-install`。
- emulator wipe 需 `--allow-wipe`。
- 输入默认 printable ASCII；helper 的 `clear=true` 可原子替换输入框。
- 不提供通用 `adb shell`；不把 JADX/Frida/抓包塞进 MCP。

## 测试

```bash
go test -count=1 ./...
go test -count=1 -race ./...
go vet ./...
```

当前覆盖率：`aam 24.7% / adb 46.4% / config 64.0% / helper 38.0% / ui 87.8%`。UI 解析和 helper 协议有独立测试；真实 AVD/MuMu 的 start/stop/ref tap/screenshot/batch/全 App 演示都实际跑过。

## 已知限制

- 纯 ADB 的 UI 树受 `uiautomator` 启动 + idle wait 限制，AVD 上约 2 秒；MuMu 上安装可选 helper 后 tree 热路径约 10–50ms。
- MuMu 连续拉起大量 App 且不清理后台时，系统负载会把 `dumpsys` / `uiautomator` 拖到 15s 超时，极端情况下 ADB 端口直接挂死。批量测试请每个 App 后 `app.stop`，或分批执行；遇到挂死可直接重启 MuMu 进程，AAM 会自动识别新的 loopback 端口。
- 部分 Android 13+ AVD 对 sideload 无障碍服务有 restricted settings 限制；此时自动回退 `uiautomator`。
- v1 不接真机；真机需要显式 allowlist/能力开关后再启用。
- 竞品 mobile-mcp / iksnerd / Badger 尚未完成同机同场景 benchmark；当前只宣称自身实测数据，不宣称全面领先。
- `ui.type` 的输入能力分两档：**纯 ADB 模式只支持可打印 ASCII**（`a-z A-Z 0-9` 和常见符号），因为 Android `input text` 本身不支持中文/emoji；**启用 a11y helper 后已支持任意 Unicode**（中文、日文、韩文、emoji 等），走 `ACTION_SET_TEXT` / append。本条只限制纯 ADB 回退模式，不是全局限制。

## 文档

- [DESIGN.md](DESIGN.md)：架构、工具面、状态机、安全边界
- [BENCHMARK.md](BENCHMARK.md)：Phase 1 与 2026-12-04 AVD/MuMu 实测
- [COMPARISON.md](COMPARISON.md)：与 mobile-mcp / iksnerd / Badger 的定位分析
- [tools/a11y-helper/README.md](tools/a11y-helper/README.md)：可选 helper 的安装、启用、卸载与安全说明


---

<a id="english"></a>

## English

**A fast, stable, precise pair of hands for Android agents.**

Android Agent Fast MCP (AAM) is a lightweight MCP server that gives an agent **7 tools** to observe and control Android emulators over ADB. It is not an APK reversing platform: no JADX, Frida, proxy or packet capture in the hot path.

### Why

- `uiautomator dump` takes ~2s on AVD; many agents block on observation.
- MuMu / LDPlayer often lack `uiautomator`, leaving ordinary MCPs without a UI tree.
- Other Android MCPs expose 35–81 tools and increase tool-selection cost.
- Stale refs silently tap old coordinates; adb commands can hang without timeouts.

### Highlights

| Area | Result |
|---|---|
| Tool surface | 7 tools: `session/device/emulator/app/ui/screen/log` |
| Tap | **2–5ms** via helper, ~21–38ms pure ADB |
| Tree | **10–57ms** with helper; AVD uiautomator ~2s |
| Batch | 5 taps in **6ms** (p50) |
| Safety | generation + dirty + TTL, no silent stale-ref taps |
| Fallback | `a11y > uiautomator > screenshot`; offline helper falls back automatically |

### Proof

- 19/19 user apps opened and clicked (17/19 via UI-tree refs), followed by `app.stop`.
- 1000 MCP calls / 1800 internal actions: **0 failures**.
- MuMu crash/restart handled; new loopback port is detected automatically.

### Quick start

```bash
go build -o bin/aam-mcp ./cmd/aam-mcp
go build -o bin/aam-helper ./cmd/aam-helper
bin/aam-helper setup
```

Use `mcp-config.example.json` as the MCP client config. Prefer `ui.snapshot mode=tree`; use screenshot only for Canvas/WebView/game UI or visual evidence.

See [BENCHMARK.md](BENCHMARK.md) and [COMPARISON.md](COMPARISON.md).

---

<a id="한국어"></a>

## 한국어

**Android 에이전트에게 빠르고 안정적인 ‘손’을 제공합니다.**

Android Agent Fast MCP(AAM)은 ADB 기반으로 Android 에뮬레이터를 관찰하고 제어하는 경량 MCP 서버입니다. **7개 도구**만 노출하며, 역공학/Frida/프록시 같은 무거운 기능은 핫패스에 넣지 않습니다.

### 왜 필요한가

- AVD에서 `uiautomator dump`는 약 2초 걸려 에이전트 흐름을 끊습니다.
- MuMu/LDPlayer 같은 에뮬레이터에는 `uiautomator`가 없어 UI 트리를 못 쓰는 경우가 많습니다.
- 기존 Android MCP는 도구가 35~81개로 많아 선택 비용이 큽니다.
- 오래된 ref는 조용히 잘못된 좌표를 누를 수 있고, adb는 타임아웃 없이 멈출 수 있습니다.

### 주요 강점

| 영역 | 결과 |
|---|---|
| 도구 수 | 7개 (`session/device/emulator/app/ui/screen/log`) |
| 탭 | helper 경유 **2~5ms**, 순수 ADB 약 21~38ms |
| 트리 | helper 사용 시 **10~57ms**, AVD uiautomator 약 2초 |
| 배치 | 5회 탭 **6ms** (p50) |
| 안전성 | generation + dirty + TTL로 오래된 ref 거부 |
| 폴백 | `a11y > uiautomator > screenshot` |

### 실측

- 사용자 앱 19개 전부 실행 및 클릭 성공(17개는 UI 트리 ref 사용), 이후 `app.stop`.
- MCP 호출 1000회 / 내부 동작 1800회: **실패 0건**.
- MuMu가 멈춰 재시작해도 새로운 loopback 포트를 자동 인식.

### 시작하기

```bash
go build -o bin/aam-mcp ./cmd/aam-mcp
go build -o bin/aam-helper ./cmd/aam-helper
bin/aam-helper setup
```

MCP 클라이언트 설정은 `mcp-config.example.json`을 참고하세요. 평상시에는 `ui.snapshot mode=tree`를 우선 사용하고, 스크린샷은 Canvas/WebView/게임 화면이나 시각적 증거가 필요할 때만 쓰세요.
