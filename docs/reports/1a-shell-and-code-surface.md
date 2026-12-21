# 보고: 1단계 가, 앱 뼈대와 코드 면 (#4)

지시서: `docs/briefs/1a-shell-and-code-surface.md`. 시험 결과물(스냅샷, 측정값, 로그)은 `.scratch/` 아래에 실행마다 새 폴더로 쌓였고 커밋 대상이 아니다.

## 요약

- 폴더를 열면 왼쪽 트리와 가운데 읽기 전용 코드 면이 뜬다. 열기는 폴더 고르기 창(⌘O), 명령줄 인자, 최근 연 폴더 세 길로 된다.
- 코드 면의 글자는 0단계 가의 "가장 가까운 변형"과 1배, 2배 모두 허용 오차 안에서 같다(시험 3). 들여쓰기 안내선을 켠 채 재면 잉크 농도만 벗어나는데, 안내선 선이 측정 상자에 섞여서다. 글자 모양 때문이 아니다(아래 근거).
- `.git/config`의 `core.fsmonitor`에 적은 명령은 git을 그냥 부르면 `git ls-files`만으로도 실행된다(양성 대조). 코어로 열고 목록을 얻으면 실행되지 않는다. `core.worktree`나 남의 저장소를 가리키는 `.git` 파일로 밖의 파일 이름을 목록에 넣는 길, 부분 복제의 원격 주소(`ext::`)로 명령을 실행시키는 길도 양성 대조와 함께 막았다(검토 1차). 연 저장소는 `.git`까지 해시가 그대로다.
- 목록은 git이 준 이름을 후보로만 쓰고, 연 폴더 안에 실제로 있다고 확인한 이름만 넣는다(검토 2차). git이 무엇을 내놓든 목록에 밖의 이름이 더해지지 않는다.
- 크기 목표는 모두 맞췄다. 파일 2만 개 저장소에서 트리 첫 화면까지 113~115ms(그중 확인 단계 51ms), 빠른 열기는 입력마다 최대 31~32ms, 1만 줄 파일 열기 25~27ms.
- 끝에서 끝 시험은 Wails 앱 대신 같은 Go 코어를 HTTP로 내주는 시험용 하네스에 붙여 화면 밖 WKWebView로 돌렸다. Wails 앱 창을 띄우면 포커스를 뺏기 때문이다(아래 "시험 4"). Wails 연결 자체는 사용자가 눈으로 확인할 절차를 남긴다.

## 만든 것의 구조

```
main.go, app.go          Wails를 아는 Go 코드 전부 (창 옵션, 메뉴, 바인딩 타입 App)
wails.json               이름을 적는 한 곳 (name, outputfilename, info.productName)
build/darwin/Info*.plist 번들 식별자 work.itda.code-reader (이름은 wails.json에서 채움)
internal/
  gitlist/   git을 부르는 유일한 패키지. ls-files 하나만 쓴다
  repo/      폴더 열기, 파일 목록, 파일 읽기(유일한 읽기 경로), 경로 가두기
  watch/     열린 파일의 디스크 변경 감시 (0.4초 간격 폴링)
  settings/  설정 JSON (타이포그래피 프로파일, 최근 연 폴더)
  fonts/     글꼴 찾기와 웹뷰에 내주기 (/__font/code)
  core/      화면이 부르는 모든 것. Wails를 모른다
frontend/src/
  lib/bridge/wails.ts   화면에서 Wails를 아는 유일한 모듈
  lib/bridge/http.ts    시험용 연결 (tools/harness)
  lib/bridge/fake.ts    단위 시험용 연결
  lib/cm/               CodeMirror 구성: 읽기 전용, 테마, 문서 주석 구분, 들여쓰기 안내선, 언어 늦게 싣기
  lib/fuzzy.ts, history.ts, profile.ts, tree.ts
  App.svelte, components/ (FileTree, CodeView, QuickOpen)
tools/
  harness/   Go 코어를 HTTP + SSE로 내주는 시험용 서버 (Wails 없이)
  webdrive/  화면 밖 WKWebView에서 페이지를 단계별로 조작하고 스냅샷을 찍는 Swift 도구
  typo/      글자 수치 회귀. 측정 함수는 spikes/0a-typography/measure_lib.py를 그대로 옮겼다
  e2e/, size/  끝에서 끝 시험, 크기 시험
```

Wails를 아는 자리는 Go 쪽 `main.go`와 `app.go`, 화면 쪽 `frontend/src/lib/bridge/wails.ts` 셋뿐이다. `internal/`은 Wails를 import하지 않는다. `app.go`의 메서드는 모두 `core`로 넘기는 한 줄이고, Wails 런타임을 쓰는 것은 폴더 고르기 창, 창 제목, 이벤트 내보내기 셋이다. v3로 옮길 때는 이 세 파일만 다시 쓰면 된다.

### 읽기 전용과 가두기

