# GuacWin - Windows 네이티브 Apache Guacamole 실행기

[English](README.en.md) | [日本語](../../README.md) | [简体中文](README.zh-CN.md) | [繁體中文](README.zh-TW.md) | **한국어** | [Español](README.es.md) | [Français](README.fr.md) | [Deutsch](README.de.md)

GuacWin은 [Apache Guacamole](https://guacamole.apache.org/)을 Windows에서 그대로 실행합니다.
**WSL도 Docker도 필요 없습니다.** 공식 `guacamole.war`를 Windows 네이티브 Tomcat으로 제공하고,
공식 `guacd`는 QEMU 안의 작은 Alpine Linux 어플라이언스에서 실행합니다.

- 공식 배포물만 사용: Guacamole 1.6.0, Tomcat 9, Temurin JRE 21, Alpine 3.25, QEMU, SDL3
- 세 가지 설치 방식: 관리자 설치 프로그램, UAC 없는 사용자 설치 프로그램, 포터블
- `guacwin-autostart.exe`: Windows 서비스와 자동 시작을 한 화면에서 관리하는 전용 프로그램
- 관리 콘솔: 127.0.0.1:38180
- 설치 프로그램 8개 언어, 이모지 없음, 제작자 **Hikaproj**, 라이선스 **MIT**

![구성](../../assets/diagrams/architecture.svg)

## 특징

| 항목 | 내용 |
| --- | --- |
| 요구 사항 | Windows 10 1809 이상, Windows 11, Server 2019+, IoT/Embedded/LTSC (64비트) |
| 가상화 | WHPX가 있으면 사용, 시작할 수 없으면 QEMU가 자동으로 TCG로 전환 |
| 관리 | 시작, 중지, 재시작, 실시간 상태와 로그, 연결 편집(RDP/VNC/SSH/Telnet/Kubernetes), Guacamole 설정, Monaco XML 편집기 |
| 자동 시작 | 서비스 자동 / 서비스 지연 자동 / 로그온 후. GUI, 콘솔, 트레이 메뉴, 설치 페이지에서 설정 |
| 트레이 | `guacwin-tray.exe`, 순수 Win32, 탐색기 재시작 후 아이콘을 다시 등록 |
| 임베디드 Windows | `wmic` 미사용; Go는 Win32 API, PowerShell은 `Get-CimInstance`; zip 해제 3단계 대체 |
| 의존성 | Go 표준 라이브러리만 (cgo 없음, 외부 DLL 없음) |
| 임시 게스트 SSH | 기본은 꺼짐. 콘솔에서 15/30/60분 또는 3시간 동안 일회용 비밀번호로 켜며, 루프백에서만 열리고 Guacamole에 appliance용 SSH 연결을 추가합니다 |
| 네트워크 진단 | 콘솔이 appliance의 `ip addr`, 라우트, DNS를 확인하고 게스트에서 대상으로의 접속을 시험합니다 (10.0.2.2는 이 PC) |

## 세 가지 버전

| | 관리자 설치 프로그램 | 사용자 설치 프로그램 | 포터블 |
| --- | --- | --- | --- |
| 파일 | `GuacWin-Setup-1.1.10.exe` | `GuacWin-Setup-User-1.1.10.exe` | `GuacWin-Portable-1.1.10.zip` |
| UAC | 필요 | **전혀 없음** | **없음** |
| 프로그램 위치 | `C:\Program Files\GuacWin` | `%LOCALAPPDATA%\Programs\GuacWin` | 압축을 푼 폴더 |
| 데이터 | `%ProgramData%\GuacWin` | `%LOCALAPPDATA%\GuacWin` | 폴더 안의 `data\` |
| 레지스트리 | HKLM 제거 정보 | HKCU만 | 쓰지 않음 |
| 자동 시작 | 서비스(자동/지연) 또는 로그온 후 | 로그온 후(HKCU Run) | 설정 페이지의 로그온 후 |
| Windows 서비스 | 등록 가능 | 사용하지 않음 | 사용하지 않음 |
| 제거 | 시작 메뉴 / 앱 | 시작 메뉴 / 앱(HKCU) | 폴더 삭제 |

## 빠른 시작

### 관리자 설치 프로그램

1. `GuacWin-Setup-1.1.10.exe`를 실행하고 UAC에서 "예"를 누릅니다.
2. 설치 언어(8개)를 고릅니다. 라이선스 페이지도 함께 바뀝니다.
3. "자동 시작과 Windows 서비스" 페이지에서 시작 시점을 고릅니다: 현재 설정 유지,
   자동 시작 안 함, 로그온 전(서비스 자동 또는 지연 자동), 로그온 후(0/15/30/60/120초
   또는 직접 입력한 초).
4. 필요하면 "설치 후 Windows 서비스를 등록하고 시작"을 선택합니다.
5. 실행 환경(약 250MB)을 내려받고 설치가 끝납니다.

선택한 내용은 `guacwin.json`에도 저장되어 콘솔과 `guacwin-autostart.exe`가 같은 상태를
보여 줍니다. 이전 버전은 그대로 덮어쓰고, 같거나 더 새로운 버전은 제거한 뒤 다시 설치하며
`runtime\`과 설정은 유지합니다.

자동 설치:

```
GuacWin-Setup-1.1.10.exe /S /AUTOSTART=service /START_SERVICE
GuacWin-Setup-User-1.1.10.exe /S /AUTOSTART=logon /AUTOSTART_DELAY=30
```

`/SKIP_RUNTIME`, `/CLEAN_RUNTIME`, `/REMOVE_DATA`도 사용할 수 있습니다.

### 사용자 설치 프로그램 (UAC 없음)

1. `GuacWin-Setup-User-1.1.10.exe`를 실행합니다. 관리자 암호도 UAC도 없습니다.
2. 프로그램은 `%LOCALAPPDATA%\Programs\GuacWin`, 데이터는 `%LOCALAPPDATA%\GuacWin`에 설치됩니다.
3. 자동 시작은 "로그온 후"만 선택할 수 있고 Windows 서비스는 등록하지 않습니다.
4. 제거 시 HKCU 정보와 프로그램 폴더를 지우고 데이터 폴더를 남길지 묻습니다.

### 포터블

1. `GuacWin-Portable-1.1.10.zip`을 원하는 폴더(USB 메모리 포함)에 풉니다.
2. `GuacWin-Portable.exe` 또는 `guacwin-tray.exe`를 실행합니다.
3. 폴더 안에 `data\`, `runtime\`, `logs\`가 만들어집니다. 관리자 권한과 레지스트리가 필요 없습니다.
4. 처음에는 `scripts\fetch-runtime.ps1`을 실행하거나 콘솔의 안내를 따릅니다.

## 자동 시작과 Windows 서비스

`guacwin-autostart.exe`는 전용 창입니다(매니페스트에서 관리자 권한을 요구하므로 UAC가 표시됩니다).
서비스 등록 여부, 상태와 시작 유형, 현재 자동 시작 방식, 설정과의 일치 여부, 사용 중인 파일을
보여 줍니다. 네 가지 시점 중 하나를 고르고 "적용하고 저장"을 누릅니다. 다른 버튼으로 서비스를
등록, 시작, 중지, 해제하거나 관리 콘솔을 열 수 있습니다. 모든 동작은 반복 실행해도 안전합니다:
이미 등록된 서비스에서 "등록"을, 이미 중지된 서비스에서 "중지"를 눌러도 오류 대신 현재 상태를
알려 줍니다.

시작 메뉴, 콘솔의 "설정" 페이지, 트레이 오른쪽 클릭 메뉴에서 열 수 있습니다.

| 모드 | 방식 | 권한 |
| --- | --- | --- |
| 자동 시작 안 함 | 아무것도 등록하지 않음 | - |
| 로그온 전(서비스) | Windows 서비스 `GuacWin`, `start=auto` | 관리자 |
| 로그온 전(지연 서비스) | Windows 서비스, `start=delayed-auto` | 관리자 |
| 로그온 후 | HKCU Run 값 `guacwin-tray.exe --autostart-delay N` | 사용자 |

## 관리 콘솔

기본 주소는 <http://127.0.0.1:38180/>입니다. 대시보드, 연결, Guacamole 설정,
XML 편집기(Monaco), 실시간 로그, 설정(자동 시작 앱 버튼과 경로 포함), 정보
(버전, 제작자 Hikaproj, 라이선스, 구성 요소) 화면이 있습니다. 루프백에서만 수신하고, 변경 요청마다
실행별 폼 토큰을 요구합니다. 각 연결은 머리글을 한 번 클릭하면 카드 전체가
접히는 큰 카드이며, 모두 열기와 모두 닫기 버튼이 있습니다.

## 관리 콘솔 공개 범위

설정 화면, 설치 관리자 페이지 또는 `guacwin console-bind`에서 세 가지 모드를
선택할 수 있습니다. `loopback`(127.0.0.1 전용, 프록시 헤더 무시, 기본값),
`loopback_proxy`(127.0.0.1 전용이지만 로컬 리버스 프록시가 `X-Forwarded-*` /
`Forwarded`를 전달할 수 있음: Nginx, Caddy, IIS, Cloudflare Tunnel, Tailscale
Serve 등) 그리고 `all`(0.0.0.0, LAN에서 접근 가능, Host와 Origin은 비교하지 않음)입니다.
0.0.0.0은 대기 인터페이스일 뿐이며 트레이, 서비스, 바로 가기는 항상
http://127.0.0.1:38180/을 엽니다. 변경은 다음 시작부터 적용됩니다(서비스가 콘솔을
실행 중이면 서비스를 다시 시작하세요).

## 임베디드 Windows

`wmic`을 사용하지 않습니다. 프로세스는 Go에서 Win32 API로, PowerShell에서 `Get-CimInstance`로
확인합니다. `fetch-runtime.ps1`은 PowerShell 3.0 이상에서 동작합니다. zip은 `Expand-Archive`,
`ZipFile`, `Shell.Application` 순서로 시도하고, TLS 1.2(가능하면 1.3)를 명시하며,
프록시(`-Proxy`)와 오프라인 캐시(`runtime\cache\downloads`, `-Offline`)를 지원합니다.
공백이나 일본어가 들어간 경로는 `CommandLineToArgvW` 규칙으로 인용하며 단위 테스트로 확인합니다.
방화벽 규칙 추가가 실패해도 설치는 계속됩니다.

## 라이선스

GuacWin 본체는 **MIT License**(`Copyright (c) 2026 Hikaproj`)로 배포됩니다
([LICENSE](../../LICENSE)). 실행 시 사용하는 서드파티 소프트웨어는 각자의 라이선스를 따르며,
버전, 라이선스, 내려받기 위치와 소스 코드 안내는
[THIRD-PARTY-NOTICES.md](../../THIRD-PARTY-NOTICES.md)에 있습니다.

## 더 보기

- [日本語 README](../../README.md)
- [Wiki](https://github.com/hikaproj/guacamole-windows/wiki)
- [CHANGELOG](../../CHANGELOG.md)
