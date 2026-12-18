<div align="center">

# Android Agent Fast MCP

**给 Agent 一双快速、稳定、精准的 Android 手。**

![Go](https://img.shields.io/badge/Go-1.24-00ADD8?style=flat-square&logo=go)
![MCP](https://img.shields.io/badge/MCP-stdio-7C3AED?style=flat-square)
![Tools](https://img.shields.io/badge/tools-7-111827?style=flat-square)
![Release](https://img.shields.io/badge/release-v0.3.0-2EA043?style=flat-square)
![License](https://img.shields.io/badge/license-MIT-2EA043?style=flat-square)
[![CI](https://github.com/0xAmoxicillin/Android-agent-fast-mcp/actions/workflows/ci.yml/badge.svg)](https://github.com/0xAmoxicillin/Android-agent-fast-mcp/actions/workflows/ci.yml)

<p>
  <b>中文</b> · <a href="README.en.md">English</a> · <a href="README.ko.md">한국어</a>
</p>

</div>

AAM 是一个面向 Android 模拟器的轻量 MCP：**7 个工具、默认纯 ADB、可选无障碍 helper**。它自身不做反编译、Frida、抓包；需要安全分析时，可通过可选的 `badger` 网关把 Badger 安全套件（APK/JADX、Frida、抓包、审计报告）按需接入同一个 MCP 入口——**快的手 + 安全工具箱**。

> 当前版本：**v0.3.0** · [Release](https://github.com/0xAmoxicillin/Android-agent-fast-mcp/releases/tag/v0.3.0) · 仅支持模拟器

---

## Demo

真实 MuMu 录屏，不是截图拼动画。流程是逐个 App：**打开 → 操作 → 返回 → `app.stop` 清理 → 下一个 App**。

![AAM live demo](docs/assets/aam-live.gif)

演示顺序：

```text
Settings  打开 → 点击「网络和互联网」→ 返回 → app.stop
Gmail     打开 → 欢迎页 → app.stop
开发助手   打开 → 点击 CPU 信息 → app.stop
```

完整 19 个可启动 App 的回归还包含 12 次拟人滑动；下面是最终接触表（展示 12 个非企业样本）：

[![App contact sheet](docs/assets/stress-contact-sheet.jpg)](docs/assets/stress-contact-sheet.jpg)

---

## 为什么需要它

Agent 已经很会思考，但操作 Android 经常卡在“手”上：

- `uiautomator dump` 在 AVD 上约 2 秒，观察一次就打断节奏。
- MuMu / LDPlayer 等模拟器没有 `uiautomator`，很多 MCP 直接失去 UI 树。
- 工具面太大时，Agent 光选工具就消耗一轮上下文。
- 旧 ref / 旧坐标会静默误点；后台 App 堆积会把模拟器拖死；adb 卡住没有超时和恢复。

**AAM 只做一件事：把 Agent 的意图，用尽可能短的链路落到模拟器上，并把结果快速、结构化地还给 Agent。**

---

## 核心优势

| 能力 | 结果 |
|---|---|
| **工具面小** | 7 个顶层工具：`session` / `device` / `emulator` / `app` / `ui` / `screen` / `log` |
| **安全网关（可选）** | 1 个 `badger` 网关工具按需调用 Badger 68 个安全工具；未配置网关时仍是 7 工具、零依赖，显式传 `--badger-mcp` / `--badger-url`（或 `BADGER_MCP_*` 环境变量）后才是 8 个工具 |
| **点得快** | helper tap p50 **2–3ms**；纯 ADB tap p50 约 21–38ms |
| **看得快** | MuMu + helper tree p50 **50–66ms**；AVD uiautomator 约 2s |
| **MuMu 可用** | 没有 `uiautomator` 也能拿 UI 树；helper 失败自动回退截图 |
| **不乱点** | generation + dirty + TTL + batch mutation tracking；旧 ref 返回 `STALE_REF` |
| **能恢复** | 动作超时、设备身份校验、helper 退避、动态端口、多客户端、ADB 回退 |
| **边界清晰** | JADX / Frida / 抓包不塞进 MCP；它们作为 sidecar / CLI |

> 截图是 fallback 或视觉证据，不是默认观察路径。能走 tree 就优先走 tree。

---

## 性能

环境：MuMuPlayer，Android 12，1440×2560；完整 MCP `tools/call` 往返。

| 操作 | 结果 |
|---|---:|
| 单次 tap | **2–3ms**（helper） |
| tree snapshot | **50–66ms** |
| 5 taps batch | **约 218ms**（手势串行） |
| 5 swipes batch | 约 1.6s（等待手势完成） |
| MuMu screenshot | 约 1–4s（helper 黑帧回退 ADB） |

<details>
<summary>同机竞品实测（2026-12-05）</summary>

| 操作 | AAM | adb-mcp | mobile-mcp |
|---|---:|---:|---:|
| 冷启动 initialize | **39ms** | 41ms | 2436ms |
| tree p50 | **52.5ms** | 失败（MuMu 无 uiautomator） | 174.8ms |
| tap p50 | **2.3ms** | 31.1ms | 25.6ms |
| screenshot p50 | 1–4s | 1198ms | **170ms** |
| batch 5 taps p50 | 218ms | 152ms | **130ms** |
| swipe 300ms p50 | **307ms** | 350ms | 1038ms |

AAM 在 tree / tap 上领先；batch 因为手势串行慢于 mobile-mcp；MuMu 截图因为 helper 黑帧回退 ADB，约 1–4s。完整方法与环境见 [BENCHMARK.md](BENCHMARK.md)。

</details>

---

## 怎么工作

```mermaid
flowchart LR
    A[Agent / LLM<br/>brain] -->|MCP stdio| B[AAM<br/>Go server]
    B -->|pure ADB| C[uiautomator / input<br/>screencap / logcat]
    B -->|loopback socket| D[a11y helper APK<br/>AccessibilityService]
    C --> E[AVD / MuMu / LDPlayer]
    D --> E
    B --> F[Session state<br/>generation / refs / capabilities]
    F --> B
    B -->|optional badger gateway| G[Badger MCP<br/>APK · Frida · proxy · audit]
```

后端优先级：

```text
UI 树：  a11y helper  >  uiautomator  >  screenshot
点击：   a11y helper  >  adb input tap
滑动：   a11y helper  >  adb input swipe
输入：   helper ACTION_SET_TEXT（Unicode / clear）；纯 ADB 支持 printable ASCII
按键：   back/home/recents 优先 helper，其余 ADB
```

`session.status` 会返回 `ui_backends`、`preferred_backend`、`last_tree_source`、`a11y_connected`、`a11y_host_port`，Agent 能知道当前走哪条路。

---

## 快速开始

### 一键安装（npm / npx）

npm 包内置 macOS / Linux / Windows 二进制，不在运行时下载：

```bash
# 直接启动 MCP（stdio）
npx -y android-agent-fast-mcp@0.3.0 --a11y-mode on

# 安装/启用可选 helper
npx -y android-agent-fast-mcp@0.3.0 helper setup
```

> npm 包已发布到 npm registry，可通过 `npx` 直接使用。源码安装方式见下方。

MCP 客户端配置：

```json
{
  "mcpServers": {
    "android-agent-fast-mcp": {
      "command": "npx",
      "args": ["-y", "android-agent-fast-mcp@0.3.0", "--a11y-mode", "on"]
    }
  }
}
```

启用可选 Badger 安全网关（仍然是单个 MCP 入口；工具数 7 → 8）：

```json
{
  "mcpServers": {
    "android-agent-fast-mcp": {
      "command": "npx",
      "args": [
        "-y", "android-agent-fast-mcp@0.3.0",
        "--a11y-mode", "on",
        "--badger-mcp", "/Applications/Badger.app/Contents/MacOS/Badger"
      ]
    }
  }
}
```

> `badger` 网关参数自 0.3.0 起提供；完整配置见 [mcp-config.badger.example.json](mcp-config.badger.example.json)。

- 网关默认关闭，必须显式配置（`--badger-mcp` / `--badger-url` 或 `BADGER_MCP_BIN` / `BADGER_MCP_URL`）；`--no-badger` 可忽略这些配置强制关闭。
- `--badger-url http://127.0.0.1:8765/mcp` 可连接正在运行的 Badger GUI 的 MCP HTTP 服务，共享 GUI 会话里的设备/代理/Frida/流量状态。
- `--badger-timeout`（默认 300s）；环境变量 `BADGER_MCP_BIN` / `BADGER_MCP_URL` 等价。
- 网关懒启动：未调用 `badger` 工具时不会启动 Badger 子进程，AAM 的启动与 7 个原生工具保持毫秒级。

### 源码安装

```bash
go build -o bin/aam-mcp ./cmd/aam-mcp
go build -o bin/aam-helper ./cmd/aam-helper
```

复制 [mcp-config.example.json](mcp-config.example.json)，把路径换成你的实际路径：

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
      ]
    }
  }
}
```

- `--emulator` 只有用 `emulator list/start/stop` 时才需要。
- `--a11y-mode on` 优先 helper；`off` 纯 ADB；`ask` 首次询问。
- AAM 运行时配置 `~/.aam/config.json` 与 MCP 客户端配置是两份文件。

<details>
<summary>可选 helper（MuMu 等没有 uiautomator 的环境）</summary>

```bash
# JDK 11+；构建一次
JAVA_HOME=/opt/homebrew/opt/openjdk@21 tools/a11y-helper/build.sh

# 交互式安装/启用并记住选择
bin/aam-helper setup

# 查看状态
bin/aam-helper status
```

helper 是高权限无障碍服务：能读取全屏、注入手势。只在测试模拟器使用；安装、启用、卸载和安全说明见 [tools/a11y-helper/README.md](tools/a11y-helper/README.md)。

</details>

---

## 工具面

| 工具 | actions |
|---|---|
| `session` | `status`, `reset` |
| `device` | `list`, `select`, `connect`, `autoconnect`, `disconnect`, `info` |
| `emulator` | `list`, `start`, `stop`, `wait` |
| `app` | `list`, `info`, `install`, `launch`（可选 `activity`）, `stop`, `foreground` |
| `ui` | `snapshot`, `tap`, `type`（支持 `ref`）, `key`, `swipe`, `scroll`, `wait`, `batch` |
| `screen` | `capture` |
| `log` | `tail`, `crash` |
| `badger`（可选） | `status`, `list`, `help`, `call` — 安全网关：APK/JADX 分析、源码/设备/流量审计、Frida Hook、MITM 代理、API 探测、报告 |

`ui.snapshot`：

- `mode=tree`（首选）：元素 ref + generation；MuMu 走 helper，AVD 走 uiautomator。
- `mode=screenshot`：PNG + `screen/generation/stale/bytes/source`；`max_width` 可下采样。
- `mode=auto`：能走 tree 就走 tree，不能才截图。
- 默认过滤 `com.android.systemui` 噪声；需要时传 `include_system_ui=true`。

`ui.wait` 支持 `text`、`resource_id`、`gone_text`，helper 可用时约 120ms 轮询 UI，超时返回 `TIMEOUT`。`ui.type` 可传 `ref` + `generation` 先聚焦目标元素再输入。

### 可选：`badger` 安全网关（单 MCP 入口）

不把 Badger 的 68 个工具平铺进 `tools/list`，而是增加 1 个 action 式 `badger` 网关工具：

| action | 说明 |
|---|---|
| `status` | 网关状态、Badger 版本、工具数、serial 同步状态 |
| `list` | 精简目录（按 `apk` / `source` / `audit` / `frida` / `traffic` / `automation` / `device` / `other` 分组；默认隐藏 18 个与 AAM 重复的设备控制工具：`ui_*`、`app_list/app_launch/app_stop`、`logcat_*`、`adb_devices/adb_connect/select_device`、`emulator_*`、`screen_capture`；`all=true` 或 `group="overlap"` 可列出） |
| `help` | 某个 Badger 工具的完整 JSON schema |
| `call` | 透传调用 Badger 工具，原样返回 `structuredContent` / `isError` |

工作方式：

- Agent 用 AAM 的 `session/device/emulator/app/ui/screen/log` 做快速观察与操作；遇到 APK、源码审计、Frida、抓包、API 探测、报告等需求时自己调 `badger`（典型顺序：`badger(action="list")` → `badger(action="help", tool=...)` → `badger(action="call", tool=..., args={...})`）。
- **设备自动同步**：AAM 的 serial 变化时，网关在后续任意 `badger(action="call")` 前自动执行一次 Badger `select_device`（成功同步后缓存；同步失败不阻塞主调用，会记录 `serial_sync_error` 并在下次调用重试）。
- **懒启动 + 自动恢复**：第一次调用 `badger` 才启动 Badger 子进程；子进程退出后，下一次 `badger` 调用会先检测到进程已退出并透明重连再发送请求（若子进程在调用过程中退出，该次返回 `BADGER_ERROR`，再下一次自动恢复）；超时杀掉子进程并由 `--badger-timeout` 控制。
- **质量不变**：经网关调 `apk_security_audit` 与直连 Badger 的结果逐字节一致。

实测（MuMu Android 12，1440×2560，Badger v1.3.8，完整 MCP `tools/call` 往返）：

| 指标 | AAM（启用网关） | 直连 Badger |
|---|---:|---:|
| initialize（懒启动，未调 `badger` 时 Badger 子进程数 0） | 13–33 ms（无网关基线 10 ms） | 727 ms |
| `tools/list` | **8 个 / 6.8 KB** | 68 个 / 43 KB |
| `badger(list)` 热态 | 1–3 ms（默认 50 工具 17 KB；`group="audit"` 4.5 KB；`all=true` 68 工具 20 KB） | — |
| `badger(status)` 首次（含启动 Badger）/ 热态 | 478–540 ms / 0.8–0.9 ms | — |
| 网关透传净开销（`crypto_transform` p50） | **+0.2 ms** | — |
| `badger call apk_security_audit` | 26–47 ms，结果与直连同字节 | 17 ms（同机单次） |
| 混合工作流（同一入口） | `app.launch` 176 ms → `ui.snapshot` 63 元素 → `device_security_audit` 884 ms → `apk_security_audit` 32 ms 全部成功 | — |

AAM 的 7 个原生工具不经过网关，没有额外一跳；开启网关后 `initialize` 仍然不启动 Badger 子进程，AAM 退出时自动回收。完整数据见 [BENCHMARK.md](BENCHMARK.md)。

---

## 可靠性

- 动作超时在拿到 session 锁之后才开始计时。
- 取消/超时不会误杀健康的 helper；只有真实 helper 失败才退避。
- helper 并发连接、手势串行、掉线重绑、动态 host 端口。
- `--a11y-port` 冲突时自动分配私有 loopback 端口，`Close()` 只移除自己的映射。
- `adb host:track-devices` 长连接；失败自动回退 `adb devices -l`。
- `AccessibilityNodeInfo` recycle + 深度限制；空树和坏 XML 不会提交 snapshot。
- 旧版 helper 不支持新动作时返回 `unknown action`，AAM 平滑回退 ADB。
- MuMu 截图黑帧自动检测并回退 `screencap -p`。

## 安全边界

- v1 只接受 Android 模拟器；真机 serial 会被拒绝。
- 默认 stdio、无网络监听、单活动设备。
- `app.install` 默认关闭，需 `--allow-install`。
- emulator wipe 需 `--allow-wipe`。
- 不提供通用 `adb shell`；不把 JADX / Frida / 抓包塞进 MCP。
- `badger` 网关是显式 opt-in：启用后会把 Badger 的全套能力（包括 `adb_shell`、本地 APK 文件读取、`app_install`、Frida/代理等）委托给 MCP 客户端，只在授权的测试模拟器/设备上启用；未配置时不注册该工具。

---

## 验证

| 项目 | 结果 |
|---|---:|
| 19 个可启动 App | **19/19 打开、点击、`app.stop`** |
| 1000 次混合操作 | **1000/1000 成功，0 失败** |
| 12 次拟人滑动 | 12/12 |
| CI | `go vet` / `go test -race` / `go build` |

```bash
go test -count=1 ./...
go test -count=1 -race ./...
go vet ./...
```

覆盖率：`aam 35.2% / adb 63.8% / config 64.0% / helper 48.5% / ui 83.1%`。

详细数据：[BENCHMARK.md](BENCHMARK.md) · 竞品定位：[COMPARISON.md](COMPARISON.md) · 架构与状态机：[DESIGN.md](DESIGN.md)

---

## 已知限制

- 纯 ADB 的 UI 树受 `uiautomator` 启动 + idle wait 限制，AVD 上约 2 秒；MuMu 安装 helper 后 tree 热路径约 50ms。
- MuMu 连续拉起大量 App 且不清理后台时，系统负载会拖慢 `dumpsys` / `uiautomator`，极端情况下 ADB 端口或 helper 进程会挂死；批量测试请每个 App 后 `app.stop`。
- helper 掉线先 `aam-helper enable`；锁屏时无障碍服务不会绑定，需先解锁。
- MuMu 的 `AccessibilityService` 截图可能返回黑帧；AAM 已自动回退 `screencap`。
- 部分 Android 13+ AVD 对 sideload 无障碍服务有 restricted settings 限制，此时回退 `uiautomator`。
- v1 不接真机。
- `ui.type` 纯 ADB 模式只支持 printable ASCII；helper 模式支持 Unicode。

---

## 文档

- [DESIGN.md](DESIGN.md)：架构、工具面、状态机、安全边界
- [BENCHMARK.md](BENCHMARK.md)：实测环境、竞品对比、压力测试
- [COMPARISON.md](COMPARISON.md)：与 mobile-mcp / adb-mcp / Badger 的定位
- [tools/a11y-helper/README.md](tools/a11y-helper/README.md)：helper 安装、启用、卸载

## Contributors

- [0xAmoxicillin](https://github.com/0xAmoxicillin)

## License

MIT © 2026 0xAmoxicillin

## Star History

[![Star History Chart](https://api.star-history.com/svg?repos=0xAmoxicillin/Android-agent-fast-mcp&type=Date)](https://star-history.com/#0xAmoxicillin/Android-agent-fast-mcp&Date)

> Star History 由 star-history.com 提供；仓库已公开，获得 star 后图表会自动更新。