- **git**: `gitlist`만 git을 부른다. 명령은 `ls-files -z --cached --others --exclude-standard` 하나다. 뒤 조각의 blame, log, diff도 `gitlist.Command`(방어 옵션과 환경을 붙여 명령을 만든다)로 부르게 해 두었다. 방어는 세 겹이다.
  - **저장소를 직접 정해 준다.** 연 폴더에서 위로 올라가며 `.git`이 있는 가장 가까운 폴더를 찾고, `GIT_DIR=<그 폴더>/.git`, `GIT_WORK_TREE=<그 폴더>`로 git에 알려 준다. 환경의 `GIT_WORK_TREE`는 저장소 설정 `core.worktree`보다 우선하므로, git은 연 폴더가 든 작업 트리만 본다. `.git`이 파일이면 git이 스스로 만드는 두 꼴만 받는다: 연결된 작업 트리(`git worktree add`, 가리키는 관리 폴더의 `gitdir` 파일이 이 `.git` 파일을 되가리킨다)와 하위 모듈(`<상위>/.git/modules/<이름>`이고 `<상위>`가 이 작업 트리이거나 그 조상). 다른 꼴이면 git을 부르지 않고 폴더를 걷는다.
  - **네트워크를 닫는다.** `GIT_ALLOW_PROTOCOL=`(빈 값: 어떤 전송도 허용하지 않음)과 `GIT_NO_LAZY_FETCH=1`(부분 복제에서 없는 객체를 가져오지 않음). 둘 다 환경 변수라 저장소의 `protocol.<이름>.allow`보다 우선한다. 명령줄 `-c protocol.allow=never`로는 막히지 않았다(저장소의 `protocol.ext.allow=always`가 이긴다, git 2.54에서 확인).
  - **명령을 부르는 설정을 끈다.** 명령줄 `--no-pager --no-optional-locks -c core.fsmonitor=false -c core.hooksPath=/dev/null -c core.untrackedCache=false -c core.quotePath=false -c log.showSignature=false -c gc.auto=0 -c maintenance.auto=false -c submodule.recurse=false`. 명령줄 `-c`는 같은 이름의 저장소 설정보다 우선한다. 뒤 넷은 `ls-files`와 상관없고, 뒤 조각의 읽기 명령이 서명 확인 프로그램을 부르거나 저장소에 쓰지 않게 미리 둔 것이다.
  - 물려받은 환경에서 `GIT_*` 변수를 모두 지운 뒤 위 둘과 `GIT_OPTIONAL_LOCKS=0`, `GIT_TERMINAL_PROMPT=0`, `GIT_NO_REPLACE_OBJECTS=1`, `GIT_PAGER=cat`, `LC_ALL=C`를 준다.
  - 목록에 든 이름 중 절대 경로이거나 빈, `.`, `..` 조각이 든 것은 버린다(만든 색인에는 어떤 이름이든 들 수 있다).
  - 이 방어는 git이 명령을 실행하거나 네트워크로 나가지 않게 하는 것이고, 목록이 저장소 안의 이름만 담는다는 약속은 아래 "파일 목록"의 확인 단계가 지킨다. 뒤 조각의 객체 읽기가 이 방어를 쓴다.
- **파일 읽기**: `repo.Read` 한 함수만 내용을 돌려준다. 빈 이름, 절대 경로, `..` 조각, NUL을 먼저 거부하고, 실제 열기는 Go의 `os.Root`로 한다. `os.Root`는 루트 안에 머무는 링크만 따라가고(링크의 링크 포함) 밖으로 나가는 이름은 거부하며, 검사와 열기 사이의 경합도 없다. FIFO에서 멈추지 않게 `O_NONBLOCK`으로 열고 보통 파일이 아니면 "보통 파일 아님"으로 돌려준다.
- **파일 종류**: 4 MiB를 넘으면 `tooLarge`(크기만), 앞 8000바이트에 NUL이 있으면 `binary`(git과 같은 기준), UTF-8이 아니면 깨진 바이트마다 U+FFFD로 바꾸고 개수를 알린다. 없는 파일은 오류가 아니라 `missing`이다. CRLF는 내용을 바꾸지 않고 줄 끝 종류를 알린다.
- **파일 목록**: git이 준 이름은 후보다. 코어는 후보마다 연 폴더 안에 실제로 있는지 확인하고(`repo.confirm`), 있는 이름만 목록에 넣는다. 기준은 `repo.Read`와 같다: `CleanRel`이 받아야 하고(정리해서 달라지는 이름도 버린다), 지나는 폴더는 링크까지 모두 `os.Root` 안으로 풀려야 하며, 마지막 조각은 따라가지 않고 그 이름의 항목(링크면 링크 자체)이 있으면 된다. 링크가 밖을 가리키면 이름은 남고 읽기는 `repo.Read`가 거부한다. 폴더마다 `os.Root.OpenRoot`(밖으로 풀리는 폴더는 거부한다)로 한 번 열어 이름 목록을 읽고 닫으며, 그 목록에 없는 이름만 `os.Root.Lstat`으로 한 번 더 본다(git이 NFC로, 디스크가 NFD로 적은 한글 이름이 여기서 맞는다). 그래서 `.git`이 남의 저장소를 가리키는 링크이든, 색인을 손으로 만들었든, git이 내놓은 밖의 이름은 목록에 들지 못한다. 추적 중인데 디스크에서 지운 파일도 목록에서 빠진다(지워진 파일은 3단계 변경함이 git에서 따로 얻는다). 열어 둔 파일이 지워지면 전처럼 "디스크에 없음" 화면이 된다. 확인한 이름이 하나도 없으면 폴더를 걷는다.
  git 작업 트리가 아니거나, git이 빈 목록을 주면(빈 저장소, 또는 무시된 폴더를 따로 연 경우) 폴더를 걷는다. 걷기는 실제 항목만 내고, `.git`이라는 이름의 파일이나 링크는 내지 않는다. 걷기는 점으로 시작하는 폴더를 건너뛰고 폴더 링크 안으로 들어가지 않는다. "빈 목록이면 걷기"는 지시서에 없던 규칙이다. 시험 중 `.scratch/` 아래(이 저장소가 무시하는 폴더)를 열었더니 트리가 비어서 더했다.

### 화면

