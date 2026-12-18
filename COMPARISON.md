# Android Control MCP 市场调研与 AAM 实测

日期：2026-12-04
目标：通过 MCP 对 Android 模拟器/真机进行顺滑的观察、点击、滑动和流程控制。

## 0. 证据等级（先看这里）

本文现在包含 2026-12-05 的**同机竞品实测**，不再是只读 README 的估算。

- **AAM / adb-mcp / mobile-mcp 数据是真实同机实测**：同一台 MuMu（127.0.0.1:16417，Android 12，1440x2560），同一页面，完整 MCP `tools/call` 往返。
- 竞品版本：adb-mcp v0.25.0、mobile-mcp v1.0.21；AAM 当前工作树。
- `mikechambers/adb-mcp` 是 Adobe 工具 MCP，不是 Android MCP，已排除。

## 1. 结论先行

如果目标是“让 Agent 快速、稳定、低延迟地控制 Android 模拟器”，当前市场可以分成四类：

1. **通用移动控制**：`mobile-next/mobile-mcp`
2. **Android 专用控制**：`iksnerd/adb-mcp`、`minhalvp/android-pilot`
3. **测试自动化**：`appium/appium-mcp`
4. **安全实验台**：Badger

`mikechambers/adb-mcp` 不属于上述任何一类。它的 README 和仓库结构明确表明它控制 Adobe Photoshop、Premiere、InDesign、AfterEffects、Illustrator，没有 Android/ADB 设备控制能力，不能作为 Android 控制 MCP 的竞品。

## 2. 市场方案

| 方案 | 平台 | 工具面 | 主要优势 | 主要短板 |
|---|---|---:|---|---|
| **AAM（我们）** | Android 模拟器 | 7 | 纯 ADB + 可选 a11y helper、点击/树/批量快、超时、截图降级 | 真机暂未接入；helper 需要显式安装 |
| `mobile-next/mobile-mcp` | Android + iOS，真机 + 模拟器 | 36 | 成熟、跨平台、Accessibility ref、批量命令、设备端 mobilecli | 工具面更大；冷启动约 2.4s |
| `iksnerd/adb-mcp` | Android | 81 | Android 工具非常全，AVD/日志/Gradle/生物识别等 | 工具多，Agent 选择成本高；MuMu 上拿不到 tree |
| `minhalvp/android-pilot` | Android | 7 | 轻、元素 ref、工具面小 | alpha；功能面窄 |
| `appium/appium-mcp` | Android + iOS | 约 31 | 标准 WebDriver/Appium 自动化，稳定测试体系 | 依赖重、启动慢，不适合临时快速控制 |
| **Badger**（可经 AAM `badger` 网关按需接入） | Android | 68 | JADX、Frida、抓包、APK 分析、报告、自动化工作流 | 不是轻量点击层；架构更重、启动慢（~0.7s）；通过 AAM 网关后仍是 8 工具单入口 |

竞品的“工具面”和“优势”来自仓库文档/源码，不代表已经完成同一设备上的延迟实测。

## 3. 我们的实测结果

环境：MuMuPlayer，Android 12，ADB 本地模拟器端口
工具：`aam-bench`，20 次采样

| 操作 | p50 | p95 | p99 |
|---|---:|---:|---:|
| `ui.tap` 坐标点击 | 18ms | 22ms | 22ms |
| `ui.snapshot` 截图降级 | 229ms | 234ms | 234ms |

说明：

- 点击已经进入低毫秒级，适合高频操作。
- 截图降级明显慢于 UI 树，但保证 MuMu 这类缺少 `uiautomator` 的模拟器仍可工作。
- 冷启动首张截图约 840ms，热态后明显下降到约 230ms。
- 标准 AVD 有 `uiautomator` 时走 UI 树 + ref，不依赖截图。

**2026-12-05 同机实测**：

| 操作 | AAM | adb-mcp | mobile-mcp |
|---|---:|---:|---:|
| 冷启动 initialize | **39ms** | 41ms | 2436ms |
| tree p50 | **52.5ms** | 失败 | 174.8ms |
| tap p50 | **2.3ms** | 31.1ms | 25.6ms |
| screenshot p50 | 1–4s | 1198ms | **170ms** |
| batch 5 taps p50 | 218ms | 152ms | **130ms** |
| swipe 300ms p50 | **307ms** | 350ms | 1038ms |

AAM 的 tree/tap/batch 走 a11y helper；截图会尝试 helper，但 MuMu 黑帧时回退 ADB，约 1–4s。mobile-mcp 截图更快是因为设备端 `mobilecli`；AAM 不引入额外常驻进程。详见 `BENCHMARK.md`。

**可选 a11y helper（2026-12-04 原型）**：对没有 `uiautomator` 的 MuMu，可以显式安装 `tools/a11y-helper` 的无障碍 helper APK，并通过 `--a11y-port 27183` 启用。实测 MuMu 上 `ui.snapshot mode=tree` 热态 10–62ms（p50 约 26–53ms），ref tap 约 7ms；首次调用含 adb forward/连接约 270ms。该能力默认关闭，未安装/失败时自动回退纯 ADB；它不是 v1 的必需依赖。

## 4. 我们真正的优势

不是“功能最多”，而是：

1. **点击链路短**：MCP -> ADB -> `input tap`，没有 GUI 中间层。
2. **工具面小**：7 个工具，降低 Agent 选择成本。
3. **批量执行**：`ui.batch` 减少模型往返。
4. **异常可控**：ADB 命令有独立超时，不会无限挂住。
5. **兼容降级**：UI 树不可用时返回截图，不让 Agent 直接失去观察能力。
6. **不依赖 Frida/JADX/Burp**：设备控制层保持轻量。

## 5. 当前不能吹的地方

- MuMu 同时缺少 `uiautomator` 和 `monkey`，UI 树只能靠截图降级。
- 连续启动多个 App 后，MuMu 自身可能冻结；这不是 MCP 单方面的延迟问题，但需要 watchdog/重启策略。
- 真机暂未接入，当前只验证模拟器。

## 6. 最终产品定位

**AAM 不应该做成另一个 Badger，也不应该一开始追求 80 个工具。**

它应该成为：

> Agent 的 Android 快速控制层：连接、观察、点击、滑动、批量操作、异常恢复。

分工建议：

- **AAM**：Android 模拟器快速控制
- **mobile-mcp**：跨平台/真机扩展参考
- **iksnerd/adb-mcp**：Android 专用能力库参考
- **Badger**：逆向、Frida、抓包、APK 分析 sidecar；已被 AAM 的 `badger` 网关按需接入为“安全工具箱”（单 MCP 入口，默认隐藏与 AAM 重复的 18 个设备控制工具（ui/app/logcat/adb/emulator/screen））
- **Appium**：稳定回归测试

## 7. 下一步验收

同一台 MuMu 和同一个 AVD 上，对比：

- 冷启动和热连接
- `ui.snapshot` p50/p95
- `ui.tap` p50/p95
- 5 步 batch 总耗时
- 连续 1000 次操作成功率
- 断开后自动恢复
- 连续启动全部三方 App 的稳定性

只有完成这组同机对比，才能把“更优秀”从工程判断升级为可复现的市场结论。当前状态应表述为：

> AAM 在同一台 MuMu 上 tree/tap 领先 mobile-mcp 与 adb-mcp；batch 因串行手势慢于 mobile-mcp；截图因 helper 黑帧回退 ADB，约 1–4s；工具面最小。
