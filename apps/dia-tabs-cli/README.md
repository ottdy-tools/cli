# dia-tabs-cli

Dia 브라우저의 열린 탭을 터미널과 에이전트에서 보고 정리하는 CLI 입니다. 읽기 명령은 탭을 JSON 으로 내고, 탭을 바꾸는 명령은 기본이 미리보기이며 `--yes` 를 붙일 때만 실행합니다. 로그인된 탭에서 스크립트가 돌 수 있으므로 탭 안에서 JavaScript 를 실행하는 기능은 두지 않습니다. 에이전트가 탭을 정리하는 순서와 지킬 것은 `dia-tabs-cli --help` 의 「에이전트가 탭을 정리할 때」에 있습니다.

## 설치

```sh
brew install ottdy-tools/tap/dia-tabs-cli
```

- `dia-tabs-cli`, 링크를 여는 별칭 `dia-tabs-browser`, Dia 에 Apple Event 를 보내는 도우미 앱 `DiaTabsCLI.app` 이 함께 설치됩니다. 앱은 `$(brew --prefix)/opt/dia-tabs-cli/libexec/DiaTabsCLI.app` 에 있습니다.
- 처음 실행할 때 「DiaTabsCLI이(가) Dia을(를) 제어하려고 합니다」 권한 창이 뜨면 허용합니다.
- macOS 14 이상에서 돕니다.

## 명령

| 명령 | 하는 일 |
| --- | --- |
| `list` | 모든 탭을 JSON 배열로 냅니다. |
| `find <검색어>` | 제목이나 주소에 검색어가 든 탭을 냅니다. 영문 대소문자는 가리지 않습니다. |
| `dupes` | 주소가 같은 탭을 묶어 많은 묶음부터 냅니다. |
| `group --by domain\|window\|profile` | 호스트·창·프로필별로 묶어 많은 묶음부터 냅니다. 호스트가 없는 주소(`about:` 등)의 키는 `null` 입니다. |
| `snapshot [--keep N]` | 지금 탭을 `$XDG_STATE_HOME/dia-tabs-cli/snapshots/<UTC 시각>.json`(기본 `~/.local/state`)에 저장하고 최근 N개(기본 100)만 남깁니다. |
| `diff [<스냅숏 파일>]` | 마지막 스냅숏(또는 지정한 파일) 대비 열린 탭과 닫힌 탭을 냅니다. |
| `export [--md]` | 창·프로필별 Markdown 목록을 냅니다. |
| `close <탭 id>... [--yes]` | 닫을 탭 목록을 보이고, `--yes` 면 닫습니다. 없는 id 가 하나라도 있으면 아무것도 닫지 않습니다. |
| `open <주소> [--profile <이름>] [--yes]` | 새 탭을 엽니다. 그 프로필이 활성인 창이 없으면 맨 앞 창에 열고 그 프로필로 옮깁니다. `--yes` 면 새 탭 id 를 냅니다. |
| `move <탭 id> --profile <이름> [--yes]` | 탭을 다른 프로필로 옮기고 새 탭 id 를 냅니다. |
| `focus <탭 id> [--yes]` | 그 탭으로 옮겨 가고 그 창을 앞으로 가져옵니다. |
| `set-url <탭 id> <주소> [--yes]` | 탭 주소를 바꿉니다. |
| `window <창 id> minimized\|zoomed\|visible true\|false [--yes]` | 창 상태를 바꿉니다. 창을 숨겼으면 같은 명령에 `visible true` 로 되돌립니다. |
| `browse <주소>` | 미리보기 없이 Claude 계정에 맞는 프로필로 엽니다. `dia-tabs-browser <주소>` 와 같습니다. |

- `open`·`set-url`·`browse` 는 http·https 주소만 Dia 로 넘깁니다. `javascript:` 주소는 탭에서 스크립트를 실행하는 길이 되므로 앱도 같은 검사를 합니다.
- `list` 의 탭 필드는 `id`, `window`(창 id), `windowIndex`(맨 앞 창이 1), `index`(그 탭을 가져온 목록 안의 위치), `title`, `url`, `focused`, `pinned`, `loading`, `profile` 입니다.
- `diff` 는 주소별 개수로 열림·닫힘을 가립니다. 같은 탭에서 다른 주소로 이동한 것은 닫힘 하나와 열림 하나로 보입니다.
- `snapshot` 의 `takenAt` 과 `export` 의 머리 시각은 시스템 시간대로 적습니다.

종료 코드는 0 성공, 1 실패, 2 사용법·입력 오류, 3 Dia 꺼짐, 4 자동화 권한 없음, 5 대상(탭·창·프로필·스냅숏) 없음입니다. Dia 가 꺼져 있으면 켜지 않고 3 으로 끝납니다.

## 권한 구조

macOS 자동화(Apple Events) 권한은 Apple Event 를 보낸 「책임 프로세스」 기준으로 묻고 기억합니다. 터미널에서 `osascript` 를 바로 부르면 책임 프로세스가 터미널 쪽이 되어 그 프로그램 전체에 Dia 제어 권한을 주게 됩니다. 그래서 Dia 에 Apple Event 를 보내는 일은 작은 앱 `DiaTabsCLI.app`(`LSUIElement`, `NSAppleEventsUsageDescription`, 고정 bundle id `kr.silee.dia-tabs-cli`)만 하고, `dia-tabs-cli` 는 그 앱을 LaunchServices 로 띄웁니다.

