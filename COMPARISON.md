# Android Control MCP 市场调研与 AAM 实测

日期：2026-12-04
目标：通过 MCP 对 Android 模拟器/真机进行顺滑的观察、点击、滑动和流程控制。

## 0. 证据等级（先看这里）

本文不是完整的同机横向 benchmark。

- **AAM 数据是真实实测**：MuMuPlayer 上启动、截图、点击、批量、滑动和 `aam-bench` 采样都实际执行过。
- **竞品数据目前来自 GitHub README、源码和发布信息**：`mobile-mcp`、`iksnerd/adb-mcp`、`android-pilot`、`appium-mcp`、Badger 没有在同一台 MuMu/AVD 上由我完整跑同一套测试。
- 因此本文可以用于**能力边界和架构判断**，不能用于宣称“AAM 延迟已经全面超过它们”。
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
| **AAM（我们）** | Android 模拟器 | 7 | 纯 ADB、点击路径短、批量、超时、截图降级 | 真机暂未接入；MuMu 无 UI 树时只能截图降级 |
| `mobile-next/mobile-mcp` | Android + iOS，真机 + 模拟器 | 约 35 | 成熟、跨平台、Accessibility ref、批量命令 | 工具面更大；不是安全测试工具 |
| `iksnerd/adb-mcp` | Android | 81 | Android 工具非常全，AVD/日志/Gradle/生物识别等 | 项目较新；工具多，Agent 选择成本高 |
| `minhalvp/android-pilot` | Android | 7 | 轻、元素 ref、工具面小 | alpha；功能面窄 |
| `appium/appium-mcp` | Android + iOS | 约 31 | 标准 WebDriver/Appium 自动化，稳定测试体系 | 依赖重、启动慢，不适合临时快速控制 |
| **Badger** | Android | 59 | JADX、Frida、抓包、APK 分析、报告 | 不是轻量点击层；架构更重 |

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

**2026-12-04 复测修正**：当前工作树在 MuMu 1440x2560 上 `screencap -p` 约 0.63s，`mode=screenshot` MCP 往返 p50 约 685ms，未能复现早期的 229ms；AVD API 36 上 `mode=screenshot` p50 约 288ms，`mode=tree`（uiautomator）约 2.0s，`ui.tap` 约 21ms。因此截图降级是“可用兜底/快速观察”，不是低 token 或低延迟的绝对优势；ref 主链路仍受 uiautomator 启动和 idle wait 限制。详见 `BENCHMARK.md`。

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
- 尚未在同一台设备上完成 `AAM vs mobile-mcp vs iksnerd/adb-mcp` 的正式竞品基准。

## 6. 最终产品定位

**AAM 不应该做成另一个 Badger，也不应该一开始追求 80 个工具。**

它应该成为：

> Agent 的 Android 快速控制层：连接、观察、点击、滑动、批量操作、异常恢复。

分工建议：

- **AAM**：Android 模拟器快速控制
- **mobile-mcp**：跨平台/真机扩展参考
- **iksnerd/adb-mcp**：Android 专用能力库参考
- **Badger**：逆向、Frida、抓包、APK 分析 sidecar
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

> AAM 在自己的实测场景中点击延迟很低、工具面很小；对竞品目前只完成了能力调研，尚未完成同机性能对比。
