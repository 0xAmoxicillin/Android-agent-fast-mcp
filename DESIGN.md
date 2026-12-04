# Android Agent Fast MCP 设计方案

状态：Draft，等待 review
日期：2026-12-03
目标平台：Android AVD 和第三方 Android 模拟器；真机接口后续启用
定位：让 Agent 以尽可能低的延迟、稳定的方式观察和操作 Android 设备

## 1. 一句话定义

这不是另一个 APK 逆向平台，而是一个 **Android 设备控制 MCP**：

- Agent 负责思考、规划、分析
- MCP 负责设备发现、连接、UI 观察、点击、输入、滑动、等待和批量操作
- JADX、Frida、抓包、Ghidra、Burp 等重工具不进入 MCP 热路径，由 Agent 按需调用独立 CLI 或 sidecar

名称：`AAM`（Android Agent Fast MCP）

## 2. 产品边界

### 2.1 做什么

- 连接 Android AVD 和第三方模拟器
- 列出在线设备、选择设备、等待设备恢复
- 启动/停止 AVD
- 连接常见第三方模拟器的 ADB 地址
- 获取当前 App、屏幕尺寸、前台 Activity
- 获取紧凑的 UI 元素树和元素引用
- 按元素引用点击，也支持原始坐标点击
- 输入文本、按键、滑动、滚动、长按
- 等待页面/元素/前台 App 状态
- 一次 MCP 调用执行多步 UI 操作
- 按需截图，不把截图放进每轮操作热路径
- 读取 logcat 和基础设备信息

### 2.2 不做什么

- 不做 APK 反编译
- 不做 Frida Hook
- 不做 HTTP/HTTPS 抓包
- 不做服务端 API 漏洞扫描
- 不做 iOS
- 不提供通用 `adb shell`
- 不默认暴露任意文件读写
- 不把 JADX、Frida、Burp、Ghidra 打包进核心进程

这些能力可以保留为独立 MCP、CLI 或工具链，由 Agent 在需要时调用。核心 MCP 必须保持小、快、稳定。

## 3. 核心设计原则

1. **热路径只做设备控制**：点击链路中不允许出现反编译、证书、代理或重型 Python GUI。
2. **持久连接，不做每次重连**：MCP 进程、ADB server、设备状态和 UI 引用都尽量缓存。
3. **观察优先于截图**：优先用 UI 元素树和元素 ref；截图只在 UI 树缺失或需要视觉证据时使用。
4. **批量优先于单步**：Agent 一次调用执行 `tap → type → wait → snapshot`，减少模型往返。
5. **元素 ref 优先于坐标**：坐标作为兜底，降低布局变化导致的误点。
6. **失败可恢复，结果可解释**：所有错误都有稳定错误码和恢复建议。
7. **默认最小权限**：默认 stdio、默认本机、默认单设备；危险动作需要会话能力开关。
8. **不复制 59/81 个工具**：用少量高层工具加 action 枚举，降低工具选择成本。

## 4. 总体架构

```text
Codex / Agent
    │
    │ MCP over stdio (JSON-RPC)
    ▼
┌──────────────────────────────────────┐
│ AAM Core (Go)                        │
│                                      │
│  Session Manager                     │
│  Device Registry                     │
│  Command Queue (per device)          │
│  UI Snapshot / Ref Cache             │
│  Error / Timeout / Cancellation      │
└──────────────┬───────────────────────┘
               │
      ┌────────┼───────────┐
      ▼        ▼           ▼
   ADB CLI   ADB Track    Optional Agent
   actions   devices      (v2, device-side)
      │        │           │
      └────────┴───────────┘
               │
        Android AVD / 第三方模拟器
```

### 4.1 控制平面与数据平面

- 控制平面：MCP 工具、会话、设备选择、状态机、超时、取消。
- 数据平面：ADB 命令、UI dump、input、screencap、logcat。
- 分析平面：JADX、Frida、Burp、Ghidra 等独立工具，不属于 AAM。

### 4.2 为什么用常驻 MCP 进程

- 避免每次工具调用重新初始化设备发现。
- 保存当前设备 serial、UI refs、前台 App、屏幕尺寸。
- 允许 `adb track-devices` 持续监听热插拔。
- 允许批量操作在同一个设备会话中连续执行。

## 5. 延迟模型

延迟来自五层：

1. 模型决定下一步要做什么
2. MCP 工具调用往返
3. 设备命令执行
4. Android UI/动画响应
5. 观察结果返回和解析

本设计主要优化第 2、3、5 层，不能承诺绕过 Android 动画本身。

### 5.1 关键优化