- 코드 면은 `EditorState.readOnly` + `EditorView.editable(false)` + `tabindex=0`이다. 커서와 입력이 없고, 선택, ⌘C(Wails 편집 메뉴), ⌘A, 접기, ⌘F 찾기가 된다. 찾기 패널은 읽기 전용이라 바꾸기 칸이 나오지 않는다(시험에서 확인).
- 구문 강조: Rust와 Python은 번들에 넣고, 다른 언어는 `@codemirror/language-data`로 파일 이름에 맞춰 처음 쓸 때 따로 싣는다.
- 문서 주석: Rust `///`, `//!`, `/** */`, `/*! */`(`////`, `/***`, `/**/`은 제외)와 Python docstring(모듈, 클래스, 함수 몸체의 첫 문장인 문자열)에 `#9fb0f9`, 일반 주석에 `#7682b8`을 준다.
- 들여쓰기 안내선은 줄 요소의 배경으로 그려 노드와 폭을 더하지 않는다. 의존성 없이 직접 썼다.
- 키: ⌘P 빠른 열기, ⌘[ ⌘] 뒤로·앞으로, ⌘F 찾기, ⌘B 왼쪽 접기, ⌘1 트리로, ⌘O 폴더 열기. 트리는 ↑↓←→, Enter, Space, Home, End, PageUp/Down.
- 뒤로·앞으로는 파일과 읽던 줄(반 줄 넘게 보이는 맨 윗줄)을 기억한다.
- 빈 상태와 오류 상태: 저장소 없음(최근 연 폴더 목록), 파일 안 고름(단축키 안내), 바이너리, 너무 큼, 디스크에 없음, 보통 파일 아님, UTF-8 아님(코드 위 띠), 글꼴 대체(상태 표시줄 ⚠ + 알림), 설정 파일 깨짐(알림, 파일은 덮어쓰지 않음), 목록 실패.
- 창: 제목은 `저장소 이름 — 파일 경로`. 창 바탕색을 코드 면과 같은 `#292a35`로 두고 제목 막대를 투명하게 했으며 어두운 외관(DarkAqua)을 고정했다.
- 디스크 변경: Go가 0.4초마다 크기, 수정 시각, inode를 보고, 바뀌면 다시 읽어 내용 해시가 다를 때만 알린다. 화면은 다시 읽고 읽던 줄을 지킨다. 파일 목록은 창이 다시 앞에 올 때(`focus`, `visibilitychange`) 새로 얻는다.
- 실제로 쓰인 글꼴 이름은 상태 표시줄 오른쪽에 보인다. 이 기기에서는 PyCharm 번들의 `Droid Sans Mono Slashed`가 쓰였다.

## 명령과 준비

```sh
make dev [REPO=<폴더>]   # 창이 뜨는 개발 실행. 설정은 .scratch/data-dev
make build               # build/bin/code-reader.app
make test                # Go 코어 시험 + 화면 단위 시험. TMPDIR, 설정 폴더는 .scratch/test-<시각>/
make typo                # 글자 수치 회귀. 결과는 .scratch/typo/typo-<시각>/
```

보고서용으로 둘을 더 두었다: `make e2e`(시험 4), `make size`(시험 5).

준비:

- Go 1.26 이상, Node 와 npm, Xcode 명령줄 도구(`swiftc`), git.
- Wails CLI는 설치하지 않는다. `Makefile`이 `go run github.com/wailsapp/wails/v2/cmd/wails@v2.17.4`로 모듈 캐시에서 부른다. 버전은 `go.mod`의 Wails 버전과 같다.
- npm 의존성은 `make` 대상이 `frontend/package-lock.json`으로 `npm ci` 한다(캐시는 `.scratch/npm-cache`). `make build` 안에서는 Wails가 `npm install`을 부른다.
- `make typo`에는 `.scratch/venv`(pillow, numpy)가 필요하다. 만드는 법은 `spikes/0a-typography/README.md`의 준비 절과 같다.
- 글꼴은 PyCharm 앱 번들에서 찾는다. PyCharm이 없으면 설정 파일의 `typography.fontPath`에 글꼴 파일 경로를 적는다.

## 시험 결과

### 1. 코어 시험 (`go test ./...`)

모두 통과. 지어낸 자료만 쓰고, 임시 폴더는 `make test`가 `.scratch/` 아래로 돌린다.

| 묶음 | 확인한 것 |
|---|---|
| 경로 가두기 | `..`, `a/../b`, 절대 경로, NUL, 밖을 가리키는 절대·상대 링크, 링크의 링크, 밖 폴더 링크 안의 파일, 밖을 가리키는 끊긴 링크가 모두 `ErrRejected`. 안에 머무는 링크, 링크의 링크, 폴더 링크는 읽힌다 |
| 파일 종류 | 한도+1바이트(`tooLarge`), 꼭 한도(읽힘), 바이너리, Latin-1(깨진 바이트 2개 → U+FFFD 2개), 빈 파일, CRLF(내용 그대로, `crlf`), 섞인 줄 끝, 한글 파일 이름, 디스크에서 지운 추적 파일(목록에서 빠지고 읽으면 `missing`), FIFO(멈추지 않고 `notFile`) |
| 파일 목록 | 무시 규칙, 미추적 파일, 한글 파일·폴더 이름, 하위 폴더를 루트로 열기, 무시된 폴더를 따로 열기(걷기로 넘어감), git이 아닌 폴더(점 폴더 건너뜀, 폴더 링크는 항목으로만) |
| 바뀜 따라가기 | 덮어쓰기, 내용 없는 touch(알리지 않음), 이름 바꿔 덮어쓰기, 지우기, 다시 만들기, 멈춘 뒤 조용함. 모두 2초 안 |
| 설정 | `CODE_READER_DATA_DIR`, 기본값, 일부만 적힌 파일, 깨진 파일(기본값 + 오류, 덮어쓰지 않음), 최근 목록 10개와 순서 |
| 글꼴 | 찾는 순서(설정 → PyCharm → 시스템), JetBrains Toolbox 설치 위치, 내주기와 404 |
| 코어 | 명령줄 인자로 연 저장소, 목록, 읽기, 거부, 변경 이벤트 |

**적대적 저장소** (`internal/repo/adversarial_test.go`):

