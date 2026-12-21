# 보고: 창 제목 영역 고치기 (#4)

지시서: `docs/briefs/fix-titlebar.md`

## 바꾼 것

- **창 옵션** (`main.go`): `TitleBar: &mac.TitleBar{TitlebarAppearsTransparent: true}`를 `mac.TitleBarHidden()`으로 바꿨다. 이 값은 `TitlebarAppearsTransparent: true`, `HideTitle: true`, `FullSizeContent: true`다. 시스템은 창 제목을 그리지 않고(`setTitleVisibility`), 웹 화면이 창 전체를 쓰며, 닫기·최소화·확대 단추만 화면 위에 그린다. 창 제목은 전처럼 `SetTitle`로 설정한다(Mission Control과 창 메뉴에 쓰인다).
- **제목 띠** (`frontend/src/components/TitleBar.svelte`): 화면 맨 위, 창 폭 전체.
  - 높이 32px(경계선 1px 포함). 열은 `84px | 가운데 | 84px`. 왼쪽 84px은 비워 두고(글자도 누를 것도 없음), 오른쪽 84px은 제목이 창 가운데에 오도록 맞춘 여백이다.
  - 가운데에 `저장소 이름 — 파일 경로`. 저장소 이름은 굵게, 경로는 흐리게(`--muted`). 길면 `저장소 — 폴더/` 부분이 말줄임표로 줄고 파일 이름은 남는다(가운데 줄이기).
  - 띠 전체에 `--wails-draggable: drag`. 같은 행의 두 번째 누름(`mousedown`의 `detail === 2`)에 `WindowToggleMaximise`를 부른다.
  - 색은 파일 트리와 같은 `--panel`(#21222c)에 아래 경계선 `--panel-border`. 창이 뒤로 가면(`window` `blur`) 글자를 `--dim`으로, 앞으로 오면(`focus`) 되돌린다.
  - 전체 화면에서는 양옆 여백을 12px로 줄인다. 전체 화면 여부는 창 크기가 바뀔 때마다 `WindowIsFullscreen`으로 묻는다.
- **배치** (`App.svelte`): 띠가 있으면 격자 행이 `32px | 1fr | 24px`가 되고, 파일 트리(머리 포함)와 코드 면이 둘째 행, 상태 표시줄이 셋째 행이다. 위쪽 가운데 알림은 띠 아래(48px)로 내렸다. 빠른 열기와 심볼 창은 원래 위에서 64px이라 그대로 두었다.
- **실제 창에서만**: `Backend`에 `titleBar`, `toggleMaximise`, `isFullscreen`을 더했다. Wails 연결(`wails.ts`)은 `titleBar: true`, 시험용 연결(`http.ts`)은 주소에 `?titlebar=1`이 있을 때만 켠다(`&fullscreen=1`이면 전체 화면으로 본다. 확대 요청은 `window.__zoomCount`로 센다). 단위 시험용 가짜는 끈다. 그래서 1단계 가·나의 시험과 `make typo`의 화면에는 띠가 없다.

## Wails 원본에서 확인한 것 (v2.17.4)

- `internal/frontend/desktop/darwin/WailsContext.m` `CreateWindow`: `fullSizeContent || frameless || titlebarAppearsTransparent`이면 `NSWindowStyleMaskFullSizeContentView`를 붙이고, `hideTitle`로 `setTitleVisibility`를 정한다. 지시서의 원인 설명과 같다.
- **끌기**: `internal/frontend/runtime/desktop/main.js`가 `window`의 `mousedown`에서 `e.target`의 계산된 스타일 `--wails-draggable`이 `drag`이고, 주 단추이며, `e.detail === 1`일 때 `WailsInvoke("drag")`를 보낸다. 사용자 정의 속성은 상속되므로 띠 안의 글자 위에서도 끌린다. 네이티브 쪽(`WailsContext.m`의 메시지 처리)은 이 메시지에 마지막 왼쪽 누름 이벤트로 `performWindowDragWithEvent:`를 부르고, 전체 화면이면 아무것도 하지 않는다.
- **두 번 누르기**: Wails는 처리하지 않는다. `detail !== 1`인 누름은 끌기를 시작하지 않고 페이지에 남긴다. 그래서 띠가 두 번째 누름을 받아 `runtime.WindowToggleMaximise()`를 부르고, 네이티브 쪽은 `[mainWindow zoom:nil]`이다. `dblclick` 대신 두 번째 `mousedown`을 쓴 것은 첫 누름의 창 끌기 추적이 `mouseup`을 페이지에 넘기지 않을 수 있어서다.
- 전체 화면 들고 나기에 대한 이벤트는 런타임에 없다. 그래서 `resize` 때 `WindowIsFullscreen`을 묻는다.

## 시험

- **배치 시험** `tools/e2e/titlebar.sh`(`make e2e`에 더함). 실제 Go 코어와 화면 밖 웹뷰, 900×600, 긴 경로의 파일을 연 채 세 번 잰다.

  | | 띠 끔 | 띠 켬 | 띠 켬 + 전체 화면 |
  |---|---|---|---|
  | 띠 | 없음 | top 0, 높이 32, 폭 900, `--wails-draggable: drag` | 같음 |
  | 트리 머리, `.main`, `.code`, `.cm-editor`의 top | 0 | 32 | 32 |
  | 첫 코드 줄 − 편집기 top | 8 | 8 | 8 |
  | 상태 표시줄 top | 576 | 576 | 576 |
  | 왼쪽 위 84×32 안의 글자 / 누를 수 있는 요소 | `repo`(양성 대조: 검사가 글자를 본다) / 없음 | 없음 / 없음 | `repo`(단추가 없으므로 허용) / 없음 |
  | 제목 | | `repo — …/the-file-name-stays.md`, 앞부분이 줄고 파일 이름은 다 보임, 제목 왼쪽 끝 ≥ 84 | 다 보임, 왼쪽 여백 12 |
  | 두 번째 누름의 확대 요청 | | 1번 | 1번 |

  누를 수 있는 요소는 `button, a, input, select, textarea, [tabindex], [role=button], [role=option]`의 상자가, 글자는 텍스트 노드의 줄 상자가 그 영역과 겹치는지로 본다. 화면 사진은 `.scratch/e2e-titlebar/<실행>/<모드>/titlebar.png`(열지 않았다).
- `go vet -tags dev .`, `go vet ./...`, `make build` 통과.
- `make test`(Go 8묶음, vitest 40개), `make e2e`(1단계 가, 나, 띠), `make typo`(1배·2배 모두 통과, 수치는 1단계 가 보고서와 같다) 통과. 끝난 뒤 언어 서버 프로세스 없음.

## 확인 못 한 것

실제 창은 띄우지 않았다. 그래서 다음은 사용자가 본다.

- 단추의 세로 가운데가 띠의 가운데(16pt)와 맞는지, 84px이 단추 셋을 넉넉히 덮는지.
- 띠로 창이 끌리는지, 두 번 누르면 커지고 다시 두 번 누르면 돌아오는지. 시스템 설정의 "윈도우 제목 막대를 이중 클릭할 때"가 "최소화"나 "아무것도 안 함"이어도 앱은 늘 확대·복귀를 한다(그 설정을 읽지 않았다).
- WKWebView가 창이 뒤로 갈 때 `blur`, 앞으로 올 때 `focus`를 페이지에 보내는지(띠 글자 흐리게).
- 전체 화면에서 띠 모양과, 위쪽 가장자리에 마우스를 대면 내려오는 메뉴 막대와의 겹침.
- 띠의 색이 창 바탕(#292a35)과 트리(#21222c) 사이에서 어색하지 않은지.

## 사용자가 볼 것

```sh
make build
mkdir -p .scratch/data-manual && CODE_READER_DATA_DIR=$PWD/.scratch/data-manual build/bin/code-reader.app/Contents/MacOS/code-reader "$PWD"
```

1. 왼쪽 위 단추 셋이 띠 안에 있고 저장소 이름과 겹치지 않는다. 시스템이 그린 창 제목이 없고 코드 첫 줄이 가려지지 않는다.
2. 파일을 열면 띠 가운데에 `code-reader — 경로`가 보인다. 창을 좁히면 경로 앞부분이 `…`로 줄고 파일 이름은 남는다.
3. 띠의 아무 곳(글자 위 포함)을 끌면 창이 움직인다. 두 번 누르면 창이 커지고, 다시 두 번 누르면 돌아온다.
4. 다른 앱을 앞으로 가져오면 띠 글자가 흐려진다.
5. 초록 단추로 전체 화면에 들어가면 단추가 사라지고 제목이 왼쪽 여백 없이도 어색하지 않다. 나오면 다시 84px을 비운다.
6. Mission Control과 창 메뉴에 창 제목이 보인다.

## 작업 메모

- 이 지시서 앞에 1단계 다를 시작하다 멈췄다. 그때 저장소 파일은 고치지 않았고, 탐침 스크립트와 그 표본만 `.scratch/probe1c-1/`에 남았다. 그 탐침 중에 `.scratch/probe1c-1/probe.py`를 `sed -i`로 한 번 고쳤다(금지선 위반, `probe.py.bak`이 생김). 이후로는 쓰지 않았다. 또 그 탐침이 `XDG_CACHE_HOME` 없이 ty를 띄워 ty가 자기 캐시(`~/.cache/ty`)를 썼을 수 있다.
- 커밋, 푸시, 이슈 쓰기는 하지 않았다.

## 추가: 단추 자리를 재는 시험

지시서의 "추가: 단추 자리를 재는 시험" 절.

- `tools/e2e/winbuttons.swift`: Wails가 `mac.TitleBarHidden()`으로 만드는 것과 같은 모양의 창(`titled`, `closable`, `miniaturizable`, `resizable`, `fullSizeContentView`, 제목 숨김, 투명한 제목 막대)을 `defer: true`로 만들고 화면에 올리지 않는다. 프로세스는 활성화하지 않는다(`.prohibited`). `standardWindowButton` 셋의 틀과 제목 막대 높이를 창 위에서 잰 포인트로 JSON에 적는다. 본보기 `.scratch/winbtn-probe/buttons.swift`와 같은 방법이다.
- `tools/e2e/titlebar.sh`가 이 도구를 빌드해 돌리고, 띠를 켠 화면에서 잰 값과 견준다. 비워 둔 자리는 `[0, 제목의 왼쪽 끝) × [0, 띠 높이)`로, 수치를 시험에 따로 적지 않는다.
  - 판정: 단추 셋이 그 자리 안에 있고, 각 단추의 세로 가운데가 띠 높이의 절반과 1px 안에서 같다.
  - 양성 대조: 같은 판정을 폭 60px로 하면 확대 단추가 걸린다.

결과 (`.scratch/e2e-titlebar/tb-3/`, 통과):

| | x | 위에서 | 세로 가운데 |
|---|---|---|---|
| 닫기 | 9 ~ 23 | 9 ~ 23 | 16 |
| 최소화 | 32 ~ 46 | 9 ~ 23 | 16 |
| 확대 | 55 ~ 69 | 9 ~ 23 | 16 |
| 제목 막대 높이 (macOS 27.2.0) | | 32 | |
| 띠가 비워 둔 자리 (화면에서 잼) | 0 ~ 84 | 0 ~ 32 | 16 |

양성 대조(60px): `zoom outside 60x32`로 실패한다. 지시서의 표와 같은 값이다. `make e2e`에 이미 들어 있는 `titlebar.sh`가 이 단계를 함께 돈다.

확인 못 한 것: 실제로 보이는 창(Wails가 만든 창)의 단추 자리. 같은 모양의 창이 화면에 오를 때 단추가 옮겨지지 않는다고 본 것이다.
