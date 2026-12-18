<div align="center">

# Android Agent Fast MCP

**Android 에이전트에게 빠르고 안정적인 ‘손’을 제공합니다.**

![Go](https://img.shields.io/badge/Go-1.24-00ADD8?style=flat-square&logo=go)
![MCP](https://img.shields.io/badge/MCP-stdio-7C3AED?style=flat-square)
![Tools](https://img.shields.io/badge/tools-7-111827?style=flat-square)

<p>
  <a href="README.md">中文</a> · <a href="README.en.md">English</a> · <b>한국어</b>
</p>

</div>

Android Agent Fast MCP(AAM)은 순수 ADB 기반으로 Android 에뮬레이터를 관찰·제어하는 경량 MCP 서버입니다. `uiautomator`가 없는 에뮬레이터를 위해 선택적 접근성 helper를 제공합니다.

선택적 **`badger` 게이트웨이**를 켜면 AAM 하나로 단일 MCP 진입점이 됩니다. 기존 7개 고속 제어 도구는 그대로 두고, Badger 보안 워크벤치(APK/JADX 분석, Frida 후킹, MITM 프록시, 트래픽/API 감사, 리포트)를 `badger` 도구 1개로 필요할 때 호출합니다.

## 왜 필요한가

- AVD에서 `uiautomator dump`는 약 2초 걸려 관찰 흐름을 끊습니다.
- MuMu/LDPlayer에는 `uiautomator`가 없어 UI 트리를 못 쓰는 경우가 많습니다.
- 기존 Android MCP는 도구가 35~81개로 많아 선택 비용이 큽니다.
- 오래된 ref는 잘못된 좌표를 누를 수 있고, adb는 타임아웃 없이 멈출 수 있습니다.

## 주요 강점

| 영역 | 결과 |
|---|---|
| 도구 수 | 7개 (`session/device/emulator/app/ui/screen/log`) |
| 탭 | helper 경유 **2~3ms**, 순수 ADB 약 21~38ms |
| 트리 | helper 사용 시 **50~66ms**, AVD uiautomator 약 2초 |
| 배치 | 5회 탭 **약 218ms** (직렬 제스처) |
| 안전성 | generation + dirty + TTL로 오래된 ref 거부 |
| 폴백 | `a11y > uiautomator > screenshot` 자동 전환 |
| 보안 게이트웨이(선택) | `badger` 도구 1개로 Badger 68개 도구 온디맨드 호출; 지연 시작, 프록시 오버헤드 +0.2ms; 명시적으로 설정(플래그 또는 `BADGER_MCP_*` 환경변수)하기 전까지는 7개 도구 유지 |

## 데모

실제 MuMu 화면 녹화: 설정 → 네트워크 → 뒤로 → `app.stop`; Gmail → `app.stop`; 개발 도구 → CPU → `app.stop`.

![AAM live demo](docs/assets/aam-live.gif)

## 실측

- 실행 가능한 사용자 앱 19개 전부 실행·클릭 성공, 이후 `app.stop`.
- MCP 호출 1000회 / 내부 동작 1800회: **실패 0건**.
- tap p50 **2.2ms**, tree p50 **50.8ms**, batch(5 taps) p50 **218ms**.

자세한 내용은 [중문 README](README.md), [BENCHMARK.md](BENCHMARK.md), [COMPARISON.md](COMPARISON.md) 참고.

## 시작하기

```bash
go build -o bin/aam-mcp ./cmd/aam-mcp
go build -o bin/aam-helper ./cmd/aam-helper
bin/aam-helper setup
```

MCP 클라이언트 설정은 `mcp-config.example.json`을 참고하세요. 평상시에는 `ui.snapshot mode=tree`를 우선 사용하고, 스크린샷은 Canvas/WebView/게임 화면이나 시각적 증거가 필요할 때만 쓰세요.

### 선택: Badger 보안 게이트웨이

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

> `badger` 게이트웨이 플래그는 0.3.0부터 제공됩니다. [mcp-config.badger.example.json](mcp-config.badger.example.json) 참고.
- `--badger-mcp <경로>`(stdio 자식 프로세스, 지연 시작) 또는 `--badger-url http://127.0.0.1:8765/mcp`(실행 중인 Badger GUI MCP HTTP); 기본 비활성, 명시 설정 시에만 8번째 도구 등록, `--no-badger`로 무시. 활성화 시 Badger 전체 도구(adb shell, 로컬 파일 읽기, 설치, Frida/프록시 등)가 MCP 클라이언트에 노출되므로 승인된 테스트 에뮬레이터에서만 사용하세요.
- `badger` actions: `status`, `list`, `help`, `call` (Badger 결과의 `structuredContent` / `isError` 그대로 반환, 선택한 serial 자동 동기화).

## Contributors

- [0xAmoxicillin](https://github.com/0xAmoxicillin)

## Star History

[![Star History Chart](https://api.star-history.com/svg?repos=0xAmoxicillin/Android-agent-fast-mcp&type=Date)](https://star-history.com/#0xAmoxicillin/Android-agent-fast-mcp&Date)

> Star History is provided by star-history.com. 저장소는 공개되어 있으며, star가 쌓이면 차트가 자동으로 업데이트됩니다.