| 경로 | 양성 대조 (막지 않은 git) | 코어로 열고 목록 얻기 |
|---|---|---|
| `core.fsmonitor = "sh <스크립트>"` | `git ls-files -z --cached --others --exclude-standard` 한 번에 표시 파일에 1줄이 적힌다 | 세 번 불러도 0줄 |
| `core.hooksPath`의 `post-index-change` 훅 | `ls-files`로는 0번 (ls-files는 색인을 쓰지 않는다). 같은 훅이 바뀐 내용의 `git add`로는 실행되어 훅 자체는 살아 있음을 확인 | 0번 |
| `core.worktree = <다른 폴더>` | 밖 폴더의 `outside-secret.txt`가 목록에 나온다 | 목록은 `inside.rs`뿐 |
| `.git` 파일이 `gitdir: <남의 저장소>/.git` | 남의 저장소의 `other-secret.rs`가 목록에 나온다 | git을 부르지 않고 걷는다. 목록에 `mine.rs`, 남의 이름 없음 |
| `.git`이 남의 저장소 `.git`을 가리키는 심볼릭 링크 | 앱과 같은 방어 옵션과 환경(`gitlist.List`, `GIT_DIR`, `GIT_WORK_TREE` 포함)의 git이 남의 추적 파일 `keys.txt`, `secret/plan-2027.md`를 돌려준다 | 확인 단계가 버려 목록은 `README.md`, `mine.rs`(연 폴더에 실제로 있는 파일)뿐. `README.md`의 내용은 연 폴더의 것 |
| 부분 복제 + `remote.origin.url = ext::sh <스크립트>` + `protocol.ext.allow = always` (탐침: 객체를 읽는 `git cat-file -p HEAD:f.txt`) | 없는 객체를 가져오려고 스크립트가 실행되어 표시 파일에 1줄 | `gitlist.Command`로 만든 같은 탐침은 실패하고 0줄. `GIT_NO_LAZY_FETCH=1`, `GIT_ALLOW_PROTOCOL=` 중 하나만 남겨도 0줄. 같은 저장소의 코어 목록도 0줄 |

바르게 보이는지도 함께 본다: `core.worktree` 저장소의 하위 폴더를 따로 연 경우, `git worktree add`로 만든 작업 트리(`.git`이 파일)와 그 하위 폴더를 연 경우, 하위 모듈 폴더를 연 경우 모두 그 작업 트리의 파일만 git 목록으로 나온다(`TestFilesLinkedWorktree`, `TestFilesSubmodule`).

스크립트는 `sh <경로>` 꼴로 불려 실행 비트가 필요 없고, 훅 파일은 시험 안에서 `os.WriteFile`의 권한 인자로 만든다. 이 조각에서 다른 git 명령은 더하지 않았다.

**저장소 설정으로 명령을 실행시키거나 밖을 읽게 하는 길을 한 번 더 찾아본 결과** (git 2.54):

| 길 | 이 조각(ls-files)에서 | 막은 방법 / 남은 것 |
|---|---|---|
| `core.fsmonitor`, 훅(`core.hooksPath`) | 닿는다(fsmonitor) | 명령줄 `-c`로 끔 |
| 원격 전송(`ext::`, `ssh` + `core.sshCommand`, `credential.helper`, `http.*`), 부분 복제의 늦은 가져오기 | 닿지 않음 | `GIT_ALLOW_PROTOCOL=`, `GIT_NO_LAZY_FETCH=1`. 어떤 전송도 열리지 않으므로 그 뒤에 부르는 `core.sshCommand`, `credential.helper`도 닿지 않는다 |
| `core.worktree`, `.git` 파일의 `gitdir:` | 닿는다 | `GIT_DIR`, `GIT_WORK_TREE`를 직접 주고 `.git` 파일은 두 꼴만 받음 |
| `core.pager`, `pager.<명령>` | 닿지 않음 | `--no-pager`, `GIT_PAGER=cat` |
| `gc.auto`, `maintenance.auto`(자동 정리가 저장소에 씀) | 닿지 않음 | 명령줄 `-c`로 끔 |
| `diff.external`, `diff.<드라이버>.textconv`, `filter.<드라이버>.clean/smudge`, `gpg.program`, `log.showSignature` | 닿지 않음 | `log.showSignature`만 미리 끔. 나머지는 **막지 않았다**. diff, blame, log를 얹는 조각에서 `--no-ext-diff --no-textconv`를 붙이고 서명 표시를 쓰지 않아야 한다. 이름이 드라이버마다 달라 명령줄 `-c`로 모두 끌 수 없다 |
| `core.excludesFile`(밖의 파일을 읽어 무시 규칙으로 씀) | 닿는다 | **막지 않았다**. 내용이 화면에 나오지 않고 목록에서 이름이 빠질 뿐이다 |
| `objects/info/alternates`(남의 저장소 객체를 읽음) | 닿지 않음(ls-files는 객체를 읽지 않는다) | **막지 않았다**. 방어 환경을 붙인 `cat-file`로 alternates가 가리키는 남의 저장소의 내용이 읽히는 것을 확인했다. 객체를 화면에 보여 줄 조각에서 정해야 한다(정해야 할 것 참고) |
| `include.path`, `includeIf`(밖의 설정 파일을 읽음) | 닿는다 | 읽힌 설정도 위 방어를 그대로 받는다. 밖 파일의 내용이 화면에 나오지는 않는다 |
| `safe.directory` | | 남이 가진 저장소는 git이 거부하고, 그때는 폴더를 걷는다 |

**읽기 전용**: 표본 저장소(작업 트리가 더럽고, `core.untrackedCache=true`, `core.fsmonitor=true`)를 열고, 목록을 얻고, 모든 파일을 읽고 stat한 뒤, `.git`을 포함한 모든 항목의 경로, 종류, 권한, 크기, 내용 해시, 수정 시각을 묶은 해시가 전과 같다.

### 2. 화면 단위 시험 (`vitest`)

30개 모두 통과. (Go 쪽은 `internal/gitlist`에 `.git` 파일 판정과 이름 거르기 시험을 더했다.)

- 흐린 맞춤 순위: 파일 이름 우선, 정확한 파일 이름 > 폴더 일치, 단어 머리글자(`fmr` → `file_manager.rs`), 낙타 표기, 슬래시가 든 질의, 이어진 글자 우선, 길이로 동점 가르기, 한글, NFD로 저장된 한글 파일 이름, 대소문자·공백 무시, 불일치, 맞은 위치, 2만 개 예산.
- 뒤로·앞으로: 읽던 줄 기억, 새로 가면 앞 기록 버림, 같은 파일 다시 열기, 상한.
- 프로파일에서 CSS로: 0단계 가 값(`line-height: 23px`, smoothing `auto`, 합자 끔, `"CR Code", "Apple SD Gothic Neo", monospace`), 파일이 없을 때와 못 실었을 때의 Menlo 대체, 프로파일 변경.
- 그 밖에 트리 정렬과 펼침, 문서 주석 판별(Rust 접두어, Python docstring 자리), 들여쓰기 안내선 수준.