- 不在 `ui.tap` 前重复执行 `adb devices`
- 使用持久 ADB server
- 通过 `adb track-devices` 维护设备列表
- `ui.snapshot` 使用一次 `adb exec-out uiautomator dump /dev/tty`
- 不在热路径中执行 `uiautomator dump` 到设备文件再 `adb pull`
- UI ref 带 generation，避免陈旧坐标
- 支持 `ui.batch`，一次 MCP 调用执行多步
- 默认不截图；截图只在需要视觉证据时启用

### 5.2 目标延迟

以下是设计目标，不是当前实测值；需要在 AVD 和第三方模拟器上做基准后确认。

| 操作 | AVD/模拟器目标 p50 | AVD/模拟器目标 p95 |
|---|---:|---:|
| 热连接 `session.status` | < 20ms | < 50ms |
| `device.list`（已有缓存） | < 80ms | < 200ms |
| `ui.tap`（按 ref） | 50–120ms | < 250ms |
| `ui.type`（ASCII 短文本） | 50–150ms | < 300ms |
| `ui.snapshot` | 250–500ms | < 900ms |
| `ui.batch` 5 个动作，不含 wait | < 800ms | < 1.5s |
| `screen.capture` | 150–400ms | < 800ms |

第三方模拟器、资源不足的 AVD、复杂界面和系统动画会使延迟上升。
“毫秒级调度”指本机 MCP 和 ADB 命令调度，不等于所有 Android 页面都能在个位数毫秒内完成视觉更新。

### 5.3 可选设备端 Agent

无安装方案优先保证兼容性。若后续确实需要更低的连续操作延迟，可增加可选设备端 Agent：

- 通过 `adb forward` 建立本地端口
- Android 端小 Agent 常驻
- 用紧凑二进制或 WebSocket 协议传 UI 树和操作
- 可减少反复启动 `uiautomator` 的开销
- 不是 v1 必需，不能成为连接所有设备的前提

## 6. MCP 工具设计

目标工具数：7 个。

原则：工具按领域分组，使用 `action` 枚举，不把每个小动作都暴露成一个工具。

### 6.1 `session`

用于查询和维护会话状态。

```json
{
  "action": "status"
}
```

支持的 action：

- `status`：MCP、ADB、当前设备、当前 App、UI generation
- `reset`：清空 UI refs、当前设备缓存和前台状态
- `cancel`：取消当前等待或长任务

### 6.2 `device`

设备发现、选择和连接。

支持的 action：

- `list`：列出设备，包含 serial、型号、Android 版本、AVD/第三方模拟器类型和授权状态
- `select`：选择当前设备
- `connect`：连接第三方模拟器的 `host:port`
- `disconnect`：断开指定设备
- `info`：返回当前设备和屏幕信息

示例：

```json
{
  "action": "select",
  "serial": "emulator-5554"
}
```

### 6.3 `emulator`

AVD 生命周期。

支持的 action：

- `list`
- `start`
- `stop`
- `wait`

启动 AVD 是长任务，必须返回 job id 或状态，不能阻塞整个 MCP 进程。

### 6.4 `app`

应用生命周期。

支持的 action：

- `list`
- `info`
- `install`
- `launch`
- `stop`
- `foreground`

`install` 默认需要会话配置允许；不允许任意路径静默安装。

### 6.5 `ui`

核心 UI 操作工具。

支持的 action：

- `snapshot`：获取当前界面元素树
- `tap`：按 ref 或坐标点击
- `type`：向当前焦点输入文本
- `key`：发送 Android keyevent
- `swipe`：滑动
- `scroll`：在指定方向滚动
- `wait`：等待时间、前台 App、元素或文本
- `batch`：一次执行多步 UI 操作

#### `ui.snapshot`

请求：

```json
{
  "action": "snapshot",
  "max_elements": 120,
  "include_invisible": false
}
```

返回：

```json
{
  "generation": 42,
  "app": "com.example.app",
  "screen": {
    "width": 1080,
    "height": 2400,
    "density": 440
  },
  "elements": [
    {
      "ref": "e1",
      "role": "button",
      "text": "登录",
      "bounds": [120, 980, 960, 1080],
      "clickable": true,
      "enabled": true
    }
  ],
  "truncated": false
}
```

设计约束：

- 默认只返回可操作、可见、有文本或有语义的元素
- 大页面通过 `max_elements` 截断，并标记 `truncated`
- ref 只在当前 generation 内有效
- 页面变化后，旧 ref 返回 `STALE_REF`，不静默点到旧坐标

#### `ui.tap`

按 ref：

