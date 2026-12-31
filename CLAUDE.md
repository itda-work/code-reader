# code-reader

에이전트가 쓴 코드를 사람이 읽는 읽기 전용 macOS 앱. Go + Wails v2, 화면은 Svelte와 CodeMirror 6, 언어 서버는 rust-analyzer, ty, gopls, tsc(TypeScript 7), svelteserver. 1단계(읽는 면)를 만드는 중이다.

- 무엇을 왜 만드는지: `docs/PLAN.md`
- 열린 일(할 일, 결함, 미룬 것, 결정이 필요한 것): GitHub 이슈 `itda-work/code-reader`. 로컬 파일로 관리하지 않는다.
- 맡은 일: `docs/briefs/`의 지시서. 결과는 `docs/reports/`에 쓴다.
- 스파이크 코드: `spikes/<이름>/`
- 앱 코드: `main.go`와 `app.go`(Wails를 아는 Go 코드 전부), `internal/`(코어), `frontend/`(화면), `tools/`(시험 도구)
- 명령: `make dev`, `make build`, `make test`, `make typo`. 그 밖에 `make e2e`, `make size`
- 임시 파일: `.scratch/`. 커밋하지 않는다.

## 일하는 방식

- 오케스트레이터가 지시서를 쓰고, 구현은 새 herdr pane의 구현자(`cc`, opus, medium)에게 맡긴다.
- 구현자는 커밋, 푸시, 이슈 쓰기를 하지 않는다. 오케스트레이터가 결과를 확인한 뒤 커밋하고 이슈에 요약을 남긴다.

## 새 pane 띄우기 (herdr·tern)

- 다른 에이전트(Claude Code, Codex)는 지금 쓰는 터미널의 새 pane 에 띄운다. `HERDR_ENV=1` 이면 `herdr`, 아니고 `TERM_PROGRAM=tern` 이면 `tern` CLI 를 쓴다. 문서에 「herdr pane」 이라고 적힌 곳도 같다. herdr 공간(workspace)과 `herdr` 를 부르는 스크립트는 herdr 안에서만 쓴다.
- tern 에서는 아래 순서로 한다. `<id>` 는 `split` 이 찍는 `block` 값이다.

  ```sh
  tern split "$TERN_PANE" right --cwd "$PWD" --json -- claude   # 좁으면 down
  tern capture <id>                 # 입력칸이 뜬 것을 보고 보낸다
  tern send <id> text "<요청>"
  tern send <id> keys enter
  tern agents                       # working 을 본 뒤에 기다린다
  tern agents wait <id> --until idle,waiting_input --timeout <초>
  tern capture <id> --scrollback
  tern close <id>                   # 자기가 연 pane 만
  ```

- 긴 요청과 긴 답은 파일로 주고받는다.

## 코드에서 지킬 것