### 3. 글자 수치 회귀 (`make typo`)

실제 화면(빌드한 `frontend/dist`)을 실제 Go 코어(`tools/harness`)에 붙이고 `spikes/0a-typography`를 저장소로 열어 `sample.rs`를 띄웠다. 화면 밖 WKWebView에서 배율을 1배와 2배로 고정해(0단계 가와 같은 WebKit 시험용 SPI) 찍고, 0단계 가의 측정 함수로 쟀다. 열 0의 x와 첫 줄의 y는 페이지가 알려 준 값을 쓴다. 글꼴은 PyCharm 번들에서 찾은 Droid Sans Mono Slashed다.

판정 (들여쓰기 안내선을 투명하게 한 판):

| 배율 | 항목 | 0단계 가 | 코드 면 | 차이 | 허용 | 판정 |
|---|---|---|---|---|---|---|
| 1배 | 줄 간격 | 23.005 | 23.005 | 0 | ±0.05 | 통과 |
| 1배 | 칸 폭 | 9.603 | 9.604 | +0.001 | ±0.02 | 통과 |
| 1배 | 세로 획 폭 | 2.13 | 2.137 | +0.007 | ±0.1 | 통과 |
| 1배 | 잉크 농도 | 0.646 | 0.646 | 0 | ±0.03 | 통과 |
| 1배 | 한글 폭 | 14.0 | 14.0 | 0 | ±0.5 | 통과 |
| 1배 | (참고) 한글 농도 | 0.605 | 0.605 | | | |
| 2배 | 줄 간격 | 23.005 | 23.005 | 0 | ±0.05 | 통과 |
| 2배 | 칸 폭 | 9.603 | 9.603 | 0 | ±0.02 | 통과 |
| 2배 | 세로 획 폭 | 1.903 | 1.909 | +0.006 | ±0.1 | 통과 |
| 2배 | 잉크 농도 | 0.753 | 0.749 | −0.004 | ±0.03 | 통과 |
| 2배 | 한글 폭 | 13.75 | 13.875 | +0.125 | ±0.5 | 통과 |
| 2배 | (참고) 한글 농도 | 0.716 | 0.717 | | | |

들여쓰기 안내선을 켠 판(참고, 판정에 쓰지 않음): 줄 간격, 칸 폭, 획 폭, 한글 폭은 위와 같고, 잉크 농도만 1배 0.608(−0.038), 2배 0.692(−0.061)로 벗어난다.

근거: 같은 화면에서 안내선 색만 투명하게 바꾸면 1배 잉크 농도가 0.608에서 0.646으로 돌아와 0단계 가와 소수 셋째 자리까지 같다. 한글 농도는 안내선 유무와 관계없이 0.605로 같다(한글 줄은 들여쓰기가 거의 없다). 잉크 농도는 "줄마다 99분위로 나눈 잉크 중 0.05를 넘는 픽셀의 평균"이라, 1px 폭의 옅은 안내선 픽셀이 들어오면 평균이 내려간다. 글리프는 바뀌지 않았다. CodeMirror의 줄 높이와 여백은 글자 수치를 바꾸지 않았다(줄 간격 23.005, 칸 폭 9.603~9.604).

`spikes/`는 고치지 않았다. 측정 함수는 `tools/typo/measure_lib.py`로 옮겼다(함수 본문 그대로, 머리 주석만 더함). 기준값은 `tools/typo/baseline.json`에 0단계 가 측정 결과에서 옮겨 적었다.

### 4. 끝에서 끝

방법: `tools/harness`가 빌드한 화면과 실제 Go 코어(`internal/core`)를 HTTP + SSE로 내주고, `tools/webdrive`가 화면 밖 WKWebView에서 페이지를 조작한다. 사용자 화면에는 아무것도 뜨지 않고 앞 앱도 바뀌지 않는다(시험 중 맨 앞 앱이 터미널 그대로인 것을 확인). 키는 페이지 안에서 키보드 이벤트로, 입력은 입력칸 값과 `input` 이벤트로 보냈다.

Wails 앱을 숨긴 채 띄우는 길은 쓰지 않았다. Wails v2.17.4는 `StartHidden`이어도 실행하자마자 `[NSApp activateIgnoringOtherApps:YES]`를 불러(`internal/frontend/desktop/darwin/AppDelegate.m`) 포커스를 가져간다.

화면 밖 창은 그대로 두면 WebKit이 "보이지 않는 페이지"로 보고 `requestAnimationFrame`을 멈춘다(1초에 0번). CodeMirror가 rAF에 기대므로, 구동기는 창을 모든 화면 밖 좌표(−30000, −30000)에 둔 채 키 창으로 만들지 않고 창 목록에만 올린다(`orderFrontRegardless`, 프로세스 활성화 정책 `.prohibited`). 그러면 rAF가 돈다.

결과 (`make e2e`, 통과):

| 단계 | 결과 |
|---|---|
| 빈 상태에서 최근 연 폴더 누르기 → 트리 첫 화면 | 22ms. 목록 9개, 출처 git, 무시된 `target/`은 없고 미추적 `untracked.rs`는 있다 |
| 트리에서 `src` 펴고 `src/lib.rs` 누르기 | 제목 `repo — src/lib.rs`, 트리에 지금 파일 표시 |
| 120번 줄로 내린 뒤 트리에서 ↓, Enter | `src/main.rs`가 열린다 |
| ⌘P, `pyap` 입력, Enter | 결과 `py/app.py` 하나, 열린다 |
| ⌘[ 두 번 | `src/main.rs`, 그다음 `src/lib.rs`의 120번 줄 |
| ⌘] | `src/main.rs` |
| 디스크에서 `src/lib.rs` 첫 줄을 바꾼다 | 화면이 새 내용을 보이기까지 119ms(2초 목표). 읽던 줄 120 유지 |
| 바이너리 파일 | "바이너리 파일" 화면 |
| Latin-1 파일 | 대체 문자로 보이고 "UTF-8이 아닌 바이트 1개" 띠 |
| 디스크에 파일을 더하고 창 `focus` 이벤트 | 트리에 새 파일이 나온다 |
| ⌘F | 찾기 패널이 열리고 바꾸기 칸이 없다. 글은 "찾기"(입력칸), "다음", "이전", "모두 고르기", "대소문자 구분", "정규식", "단어 단위" |
| 편집 가능 여부 | `contentEditable=false`, 커서 색 투명 |