```json
{
  "action": "tap",
  "ref": "e1",
  "generation": 42
}
```

按坐标：

```json
{
  "action": "tap",
  "x": 540,
  "y": 1024
}
```

坐标使用设备像素，不使用缩放后的截图坐标。

#### `ui.type`

```json
{
  "action": "type",
  "text": "hello world",
  "clear": false
}
```

v1 直接支持 ASCII。
中文、emoji 和其他 Unicode 输入需要可选 helper 或设备端 Agent；不能假装 `adb input text` 支持所有字符。

#### `ui.batch`

```json
{
  "action": "batch",
  "steps": [
    {"action": "tap", "ref": "e1", "generation": 42},
    {"action": "type", "text": "demo@example.com"},
    {"action": "wait", "ms": 300},
    {"action": "snapshot", "max_elements": 80}
  ]
}
```

批量规则：

- 只允许 UI 白名单动作
- 每步可以有独立超时
- 任何一步失败，返回已完成步骤和当前快照
- 不自动重试非幂等动作
- 默认末尾不自动截图

### 6.6 `screen`

```json
{
  "action": "capture",
  "format": "png",
  "max_width": 720
}
```

截图用于：

- UI 树缺失
- Canvas/游戏/Flutter 自定义绘制
- 需要视觉证据
- 需要给用户展示结果

不应该在每步点击前都截图。

### 6.7 `log`

V1 提供按需读取，不做常驻日志流：

- `tail`：读取最近 N 行，可按 package、tag、level、关键字过滤
- `crash`：读取最近的崩溃信息

`tail` 必须有行数上限、总字节上限和执行超时，避免日志拖慢 MCP。
Phase 2 再增加 `start`、`poll`、`stop`、`clear` 的持续流模式。

## 7. UI 数据模型

### 7.1 Ref

`ref` 是一次 UI snapshot 内的稳定引用，例如 `e12`。

服务端维护：

```text
generation -> ref -> bounds + role + text + clickable
```

操作前校验：

- generation 是否匹配
- ref 是否存在
- 元素是否仍在当前层级

失败返回：

```json
{
  "code": "STALE_REF",
  "message": "UI changed; snapshot again",
  "latest_generation": 43
}
```

### 7.2 坐标空间

统一使用设备像素：

- `ui.tap` 坐标 = 设备像素
- `screen.capture` 返回原始尺寸和缩放比例
- 缩放截图只用于观看，不直接用于导坐标

### 7.3 元素筛选

默认返回：

- clickable
- focusable
- 有 text/content-desc
- 有 resource-id
- 可见且非零尺寸

过滤掉：

- 纯装饰容器
- 重复层级节点
- 屏幕外节点

这样能显著减少 token 和 Agent 解析时间。

## 8. 连接与设备适配

### 8.1 真机（v1 不启用）

V1 不启用 USB/Wi-Fi Android 真机，只保留统一的 `DeviceAdapter` 抽象，后续接入真机时不改变工具面。当前验收和性能数据只针对 Android 模拟器。

### 8.2 AVD

- 通过 Android emulator 启动
- 等待 `sys.boot_completed=1`
- 支持 headless
- 记录 serial 和 AVD 名称映射

### 8.3 第三方模拟器

统一使用 ADB，不绑定某家厂商 API：

- MuMu
- LDPlayer
- BlueStacks
- Nox
- Genymotion

连接策略：

1. 用户显式提供 `host:port`
2. 可选读取常见端口
3. `adb connect`
4. 等待 `device` 状态
5. 将 serial 加入设备注册表

不能在每次工具调用时重新探测所有模拟器端口。

### 8.4 多设备

v1 默认单活动设备；设备列表可以多设备。

后续如需并行：

- 每个设备独立 `DeviceSession`
- 每个设备独立命令队列
- 每个设备独立 generation
- 工具参数增加可选 `device_id`
- 不共享 UI refs

## 9. 稳定性设计

### 9.1 设备状态机

```text
DISCONNECTED
  -> UNAUTHORIZED
  -> ONLINE
  -> READY
  -> BUSY
  -> READY
  -> OFFLINE
```

### 9.2 恢复策略

- ADB 连接断开：指数退避重连
- `uiautomator` 空树：有限次数重试，再降级到截图
- 设备离线：清空 UI refs，不静默重试点击
- 模拟器进程退出：清理 stale serial
- MCP 进程重启：重新发现设备，但不复用旧 ref

### 9.3 超时与取消

每个动作有独立超时：

- tap：2s
- type：5s
- snapshot：5s
- screenshot：8s
- wait：调用方指定，设置上限
- emulator start：调用方指定，默认 180s

