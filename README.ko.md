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

## 왜 필요한가

- AVD에서 `uiautomator dump`는 약 2초 걸려 관찰 흐름을 끊습니다.
- MuMu/LDPlayer에는 `uiautomator`가 없어 UI 트리를 못 쓰는 경우가 많습니다.
- 기존 Android MCP는 도구가 35~81개로 많아 선택 비용이 큽니다.
- 오래된 ref는 잘못된 좌표를 누를 수 있고, adb는 타임아웃 없이 멈출 수 있습니다.

## 주요 강점

| 영역 | 결과 |
|---|---|
| 도구 수 | 7개 (`session/device/emulator/app/ui/screen/log`) |
| 탭 | helper 경유 **2~5ms**, 순수 ADB 약 21~38ms |
| 트리 | helper 사용 시 **10~57ms**, AVD uiautomator 약 2초 |
| 배치 | 5회 탭 **6ms** (p50) |
| 안전성 | generation + dirty + TTL로 오래된 ref 거부 |
| 폴백 | `a11y > uiautomator > screenshot` 자동 전환 |

## 동작 확인

Android 설정에서 “网络和互联网” 항목을 ref tap으로 눌러 다음 화면으로 이동합니다:

| 클릭 전 | 클릭 후 |
|---|---|
| ![Settings before](docs/assets/nav-settings-before.png) | ![Settings after](docs/assets/nav-settings-after.png) |

## 실측

- 사용자 앱 19개 전부 실행 및 클릭 성공(17개는 UI 트리 ref 사용), 이후 `app.stop`.
- MCP 호출 1000회 / 내부 동작 1800회: **실패 0건**.
- tap p50 **2.2ms**, tree p50 **50.8ms**, batch(5 taps) p50 **5.6ms**.

자세한 내용은 [중문 README](README.md), [BENCHMARK.md](BENCHMARK.md), [COMPARISON.md](COMPARISON.md) 참고.

## 시작하기

```bash
go build -o bin/aam-mcp ./cmd/aam-mcp
go build -o bin/aam-helper ./cmd/aam-helper
bin/aam-helper setup
```

MCP 클라이언트 설정은 `mcp-config.example.json`을 참고하세요. 평상시에는 `ui.snapshot mode=tree`를 우선 사용하고, 스크린샷은 Canvas/WebView/게임 화면이나 시각적 증거가 필요할 때만 쓰세요.

## Contributors

- [0xAmoxicillin](https://github.com/0xAmoxicillin)

## Star History

[![Star History Chart](https://api.star-history.com/svg?repos=0xAmoxicillin/Android-agent-fast-mcp&type=Date)](https://star-history.com/#0xAmoxicillin/Android-agent-fast-mcp&Date)

> Star History is provided by star-history.com. This repository is private, so the chart service cannot read it; the chart will render once the repository is public.