명령줄 인자로 여는 길은 `make typo`가 쓴다(하네스에 폴더를 인자로 준다). 글꼴 대체 상태는 하네스의 `-no-pycharm-font`로 따로 띄워 상태 표시줄 `⚠ Menlo (시스템)`와 알림을 확인했다.

### 5. 크기 (`make size`)

지어낸 저장소: 파일 20 001개(git에 커밋), 그중 `big.rs`가 1만 줄.

| 항목 | 목표 | 잰 값 |
|---|---|---|
| 열고 트리 첫 화면까지 (화면에서 연 순간부터 첫 행이 그려진 프레임까지, git 목록 포함) | 1초 | 70ms (검토 1차 뒤 61ms, 검토 2차 뒤 113~115ms) |
| 그중 확인 단계 (Go, 후보 20 001개) | | 51ms |
| 그동안 화면 주 스레드의 가장 긴 멈춤 | 멈추지 않을 것 | 16ms (검토 1차 뒤 17ms, 2차 뒤 13~17ms, 5ms 간격 타이머로 잼) |
| 빠른 열기, 입력마다 (`pkg07mod12item3` 15자, 입력부터 다음 프레임까지) | 50ms | 최대 33ms(뒤 28ms), 중앙값 14ms. 순위 계산만은 최대 22ms(뒤 21ms) |
| 1만 줄 파일 열기 (읽기부터 그려진 프레임까지) | 300ms | 27ms (뒤 26ms) |

빠른 열기는 처음에 첫 두 글자에서 51~53ms가 나왔다. 상위 50개에 넣을 때마다 통째로 정렬하던 것을 이진 삽입으로, 맞지 않는 글자의 점수 계산을 맞는 자리에서만 하도록 바꿔 맞췄다. 앞 질의를 늘리는 입력은 앞 결과 안에서만 다시 찾는다.

### 6. 빌드 (`make build`)

`build/bin/code-reader.app`(9.9 MB)이 만들어진다. `CFBundleIdentifier`는 `work.itda.code-reader`, 이름과 실행 파일 이름은 `wails.json`에서 온다. 링크 단계에서 "object file was built for newer macOS version (13.0) than being linked (11.0)" 경고가 나오지만 빌드는 끝난다. Wails가 최소 버전을 11로 넘기는 것으로 보인다.

## 의존성

Go (직접):