1) `dia-tabs-cli` 는 실행 파일의 실제 위치(심볼릭 링크를 푼 위치) 옆 `../libexec/DiaTabsCLI.app` 을 `open -W -n -g -j --env DIA_TABS_CLI_STATUS_FILE=… --stdout … --stderr … DiaTabsCLI.app --args <동작>` 으로 띄웁니다. 앱은 Dock 에 나타나지 않고 앞으로 나오지 않습니다.
2) 앱은 정해진 동작(`dump`, `close`, `open`, `move`, `focus`, `set-url`, `window`)만 받습니다. 받은 문자열은 AppleScript 원문에 끼우지 않고 handler 인자로만 넘깁니다.
3) `open -W` 는 앱의 종료 코드를 돌려주지 않으므로, 앱이 종료 코드를 `DIA_TABS_CLI_STATUS_FILE` 에 남기고 `dia-tabs-cli` 가 그 값으로 끝납니다. 값이 없으면 실패(1)로 봅니다.
4) 탭 정리 로직(찾기·묶기·스냅숏·미리보기)은 Go 로 된 `dia-tabs-cli` 에 있어, 로직을 고쳐도 앱의 동작 목록은 바뀌지 않습니다.

권한은 시스템 설정 > 개인정보 보호 및 보안 > 자동화 > DiaTabsCLI 에서 Dia 를 켜고 끕니다. 처음부터 다시 묻게 하려면 `tccutil reset AppleEvents kr.silee.dia-tabs-cli` 를 실행합니다.

## Dia 에서 확인한 동작

2026-12-02(KST) Dia 실물에서 확인한 것입니다.

- 창의 `tabs` 는 그 창의 활성 프로필 탭뿐입니다. 다른 프로필의 탭은 창의 `profiles` 마다의 `tabs` 에만 있어, `list` 는 프로필 탭 목록을 먼저 모으고 어느 프로필에도 없는 창 탭을 활성 프로필로 붙입니다.
- `move` 로 다른 프로필에 옮긴 탭은 새 id 를 받습니다. `open` 은 새 탭을 그 창에서 보이는 탭으로 만듭니다.
- 창의 `index` 속성은 0 을 돌려주어 쓰지 않고, 창 번호는 AppleScript 창 순서(맨 앞이 1)로 셉니다.
- 탭 속성은 속성마다 목록으로 한꺼번에 읽습니다(탭 139개 기준 `list` 약 0.8초). 읽는 사이 탭이 바뀌면 두 번까지 다시 읽고, 그래도 어긋나면 1 로 끝납니다.
- Dia 를 다시 켠 뒤에도 탭 id 가 같은지는 확인하지 못했습니다.

## 링크를 계정별 프로필로 열기

`dia-tabs-browser <주소>` 는 `CLAUDE_CONFIG_DIR`(없으면 `~/.claude`)를 `$XDG_CONFIG_HOME/dia-tabs-cli/accounts.json`(기본 `~/.config`)의 대응표에서 찾아 그 프로필로 새 탭을 열고 그 탭으로 옮겨 갑니다.

- 대응이 없거나 비었거나, Dia 가 꺼져 있거나, 권한이 없거나, 프로필이 없으면 `open -b company.thebrowser.dia` 로 Dia 기본 동작대로 엽니다. 사용자가 누른 링크라 다른 명령과 달리 미리보기가 없고, 이때는 꺼진 Dia 도 켭니다.
- http·https 가 아닌 주소는 `open` 으로 시스템 기본 앱에 넘깁니다.

대응표는 Claude 설정 디렉터리를 키로, Dia 프로필 이름을 값으로 씁니다. 키의 `~` 와 끝의 `/` 는 무시하고, 같은 디렉터리가 여러 번 있으면 앞 항목을 씁니다. 프로필 이름은 `dia-tabs-cli group --by profile` 의 `key` 로 확인합니다.

```json
{
  "accounts": {
    "~/.claude": "<업무 계정에 쓸 프로필>",
    "~/.claude-personal": "<개인 계정에 쓸 프로필>"
  }
}
```

적용은 셸 설정에서 `BROWSER` 를 `dia-tabs-browser` 로 내보내는 것입니다. Claude Code 는 링크를 열 때 셸 없이 `BROWSER` 명령에 주소 하나를 인자로 넘깁니다(2026-12-02 KST, Claude Code 2.1.334 에서 아티팩트 열기로 확인). `BROWSER` 는 `gh browse`, Python `webbrowser` 같은 다른 프로그램도 쓰므로 그 링크도 이 대응표를 거쳐 열립니다.

## 개발

```sh
mise run test     # 가짜 open 으로 읽기·미리보기·조작·종료 코드·browse 를 확인
mise run build    # build/bin/dia-tabs-cli 와 build/libexec/DiaTabsCLI.app (build/bin/dia-tabs-cli 를 바로 실행할 수 있음)
mise run install  # ~/.local/bin/dia-tabs-cli·dia-tabs-browser 와 ~/.local/libexec/DiaTabsCLI.app, 개발 채널로 전환
```

- 앱 빌드에는 Xcode Command Line Tools 의 `swiftc` 가 필요합니다. 릴리스는 arm64·x86_64 를 합친 앱을 ad-hoc 서명해 싣습니다.
- Dia 와 권한이 필요한 실제 확인은 시험용 탭 하나(`https://example.com/?dia-tabs-cli-test`)를 `open` 으로 만들어 그 탭에만 조작하는 순서로 손으로 합니다.

## 지우기

```sh
brew uninstall dia-tabs-cli
rm -r ~/.local/state/dia-tabs-cli ~/.config/dia-tabs-cli
tccutil reset AppleEvents kr.silee.dia-tabs-cli
```