支持 MCP cancellation notification；取消后必须返回明确状态。

### 9.4 错误码

至少定义：

- `NO_DEVICE`
- `DEVICE_OFFLINE`
- `UNAUTHORIZED`
- `STALE_REF`
- `ELEMENT_NOT_FOUND`
- `UI_BUSY`
- `TIMEOUT`
- `CANCELLED`
- `UNSUPPORTED`
- `PERMISSION_DENIED`

错误必须包含恢复建议，不只返回 Python traceback。

### 9.5 日志

- 结构化日志
- 默认不记录密码、token、剪贴板内容
- 长文本截断
- 日志轮转
- 工具调用日志可以选择关闭

## 10. 安全边界

这是给 Agent 用的高权限设备控制层，安全不能靠“请只对授权设备使用”的文字。

### 10.1 默认安全

- 只使用 stdio
- 不监听网络
- 默认单设备
- 默认不提供 `adb shell`
- 默认不提供任意文件系统访问
- 安装 APK 需要会话 capability
- 模拟器 wipe 需要显式 capability

### 10.2 授权

启动配置：

```toml
[android]
allowed_serials = ["emulator-5554", "00008110-..."]
allow_install = false
allow_wipe = false
allow_keyevent = true
```

不在 allowlist 内的设备不能执行操作。

### 10.3 路径和命令

- 只允许配置中声明的 ADB 路径
- 不允许工具参数指定任意可执行文件
- 安装包路径限制在允许目录
- 不允许 `shell` 字符串拼接
- 所有外部命令使用 argv 数组，不使用 shell

## 11. 技术栈

推荐：**Go**

理由：

- 单文件二进制，启动快
- 低内存占用
- 并发和设备队列模型清晰
- 适合长期运行
- 官方 MCP Go SDK 可直接使用
- ADB、XML、JSON、进程管理都足够成熟

不推荐把 Python GUI 放进核心路径。
Badger 可以作为独立 sidecar，不参与 AAM 的点击热路径。

### 11.1 目录草案

```text
Android-agent-fast-mcp/
  DESIGN.md
  cmd/aam-mcp/
  internal/
    mcp/
    session/
    device/
    adb/
    emulator/
    ui/
    app/
    screen/
    logcat/
    config/
    errors/
    logging/
  testdata/
  docs/
```

### 11.2 传输

- v1：stdio MCP
- 可选：本机 Unix socket/HTTP，仅用于调试
- 默认不开放 TCP

## 12. MVP 范围

### Phase 1：纯 ADB 设备控制

- `session`
- `device`
- `emulator`
- `app`
- `ui.snapshot`
- `ui.tap`
- `ui.type`（ASCII）
- `ui.swipe`
- `ui.wait`（仅 `ms` 固定等待）
- `ui.batch`
- `screen.capture`
- `log.tail` / `log.crash`
- AVD + 第三方模拟器

验收：

- Codex 可以通过 stdio 连接
- 能选择 AVD 和第三方模拟器
- 能获取 UI 树并按 ref 点击
- 能一次批量执行 5 步
- 能恢复设备断连
- 1000 次点击不崩溃

### Phase 2：稳定性与 Unicode

- `ui.wait` 条件等待（前台 App、元素、文本）
- logcat
- 可选中文字符输入 helper
- 更完善的 stale ref 恢复
- UI 树缺失时截图降级

### Phase 3：可选设备端 Agent

- 更低的连续操作延迟
- 更完整的 UI 树
- Unicode 输入
- 长连接命令通道
- 仍保持纯 ADB 模式作为兼容后备

## 13. 性能验收方案

在同一个 AVD 和同一个第三方模拟器上，对以下操作做 100 次采样：

- `device.list` 热缓存
- `ui.snapshot`
- `ui.tap` 按 ref
- `ui.tap` 按坐标
- `ui.batch` 5 步
- `screen.capture`
- 设备断连后恢复

记录 p50、p95、p99、失败率和内存/CPU。

对比对象：

- AAM
- mobile-mcp
- Badger MCP
- adb-mcp

验收门槛：

- `ui.tap` p50 < 120ms，p95 < 250ms
- `ui.snapshot` p50 < 500ms，p95 < 900ms
- 5 步 batch（不含 wait）p95 < 1.5s
- 连续 1000 次操作无崩溃、无静默误点

## 14. 关键取舍

### 14.1 为什么不做大而全

工具越多，Agent 越难选，上下文越大，调用越慢。
JADX/Frida/抓包是低频重操作，应该由 Agent 显式调用独立工具，而不是常驻在设备控制 MCP 中。