- 연 저장소는 신뢰하지 않는다. git은 `internal/gitlist`에서만 부르고, 방어 옵션과 환경을 붙이는 `gitlist.Command`로만 만든다. git 객체(작성자, 이력)는 `internal/gitlist/history.go`의 `runHistory`로만 읽고, 그 함수가 신뢰를 확인한다. 쓸 수 있는 git 명령은 `checkArgs`에 적힌 것뿐이다.
- 파일 내용과 커밋 메시지가 화면에 닿는 문은 일곱이다. 지금 내용은 `repo.Read`, 이미지는 `repo.ReadImage`(종류는 앞머리 바이트로 정하고, SVG는 글로만 보인다), 라이브러리의 원문은 `internal/outside`(바인딩 `ReadOutside`), 변경함과 커밋의 두 쪽은 `internal/changes`의 `Text`(바인딩 `ChangeText`), 읽음으로 표시할 때 남긴 글은 `ReadText`, 변경과 함께 적힌 커밋 메시지와 시험 이름은 `ChangeReasons`, AI가 고른 근거의 원문은 `AskReasons`와 `KnownReasons`다. 변경함의 것은 모두 마지막 훑기의 목록에 있는 경로만 받고, 근거를 묻는 셋에는 줄 범위만 보낸다. 화면은 git 객체, 커밋, 사본을 해시로 부르지 못한다. git 객체의 내용을 읽는 `gitlist.Blob`과 `gitlist.Message`는 `internal/changes`만 부른다. 작업 트리와의 비교는 Go에서 파일을 읽어 해시한다. 작업 트리를 보는 git 명령(`status`, `diff`, `diff-index`)은 저장소의 필터를 실행하므로 허용 목록에 넣지 않는다. 목록에는 연 폴더 안에 실제로 있다고 확인한 이름만 넣는다.
- 저장소 밖의 파일은 `internal/outside`로만 읽는다. 앱이 스스로 찾은 라이브러리 폴더 안의 원문이고, 이 폴더를 연 뒤 언어 서버의 답이 가리킨 것만 연다. 저장소의 글은 그 폴더를 늘리지 못한다. 신뢰를 거두면 닫힌다. 원문을 대화, 감시, 사용처 수, 작성자, 보던 자리에 넣지 않는다. 대화에는 이름과 라이브러리 이름표만 나간다. 설명 상자의 글은 이 문을 지나지 않고, 상자의 링크는 다른 답이 이미 연 파일만 연다.
- 변경함의 기준은 사용자가 고를 때만 옮긴다. 읽음 표시 파일(`internal/readmarks`)을 쓸 수 없으면 HEAD로 대신하지 않고 `noBase`로 다시 묻는다.
- 적힌 근거는 이 변경과 함께 쓰인 글만이다. 기준보다 앞선 커밋과 전부터 있던 주석은 근거로 대지 않는다. 쓴 커밋, 지운 커밋, 기준 앞의 줄 가운데 모르는 것이 하나라도 있으면 "적힌 근거 없음"과 "그 밖에 적힌 것 없음"을 쓰지 않는다. 구문을 풀지 않은 파일에서 새 주석을 못 찾은 것도 모르는 것이다(`주석은 확인 못 함`). 말은 `frontend/src/lib/hunks.ts`의 `wordsOf`와 `askedWords`에서만 정한다. 근거의 글과 표시는 변경함의 목록에 넣지 않는다.
- 커밋의 읽음 표시는 옛 해시와 새 해시의 짝이고, 옮긴 행에는 그 파일의 토큰도 넣는다. 작업 트리의 표시, 기준과 섞지 않는다. 고른 커밋은 모두 코어로 보낸다. 이력에 함께 들지 않는 것이 있으면 코어가 거절한다.
- 읽은 글의 사본은 `internal/readmarks/texts.go`에서만 쓰고 읽고 지운다. 코어가 스스로 읽은 글만 남기고 `chat.Secret`에 걸리는 이름은 남기지 않는다. 이 앱이 만든 꼴의 이름만 지우고 링크를 따라가지 않는다. 사본이 없거나 쓰지 못해도 표시는 그대로다. 화면은 그 글에서 찾은 선언의 해시가 표시에 있고 표시의 기준이 지금 기준일 때만 쓴다. 되돌리기는 화면이 `undo`로 알리고, 돌아온 표시는 코어에서 다시 읽는다.
- 언어 서버와 `cargo check`는 `internal/lsp/spawn.go`의 `spawnIn`에서만 띄우고, 그 함수가 신뢰(`internal/trust`)를 확인한다. 띄울 명령은 앱 설정에서만 정한다. 연 폴더의 프로그램을 실행하는 명령(`typescript-language-server`, `npx`, `bun` 따위)은 설정에 있어도 거절한다. 저장소가 고른 컴파일러는 `toolchain.go`에서 가려 쓰지 않는다.
- "cargo check 통과"는 컴파일러가 읽은 글이 지금 디스크의 글일 때만 말한다. 이 판단은 `internal/lsp/far.go`의 `note`와 `differs`에서만 하고, 읽기 시작한 때와 파일의 ctime을 견준다. 누가 썼는지를 맞히거나 mtime을 믿지 않는다. 검사 중에 쓰인 것 때문에 저절로 다시 도는 검사와 다시 읽기는 이어서 다섯 번까지다(`check.go`의 `maxOwn`). 멈춘 동안의 답은 통과가 아니다. 빌드가 도는 때는 `renew.go`의 `builds` 하나로 알고, rust-analyzer에 다시 읽고 짓게 하는 것은 `renew.go`에서만 한다.
- 화면에 "오류 없음"이라고 쓰지 않는다. 초록과 체크 표시도 쓰지 않는다. 오류의 말은 `frontend/src/lib/problems.ts`의 `verdict`에서만 정하고, 도구가 끝까지 본 것에만 "cargo check 통과"나 "ty가 알린 오류 0"을 쓴다. 모자랄 수 있는 답은 `provisional`과 까닭으로 낮추고, 사용처 수는 "사용처 3+"로 적는다. 찾은 것이 0이면 수를 적지 않는다.
- Claude Code는 `internal/chat/spawn.go`의 `spawn`에서만 띄우고, 그 함수가 읽기만 하게 하는 옵션과 환경을 모두 붙인다. 질문은 초기화 이벤트가 기대와 맞을 때만 보낸다. 대화로 넘기지 않는 파일의 목록은 `internal/chat/secret.go` 하나다. 앱 데이터 폴더도 거기서 통째로 닫는다.
- 까닭 묻기(`internal/chat/reasons.go`)는 대화와 다른 세션이다. 도구 없이 앱 데이터의 빈 폴더에서 뜨고, 나가는 글은 `sendable` 한 곳을 지난다. 사람이 ⌥⏎를 누른 때만, 지금 자리부터 아래로 파일 10개까지 묻는다. 안내를 본 표시가 설정에 없으면 코어가 거절한다. 안내는 ⌥⏎를 누른 그 행에서만 산다. AI는 번호만 고르고 보이는 근거는 코어가 가진 원문이다. 풀이를 인용 없이 보이지 않는다. 무엇이 남았는지를 화면이 기억하지 않는다. haiku로는 묻지 않는다. 지시문(`whySystem`)이나 자료의 꼴을 바꾸면 진짜 모델로 다시 재고, 그것은 구독을 쓰므로 사용자에게 묻는다.
- 폴더를 떠나는 길(폴더 바꾸기, 앱 닫기)은 `core.go`의 `letGo` 하나이고, 부품을 `atOnce`로 한꺼번에 끝낸 뒤 기다린다. 신뢰를 거둘 때는 기록을 먼저 지우고 한꺼번에 끝낸다. 끝내는 차례를 따로 적지 않는다(`guard_test.go`가 지킨다).
- 세션의 MCP 서버는 앱의 `reader` 하나, 도구는 `show`와 `lookup` 둘이다(`internal/chat/reader.go`). 이미 쓰는 표준 입출력으로만 오가고 포트를 열지 않는다(`guard_test.go`가 지킨다). 도구로 나가는 줄의 글은 `texts.read` 한 곳에서만 읽는다. 언어 서버의 답은 `internal/core/facts.go`가 자리, 이름, 상태의 부호로 바꿔 넘기고, 미리보기, 설명, 까닭의 글은 넘기지 않는다. AI의 질문은 떠 있는 언어 서버에만 간다(`lsp.RunningOnly`). 빈 답에 확정의 말을 붙이지 않는다. 리더 도구를 쓰는 법은 `instructions` 한 곳에 적는다(이은 대화에도 닿는다). 인용의 꼴, 언어, 비밀 파일의 말은 `question.go`의 `systemPrompt`에 있고 이은 대화에는 새로 가지 않는다.
- 어디로 이어지는지 알 수 없는 파일은 비밀 파일처럼 닫는다(`question.go`의 `secretFile`). AI의 `show`로 열린 파일도 신뢰한 폴더에서는 그 언어의 서버를 띄운다.
- AI가 고른 자리는 칠하기만 하고 선택으로 만들지 않는다. 저절로 여는 것은 적힌 조건에 모두 맞을 때만이다(`App.svelte`의 `undisturbed`). 글쇠의 자리는 열어도 되는 곳을 적고(`idle`), 코드를 덮거나 곁에 뜨는 것을 새로 만들면 `covered`에 더한다.
- 칠은 줄에, 고른 범위는 글자 뒤의 층에, 찾은 곳과 같은 이름은 글자에 그리고 서로의 상태를 보지 않는다. 질문에 붙는 선택은 사람이 고른 것, 또는 사람이 부른 이동이나 찾기가 가리킨 것이고, 뒤의 것은 보이는 동안만 붙는다. 누가 골랐는지는 `target.ts`의 `byHand`에서만 정하고, 사람 대신 고르는 dispatch에만 `userEvent: "select"`를 붙인다. 읽는 면은 글쇠의 자리로 정하고, 본문에 무엇을 열라고 하면 글쇠가 옆 면에 있지 않은 한 본문이 된다. 누른 것만으로는 바꾸지 않는다.
- 앱 코드에서 다른 프로그램을 띄우는 곳은 `gitlist`, `lsp/spawn.go`, `chat/spawn.go` 셋뿐이다. cgo는 창을 옮기는 `drag_darwin.go`에만 쓴다(`guard_test.go`가 지킨다).
- 웹뷰 안의 스크립트는 바인딩을 모두 부를 수 있다고 본다. 신뢰 켜기와 폴더 고르기는 코어가 웹뷰 밖의 시스템 창으로 묻고, `OpenRepo`는 사용자가 고른 폴더만 연다. 웹뷰가 부를 수 있는 바인딩의 목록은 `guard_test.go`의 `screenMay`다. 실행할 명령, 글꼴 파일, 최근 폴더를 바꾸는 바인딩은 만들지 않는다. 내용 보안 정책은 `internal/webpolicy`에만 적는다.
- 저장소의 글과 AI의 답은 DOM 노드로만 그린다. 산문은 `lib/cm/docRender.ts`의 `write`로, 이름·경로·한 줄 글·`title`은 `lib/paint.ts`의 `dotted`나 `signed`로 넣어 보이지 않는 문자를 드러낸다. 드러낼 문자의 목록과 예외는 `paint.ts`에만 둔다. 글을 자를 때는 먼저 찾고 나중에 자른다(`cutAt`). `innerHTML`류를 쓰지 않는다(`nohtml.test.ts`가 지킨다).
- 화면에서 저장소의 글 끝을 자를 때 `/[ \t]+$/` 같은 정규식을 쓰지 않는다. 긴 줄에서 화면이 멈춘다. `frontend/src/lib/trim.ts`를 쓴다.
- 언어 서버의 답은 후보다. 답에 든 경로는 `repo.Locate`로 확인한 것과 `internal/outside`를 지나는 것만 열고, 나머지는 어디인지만 보인다.
- `core.New`는 연 폴더의 디스크를 건드리지 않는다. 답하지 않는 디스크에서도 창은 떠야 한다. 스스로 여는 일은 사용자가 방금 고른 것을 밀어내지 않는다.
- `internal/`은 Wails를 import하지 않는다. 화면에서 Wails를 아는 곳은 `frontend/src/lib/bridge/wails.ts`뿐이다.
- 저장소가 지정한 명령을 실행하거나 저장소 밖을 읽을 수 있는 길을 막았다고 말하려면, 막지 않았을 때 실제로 일어나는 것을 먼저 보이는 시험(양성 대조)을 둔다.
- 코드 면의 글꼴, 줄 높이, 여백을 건드리면 `make typo`를 돌린다.

## 금지선

- 사용자 확인이 걸린 셸 명령(`rm`, `cp`, `mv`, `rsync`, `chmod`, `chown`, `curl`, `sudo`, `git push`)을 구현자는 쓰지 않고, 같은 효과를 다른 명령으로 내지도 않는다. 그 효과가 필요 없는 구성을 찾는다. 문서는 WebFetch로 읽는다.
- 임시 파일은 `.scratch/`에 실행마다 새 이름으로 두고 지우지 않는다.
- 저장소 밖에 파일을 만들지 않는다. 사용자 전역 설정을 고치지 않는다. 도구를 전역에 설치하지 않는다. 도구가 스스로 쓰는 캐시(Go 모듈·빌드 캐시, npm 캐시)는 예외다.

## 공개 저장소

이 저장소는 공개다. 커밋, 이슈, 문서, 시험 자료에 다음을 적지 않는다.

- 다른 프로젝트의 이름, 경로, 코드. 예시는 지어낸 값으로 쓴다.
- 사용자 이름이 든 로컬 경로, 계정 정보, 기기 이름.