| 이름 | 버전 | 라이선스 | 까닭 |
|---|---|---|---|
| github.com/wailsapp/wails/v2 | v2.17.4 | MIT | 셸 (#3) |

Wails가 끌어오는 간접 의존성은 `go.sum`에 있다. 코어는 표준 라이브러리만 쓴다(감시는 폴링이라 fsnotify를 쓰지 않았다).

npm 실행 의존성:

| 이름 | 버전 | 라이선스 | 까닭 |
|---|---|---|---|
| svelte | 5.63.0 | MIT | 화면 |
| @codemirror/state, view | 6.7.6, 6.44.3 | MIT | 코드 면 |
| @codemirror/language | 6.13.1 | MIT | 구문 강조, 접기 |
| @codemirror/search | 6.7.3 | MIT | ⌘F |
| @codemirror/lang-rust, lang-python | 6.0.2, 6.2.1 | MIT | 먼저 맞출 두 언어 |
| @codemirror/language-data | 6.5.2 | MIT | 그 밖의 언어를 파일 이름으로 늦게 싣기. 언어마다 따로 덩어리로 나뉜다 |
| @lezer/highlight, @lezer/common | 1.2.5, 1.5.7 | MIT | 강조 태그, 구문 트리 타입. 위 패키지의 의존성을 직접 적어 둠 |

npm 개발 의존성: vite 8.4.4(MIT), @sveltejs/vite-plugin-svelte 7.3.3(MIT), typescript 6.0.2(Apache-2.0), vitest 5.1.2(MIT). 모두 지금 안정판이고 서로 맞물려 내릴 것이 없었다.

시험 도구: Python은 기존 `.scratch/venv`(pillow, numpy)만 쓴다. `tools/webdrive`는 시스템 Swift와 WebKit만 쓴다.

## 확인 못 한 것

- **Wails 앱 창으로 하는 끝에서 끝.** 창을 띄우면 포커스를 뺏어 금지선에 걸린다. 그래서 다음은 실제 앱에서 확인하지 못했다: Wails IPC로 부르는 바인딩, `file:changed` 이벤트가 Wails 런타임으로 오는지, 창 제목, 폴더 고르기 창, 편집 메뉴로 하는 ⌘C, 앱을 다시 앞에 올렸을 때 `focus` 이벤트, 개발 서버(vite)에서 글꼴 미들웨어가 vite보다 먼저 받는지, 어두운 제목 막대 모양. `make dev`도 같은 까닭으로 돌리지 않았다(`go vet -tags dev .`로 개발 빌드 태그의 컴파일만 확인). 바인딩은 `core`로 넘기는 한 줄짜리라 위험은 작지만, 아래 사용자 확인 절차에 넣었다.
- **배율.** 1배와 2배는 WebKit 시험용 SPI로 고정해 찍었다. 실제 모니터에 띄운 앱에서 같은지는 눈으로 보는 절차에서 확인된다. 앱 코드는 이 SPI를 쓰지 않는다(시험 도구만 쓴다).
- **2배에서 PyCharm과의 비교.** 0단계 가와 같이 2배 PyCharm 기준 화면이 없다. 이번 시험은 "0단계 가의 웹뷰 값과 같은가"만 본다.
- **아주 큰 저장소.** 2만 개까지 쟀다. 걷기 상한은 20만 개(넘으면 "잘림" 표시)다. 그 이상과 git 색인이 큰 저장소의 목록 시간은 재지 않았다.
- **언어 늦게 싣기.** 끝에서 끝 시험에서 연 것은 Rust, Python, 일반 글뿐이다. 다른 언어가 늦게 실리는 길은 빌드에서 언어마다 덩어리가 나뉘는 것까지만 확인했고, 언어별 강조 품질은 보지 않았다.

## 정해야 할 것

- **글자 수치 판정에서 안내선 처리.** 지금은 안내선을 투명하게 한 판으로 판정하고, 켠 판은 참고로 함께 낸다. 안내선 색(`#373847`)을 더 옅게 해도 측정 상자에 들어가는 한 농도는 내려간다. 이 방식으로 둘지 정해 달라.
- **git 객체를 읽는 조각의 범위(검토 1차에서 찾은 것).** `objects/info/alternates`는 저장소가 남의 저장소 객체를 제 것처럼 읽게 한다. 방어 환경으로도 막히지 않는다(네트워크가 아니라 디스크다). blame, log, diff를 얹을 때 alternates가 있는 저장소를 거부할지, 알리고 보여 줄지 정해야 한다. 같은 조각에서 `--no-ext-diff --no-textconv`를 붙여야 한다.
- **크기 한도.** 4 MiB로 정했다. CodeMirror는 더 큰 파일도 그리지만 IPC로 넘기는 JSON이 커진다. 값을 바꿀지.
- **빈 git 목록이면 걷기.** 무시된 폴더를 열면 걷기로 무시 규칙과 상관없이 보여 준다. 이 동작을 약속으로 삼을지.
- **앱 아이콘.** `build/appicon.png`는 Wails가 처음 빌드 때 만든 기본 아이콘(Wails 로고)이다. 이름(#11)과 함께 바꿀 것.
- **Wails의 최소 macOS 버전 경고.** 링크 경고가 실제 문제가 되는지, `Info.plist`의 `LSMinimumSystemVersion`(12.0으로 적음)과 맞출지.
- **고칠 것이 보인 문서.** `docs/PLAN.md` 4절 그림의 동반 패널, 개요는 1단계 가에 없다(지시서대로). 문서는 고치지 않았다.

## 사용자가 눈으로 확인하는 절차

저장소 루트에서:

```sh
make build
mkdir -p .scratch/data-manual && CODE_READER_DATA_DIR=$PWD/.scratch/data-manual build/bin/code-reader.app/Contents/MacOS/code-reader "$PWD"
```

볼 것:

1. 창 제목이 `code-reader`이고 제목 막대가 코드 면처럼 어둡다. 상태 표시줄 오른쪽에 `Droid Sans Mono Slashed`가 보인다(⚠가 붙으면 글꼴을 못 찾은 것).
2. 트리에서 `spikes/0a-typography/sample.rs`를 연다. PyCharm의 같은 파일과 같은 모니터에 나란히 놓고 글자, 줄 간격, 한글 위치를 본다. 창 제목이 `code-reader — spikes/0a-typography/sample.rs`로 바뀐다.
3. ⌘P로 `brief`를 쳐서 지시서를 열고, ⌘[ ⌘]로 오간다. 코드 일부를 끌어 고르고 ⌘C로 복사해 다른 앱에 붙인다. ⌘F로 찾는다.
4. 터미널에서 시험용 폴더를 만들고 ⌘O로 그 폴더를 연 뒤 `a.rs`를 연다.

   ```sh
   mkdir -p .scratch/manual-check && seq -f 'let x%g = 1;' 1 200 > .scratch/manual-check/a.rs
   ```

   가운데쯤으로 내린 다음 터미널에서 `echo '// added' >> .scratch/manual-check/a.rs`를 치면 2초 안에 화면이 바뀌고 읽던 줄이 그대로다. `touch .scratch/manual-check/b.rs` 뒤 앱으로 돌아오면 트리에 `b.rs`가 나온다.
5. ⌘O 폴더 고르기 창으로 다른 폴더를 열고, 앱을 다시 실행할 때 인자 없이 실행하면 빈 화면에 최근 연 폴더가 나온다.

## 작업 메모

- 처음 적대적 저장소를 셸에서 실험하던 중 `chmod`를 쓴 명령을 실행하려다 사용자 확인에 걸려 취소됐다. 그 뒤로는 `sh <경로>` 꼴과 Go 시험 안의 `os.WriteFile` 권한 인자로 실행 비트 없이 했다. 확인이 걸린 명령은 쓰지 않았다.
- 시험 도구의 셸 단계(`tools/webdrive`의 `sh`)로 한글을 파일에 적으면 NFD(자모 분리)로 적혔다. 화면은 바르게 갱신했지만 시험의 NFC 문자열 비교가 거짓이 되어 처음에 실패로 보였다. 비교를 NFC로 정규화했고, 같은 일이 실제 파일 이름에도 생길 수 있어 빠른 열기는 경로를 NFC로 바꿔 맞추고 원래 경로로 연다.
- 저장소 밖에 만든 파일은 없다. Go 모듈·빌드 캐시와 npm 캐시(`.scratch/npm-cache`, Wails가 부르는 `npm install`은 기본 캐시)만 도구가 스스로 썼다. Go 링커와 Wails 빌드의 임시 파일은 `make build`가 `TMPDIR`을 `.scratch/` 아래로 돌린다.
- `.gitignore`에 `build/bin/`, `frontend/dist/*`(`.gitkeep`은 남김, `main.go`가 이 폴더를 embed한다), `frontend/wailsjs/`, `frontend/package.json.md5`를 더했다.
- 커밋, 푸시, 이슈 쓰기는 하지 않았다.

## 검토 1차에서 고친 것

지시서: `docs/briefs/1a-review-1.md`.

1. **불안정한 시험.** `TestAdversarialHooks`의 양성 대조가 `git status`에 기대고 있었다. `git status`는 stat 갱신으로 기록할 것이 생길 때만 색인을 다시 쓰고, 그것은 파일 시각과 색인 시각에 달려 있다. 양성 대조를 바뀐 내용의 `git add`로 바꿨다. `git add`는 내용이 바뀐 항목을 늘 색인에 쓴다. `go test ./internal/repo -run TestAdversarial -count=50` 통과(50회). 다른 시험에서 시각에 기대는 곳을 찾아본 결과 감시 시험(`internal/watch`)이 2초 제한으로 바뀜을 기다리는 것뿐이고, 내용 해시로 판정하므로 같은 초 안의 쓰기에도 흔들리지 않는다. `go test ./internal/... -count=20` 통과, `-race`도 통과.
2. **`core.worktree`로 밖의 이름이 목록에 드는 것.** `gitlist`가 저장소를 직접 찾아 `GIT_DIR`, `GIT_WORK_TREE`로 알려 준다. 찾다가 같은 종류의 길을 하나 더 찾았다: `.git`을 파일로 두고 `gitdir: <남의 저장소>`라고 적으면 git은 남의 저장소 파일 이름을 목록으로 준다. `.git` 파일은 연결된 작업 트리와 하위 모듈 꼴만 받고, 아니면 걷는다. 목록에서 밖을 가리키는 꼴의 이름도 버린다. 시험은 양성 대조와 함께 `TestAdversarialWorktreeConfig`, `TestAdversarialGitdirFile`, 바르게 보이는지는 `TestFilesLinkedWorktree`, `TestFilesSubmodule`, `internal/gitlist`의 단위 시험.
3. **네트워크와 그 길의 명령 실행.** 환경에 `GIT_ALLOW_PROTOCOL=`, `GIT_NO_LAZY_FETCH=1`을 더했다. 명령줄 `-c protocol.allow=never`는 저장소의 `protocol.ext.allow=always`에 져서 쓰지 않았다(실험으로 확인). 시험 `TestAdversarialLazyFetch`는 객체를 읽는 `cat-file`을 탐침으로, 막지 않으면 실행되고 `gitlist.Command`로 만들면 실행되지 않으며, 두 변수 중 하나만 있어도 실행되지 않음을 보인다. 앱의 git 명령은 여전히 `ls-files` 하나다. 더 찾아본 길과 못 막은 것(`alternates`, `diff.external`/textconv/filter, `core.excludesFile`)은 시험 1의 두 번째 표에 적었다.
4. **찾기 패널의 글.** `next` "다음", `previous` "이전", `all` "모두 고르기", `match case` "대소문자 구분", `regexp` "정규식", `by word` "단어 단위"(입력칸 "찾기", 닫기 단추의 이름 "닫기"는 전과 같다). `all`은 찾은 곳을 모두 고르는 단추라 "모두 고르기"로 했다. 끝에서 끝 시험이 패널의 단추와 표시 글을 읽어 확인하고, 스냅샷으로도 봤다.

다시 돌린 것: `make test`(Go 6묶음, vitest 30개), `make typo` PASS(수치는 시험 3 표와 같다), `make e2e` PASS, `make size`(시험 5 표의 "뒤" 값), `make build`.

## 검토 2차에서 고친 것

지시서: `docs/briefs/1a-review-2.md`. 저장소 밖 이름이 목록에 드는 길(`core.worktree`, `gitdir:` 파일, `.git` 링크)을 하나씩 막지 않고, 목록에 넣는 기준을 바꿨다.

1. **있는 이름만 목록에 넣는다.** `repo.Files`가 git의 이름을 `repo.confirm`에 통과시킨다(위 "파일 목록"). 걷는 쪽은 원래 실제 항목만 내고, `.git` 파일·링크를 내지 않게 했다. 목록 결과에 후보 수, 버린 수, 확인에 든 시간(`candidates`, `dropped`, `confirmMs`)을 함께 담아 크기 시험이 읽는다.
2. **지워진 추적 파일.** 목록에서 빠진다. 기존 시험(`TestReadKinds`)을 "목록에 없고, 읽으면 `missing`"으로 바꿨다.
3. **gitlist의 방어**는 검토 1차 그대로 두었다. `.git` 링크를 따로 막지 않았다.

시험:

- `TestAdversarialGitLink`: 양성 대조로 `gitlist.List`(앱과 같은 방어 옵션과 환경)가 남의 이름 `keys.txt`, `secret/plan-2027.md`를 돌려주는 것을 보이고, 코어 목록에는 연 폴더의 `README.md`, `mine.rs`만 있음을 보인다.
- `TestConfirm`(git 없이): 없는 이름, `..`이 든 이름(안으로 떨어지는 `src/../a.rs`도), 절대 경로, 밖을 가리키는 폴더 링크 아래의 이름, 안에 머무는 폴더·파일 링크, 밖을 가리키는 파일 링크와 끊긴 링크(링크 자체는 남음), 한글 이름, NFD로 저장된 한글 파일을 NFC로 묻는 이름, `./a.rs`·`a.rs/`·`src//b.rs`·빈 이름·NUL을 섞어 넣고 남는 것과 순서가 기대와 같다. 남은 밖 링크는 `Read`가 거부함도 본다.
- `go test ./internal/... -count=10` 통과, `make test`(Go 6묶음, vitest 30개) 통과, `make e2e` PASS.
- `make size` 두 번: 트리 첫 화면 113ms, 114ms(목표 1초). 그중 확인 단계 50.9ms, 50.8ms. 처음에는 이름마다 `os.Root.Lstat`을 불러 확인에만 607ms가 들었다(트리 첫 화면 677ms). 폴더마다 한 번 열어 이름 목록을 읽는 방식으로 바꿔 51ms가 됐다. 폴더는 읽고 바로 닫아 폴더 수만큼 파일 기술자를 붙잡지 않는다.

남은 것: 확인과 읽기 사이에 파일이 바뀌는 것은 막지 않는다(읽기는 `os.Root`로 다시 가둔다). 마지막 조각이 밖을 가리키는 링크면 이름은 목록에 남는다. 그 이름은 연 폴더 안의 실제 항목이고, 내용은 읽기에서 거부된다.
