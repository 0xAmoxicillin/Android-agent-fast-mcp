<div align="center">

# Android Agent Fast MCP

**给 Agent 一双快速、稳定、精准的 Android 手。**

![Go](https://img.shields.io/badge/Go-1.24-00ADD8?style=flat-square&logo=go)
![MCP](https://img.shields.io/badge/MCP-stdio-7C3AED?style=flat-square)
![Tools](https://img.shields.io/badge/tools-7-111827?style=flat-square)
![License](https://img.shields.io/badge/license-private-gray?style=flat-square)

</div>

<p align="center">
  <b>中文</b> · <a href="README.en.md">English</a> · <a href="README.ko.md">한국어</a>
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
- 热路径实测：tap **2–3ms**，tree **50–66ms**，5 taps batch **~218ms** (serialized gestures)，MuMu screenshot **1–4s** (helper black-frame fallback to ADB)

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
| **观察快** | AAM tree 热态 p50 **50ms**；MuMu screenshot **1–4s**（黑帧回退 ADB）；AVD uiautomator 约 **2s** |
| **MuMu 可用** | 没有 `uiautomator` 也能用：可选 a11y helper 提供 UI 树/手势/截图，失败自动回退纯 ADB |
| **批量执行** | 5 次坐标 tap batch p50 **~218ms**（一次 MCP 往返；手势串行，单次 tap 仍 2–3ms） |
| **陈旧 ref 不静默误点** | generation + dirty + batch mutation tracking + 30s snapshot TTL，旧 ref 返回 `STALE_REF` |
| **稳定兜底** | 每个动作独立超时、设备身份校验、helper 指数退避、多模拟器端口分配、ADB/helper 自动回退 |
| **默认安全** | 仅模拟器、纯 ADB 默认、install 默认关闭、wipe/helper 需显式能力 |
| **不重的边界** | 不把 JADX/Frida/Burp/Ghidra 塞进 MCP；它们作为 sidecar/CLI |

> 2026-12-05 已完成同一台 MuMu 上的三方同机实测（AAM / mobile-mcp / adb-mcp）；AAM 在 tree、tap 上领先；batch 因串行手势约 218ms，慢于 mobile-mcp 的 130ms；MuMu 截图因 helper 黑帧回退约 1–4s，mobile-mcp 更快。详细数据见 [BENCHMARK.md](BENCHMARK.md) 与 [COMPARISON.md](COMPARISON.md)。

## 压力测试（2026-12-05）

用当前版本在 MuMu 上完成两轮实战：

### 19 个用户 App 全量操作

打开 → `mode=tree` 识别 → 点击 App 内控件 → 截图 → HOME → `app.stop`；执行 12 次拟人滑动。

| 项 | 结果 |
|---|---:|
| 可启动用户 App | 19（列表中另有 1 个无 launcher Activity） |
| 成功打开 | **19 / 19** |
| 成功点击 App 内控件 | **19 / 19**（部分通过 UI 树 ref） |
| 拟人滑动 | 12 / 12 |
| 每个 App 后清理 | 已执行 `app.stop` |

[![Stress contact sheet](docs/assets/stress-contact-sheet.jpg)](docs/assets/stress-contact-sheet.jpg)

> 接触表和 GIF 展示 12 个非企业示例 App；完整回归仍覆盖 19 个可启动 App，并排除不适合公开的企业样本。

- [Stress apps GIF](docs/assets/stress-apps.gif)
- [Stress swipes GIF](docs/assets/stress-swipes.gif)

### 1000 次操作压测

| 操作 | n | 成功 | p50 | p95 | p99 | max |
|---|---:|---:|---:|---:|---:|---:|
| tap | 400 | 400 | **2.2ms** | 3.7ms | 8.9ms | 66.2ms |
| tree snapshot | 300 | 300 | **50.4ms** | 58.4ms | 94.9ms | 276.2ms |
| keyevent | 200 | 200 | 24.5ms | 41.8ms | 49.2ms | 332.2ms |
| batch(5 taps) | 100 | 100 | **218ms** | 225ms | 382ms | 382ms |

总计 1000 次 MCP 调用 / 1800 个内部动作，**0 失败**（2026-12-05 最终构建复跑）。

## 演示

在 MuMu 上，a11y helper 从 UI 树中找到“网络和互联网”元素，用 ref tap 完成页面跳转（tap 约 5ms）：

| 点击前：系统设置首页 | 点击后：网络和互联网页面 |
|---|---|
| ![Settings before](docs/assets/nav-settings-before.png) | ![Settings after](docs/assets/nav-settings-after.png) |

上面两张截图来自同一次 MCP 调用链：`app.launch` → `ui.snapshot mode=tree` → `ui.tap ref=e12` → `ui.snapshot mode=screenshot`。页面确实发生了跳转，不是停留在原界面。

完整的系统设置与常用工具 App 操作录像（仅演示 MCP 操作流，不代表对任何第三方服务的偏好）：

![AAM live demo](docs/assets/aam-live.gif)

全第三方 App 逐个打开、点击、HOME、force-stop 的接触表：

[![App contact sheet](docs/assets/app-contact-sheet.jpg)](docs/assets/app-contact-sheet.jpg)

> 示例接触表使用非企业 App 样本；完整测试结果见上方 19-App 回归。

- [Apps GIF](docs/assets/apps.gif)
- [Human-like swipes GIF](docs/assets/swipes.gif)

## 实测数据

环境：AVD `Medium_Phone_API_36.0`（1080×2400，API 36，headless）与 MuMu（1440×2560，Android 12）同时在线；MCP stdio；每次采样是完整 JSON-RPC `tools/call` 往返。

| 操作 | AVD | MuMu |
|---|---:|---:|
| `ui.tap` 坐标点击 p50 | **21ms** | **33ms**（纯 ADB）/ **2.3ms**（helper） |
| `ui.snapshot mode=screenshot` p50 | **288ms** | **1–4s**（helper 黑帧时回退 ADB） |
| `ui.snapshot mode=tree` p50 | ~2.0s（uiautomator） | **50ms**（helper） |
| `ui.swipe` 300ms | — | **307ms**（等待手势完成） |
| 5 次坐标 tap batch p50 | **403ms（历史 AVD）** | **~218ms**（helper） |

同机竞品（同一台 MuMu、同一页面、完整 MCP 往返；2026-12-05）：

| 操作 | AAM | adb-mcp | mobile-mcp |
|---|---:|---:|---:|
| 冷启动 initialize | **39ms** | 41ms | 2436ms |
| tree p50 | **52.5ms** | 失败（MuMu 无 `uiautomator`） | 174.8ms |
| tap p50 | **2.3ms** | 31.1ms | 25.6ms |
| screenshot p50 | 1–4s | 1198ms | **170ms** |
| batch 5 taps p50 | 218ms | 152ms | **130ms** |
| swipe 300ms p50 | **307ms** | 350ms | 1038ms |

结论：**AAM 在 tree、tap 上明显领先；batch 因串行手势约 218ms，慢于 mobile-mcp 的 130ms；截图因 helper 黑帧回退 ADB，约 1–4s；mobile-mcp 有设备端 mobilecli，约 170ms；adb-mcp 在 MuMu 上拿不到 UI 树。** 详细方法与环境见 [BENCHMARK.md](BENCHMARK.md)。

关键结论：**能走 tree 就优先走 tree**。MuMu 安装可选 helper 后 tree 热路径约 50ms，screenshot 在 helper 黑帧时回退 ADB，约 1–4s；AVD 的 `uiautomator` tree 约 2s，这是平台成本。截图只在 tree 不可用、自绘/WebView/游戏内容或需要视觉证据时使用。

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
- batch 的 swipe 也走 helper，且 helper 会等待手势完成；`generation=0` 在 batch 内表示“用最近一次 snapshot”。
- helper 接管 `foreground` 和 `back/home/recents` 全局动作；旧版 helper 返回 unknown action 时会平滑回退 ADB。
- `snapshot` 默认过滤 `com.android.systemui` 噪声；需要时传 `include_system_ui=true`。
- 截图优先尝试 helper 的 `takeScreenshot`，可用 `max_width` 下采样；MuMu 的 helper 黑帧会被检测并回退 `screencap -p`。
- 本机 `--a11y-port` 被占用时会自动分配私有 loopback 端口，`session.status` 返回实际 `a11y_host_port`。
- MCP 启动时可选启用 `adb host:track-devices` 长连接，常规设备列表和 serial 复核不再每 5 秒 fork `adb devices -l`。
- 连续大量 App 后如果 Android 杀掉 helper 进程，`aam-helper enable` 会先启动 launcher 清除 stopped 状态再重新绑定；锁屏状态下需先解锁。
- MuMu 连续拉起大量 App 后请及时 `app.stop`，否则设备侧 `dumpsys` / `uiautomator` 会被系统负载拖到超时。

## 工具面

| 工具 | actions |
|---|---|
| `session` | `status`, `reset` |
| `device` | `list`, `select`, `connect`, `autoconnect`, `disconnect`, `info` |
| `emulator` | `list`, `start`, `stop`, `wait` |
| `app` | `list`, `info`, `install`, `launch`（可选 `activity`）, `stop`, `foreground` |
| `ui` | `snapshot`, `tap`, `type`（支持 `ref`）, `key`, `swipe`, `scroll`, `wait`（`text`/`resource_id`/`gone_text`）, `batch` |
| `screen` | `capture` |
| `log` | `tail`, `crash` |

`ui.snapshot` 两种模式：

- `mode=tree`（首选）：元素 ref + generation，适合精确点击；MuMu 上走 helper（热态约 50ms），AVD 上走 uiautomator（约 2s）。
- `mode=screenshot`：PNG + `screen/generation/stale/bytes/image_width/image_height/source` 元数据；`max_width` 可下采样，只在 tree 不可用、自绘/WebView/游戏内容或需要视觉证据时使用。
- `include_system_ui=true` 会保留状态栏/时钟/通知等 `com.android.systemui` 节点；默认过滤。
- `ui.type` 可传 `ref` + `generation` 先聚焦目标元素再输入，降低多栏表单串框风险。
- `ui.wait` 可用 `text`、`resource_id`、`gone_text` 轮询 UI，超时返回 `TIMEOUT`。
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

当前覆盖率：`aam 35.2% / adb 63.8% / config 64.0% / helper 48.5% / ui 83.1%`。新增了 helper 业务错误保活、并发连接、空树回退、checked/selected、优先级裁剪、IPv6 loopback、ADB cancel、截图缩放等回归测试；真实 AVD/MuMu 的 start/stop/ref tap/screenshot/batch/全 App 演示都实际跑过。

## 已知限制

- 纯 ADB 的 UI 树受 `uiautomator` 启动 + idle wait 限制，AVD 上约 2 秒；MuMu 上安装可选 helper 后 tree 热路径约 10–50ms。
- MuMu 连续拉起大量 App 且不清理后台时，系统负载会把 `dumpsys` / `uiautomator` 拖到 15s 超时，极端情况下 ADB 端口或 helper 进程会挂死。批量测试请每个 App 后 `app.stop`；helper 掉线先 `aam-helper enable`，仍不行再重启 MuMu（AAM 会自动识别新的 loopback 端口）。锁屏时无障碍服务不会绑定，需先解锁。
- 部分 Android 13+ AVD 对 sideload 无障碍服务有 restricted settings 限制；此时自动回退 `uiautomator`。
- v1 不接真机；真机需要显式 allowlist/能力开关后再启用。
- 竞品同机 benchmark 已完成 AAM / mobile-mcp / adb-mcp；Badger 仍未完成同机测试。AAM 在 tree/tap 领先，batch 因串行手势慢于 mobile-mcp，截图略慢于 mobile-mcp，不宣称所有维度全面领先。
- `ui.type` 的输入能力分两档：**纯 ADB 模式只支持可打印 ASCII**（`a-z A-Z 0-9` 和常见符号），因为 Android `input text` 本身不支持中文/emoji；**启用 a11y helper 后已支持任意 Unicode**（中文、日文、韩文、emoji 等），走 `ACTION_SET_TEXT` / append。本条只限制纯 ADB 回退模式，不是全局限制。

## 文档

- [DESIGN.md](DESIGN.md)：架构、工具面、状态机、安全边界
- [BENCHMARK.md](BENCHMARK.md)：Phase 1 与 2026-12-04 AVD/MuMu 实测
- [COMPARISON.md](COMPARISON.md)：与 mobile-mcp / iksnerd / Badger 的定位分析
- [tools/a11y-helper/README.md](tools/a11y-helper/README.md)：可选 helper 的安装、启用、卸载与安全说明

## Contributors

- [0xAmoxicillin](https://github.com/0xAmoxicillin)

## Star History

[![Star History Chart](https://api.star-history.com/svg?repos=0xAmoxicillin/Android-agent-fast-mcp&type=Date)](https://star-history.com/#0xAmoxicillin/Android-agent-fast-mcp&Date)

> Star History 由 star-history.com 提供；当前仓库是 private，图表服务无法读取，公开后会自动显示曲线。