### 14.2 为什么不直接使用 Badger

Badger 适合 Android 安全实验台，但 59 个工具、Python GUI 依赖、每次点击前设备检查和 dump+pull UI 链路不适合作为高频点击层。

### 14.3 为什么不直接使用 mobile-mcp

mobile-mcp 是很好的参考和备选，但它的工具面仍然偏大，且跨平台抽象会引入不需要的 iOS 逻辑。AAM 只做 Android 热路径，可以更小、更可控。

## 15. 已确认决策（2026-12-03）

1. **Android 模拟器 only**：v1 只支持 AVD 和第三方 Android 模拟器，不启用真机；真机接口后续单独接入，不改变工具面。
2. **Go 作为核心语言**：单文件、低启动开销、适合长期运行。
3. **v1 纯 ADB**：不安装设备端 Agent；兼容性优先，性能瓶颈实测后再考虑可选 Agent。
4. **v1 单活动设备**：允许多设备发现和切换，但同一时刻只操作一台。
5. **`app.install` 默认关闭**：配置中显式允许后才可安装，并限制 APK 来源目录。
6. **logcat 按需读取**：v1 提供有上限的 `log.tail` 和 `log.crash`，不做常驻流；Phase 2 再增加 `start/poll/stop`。
7. **截图按需使用**：`screen.capture` 可用，但不进入每次点击的默认热路径。
8. **Unicode 输入限制**：v1 先支持 ASCII，Phase 2 通过可选 helper 或设备端 Agent 补充。

## 16. 推荐结论

建议先做一个 **7 工具、stdio、Go、纯 ADB、无 GUI、无逆向依赖** 的 MVP：

- AVD/第三方模拟器统一走 ADB
- UI 树 + ref 点击 + batch 作为核心体验
- 不把 JADX、Frida、抓包塞进热路径
- 用 Badger 作为逆向 sidecar
- 用基准数据决定是否需要 Phase 3 的设备端 Agent

这个方案的目标不是“功能最多”，而是让 Agent 在 Android 模拟器上**连得快、看得快、点得准、出错能恢复**。

## 17. 竞品对比与验收计划

“比市面上的好用”不能只靠主观感受，必须用同一套设备、同一套测试 App、同一套 Agent 提示词做可重复测试。

### 17.1 对比对象

- `mobile-next/mobile-mcp`
- `minhalvp/android-mcp-server`
- `iksnerd/adb-mcp`
- `appium/appium-mcp`
- 本机 Badger MCP
- AAM

### 17.2 测试环境

- 同一台 Mac
- 同一个 AVD 和同一个第三方模拟器
- 同一个 AVD
- 同一个测试 App
- 固定系统动画设置
- 冷启动和热连接分别测试

### 17.3 必测指标

| 维度 | 指标 |
|---|---|
| 连接 | 冷启动、热连接、设备发现、断线恢复耗时 |
| 点击 | 单次 tap p50 / p95 / p99、失败率 |
| 识别 | snapshot 延迟、元素完整度、ref 点击命中率 |
| 批量 | 5 步 / 10 步 batch 总耗时、成功率和回滚错误 |
| Agent 效率 | 完成同一业务流程的总耗时、工具调用次数、token 使用量 |
| 稳定性 | 连续 1000 次操作、50 次断开重连、1 小时内存/CPU |
| 兼容性 | AVD、MuMu、LDPlayer、BlueStacks |
| 安全 | 陈旧 ref 是否拒绝、危险操作是否有 capability 门禁 |

### 17.4 “我们更好”的量化门槛

- `ui.tap` p50 ≤ 100ms，p95 ≤ 250ms（AVD/模拟器）
- `ui.snapshot` p50 ≤ 400ms，p95 ≤ 900ms（AVD/模拟器）
- 5 步 batch（不含显式 wait）p95 ≤ 1.5s
- 连续 1000 次操作成功率 ≥ 99.5%
- 陈旧 ref 不得静默误点，必须 100% 返回 `STALE_REF`
- 同一业务流程的工具调用次数不高于 mobile-mcp，并且明显低于 Badger
- 热连接耗时和设备发现耗时优于 Badger

### 17.5 结论口径

AAM 不追求在逆向、反编译、Frida、抓包上超过 Badger；AAM 要在以下三件事上胜出：

1. **连接更稳**
2. **点击和观察更快**
3. **Agent 完成业务流程所需的调用更少**

如果一个方案功能更多但点击闭环更慢、工具选择更复杂，它不适合作为 AAM 的直接竞品目标。
