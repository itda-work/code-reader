# 보고: 읽는 면에서 빠진 것들 (#4, #18, 조각 1 마)

지시서: `docs/briefs/1f-reading-gaps.md`. 앞 조각: `1d-reading-aids.md`, `1e-last-author.md`.

## 요약

- Go, TypeScript·JavaScript, Svelte에서도 정의와 사용처로 건너뛴다. 표준 라이브러리와 의존성의 원문을 읽기로 연다. 이름 위에 마우스를 올리면 타입과 설명이 나온다.
- 오류와 경고가 줄에 밑줄로, ⌘6으로 목록으로 보인다. Rust는 앱이 `cargo check`를 돌리고 다른 언어는 언어 서버에 묻는다. 어느 때에도 "오류 없음"이라고 말하지 않는다.
- 탭, 옆 면, 최근 파일, 줄로 가기, 글자 크기, 설정 화면, 이미지, 보던 자리 되살리기가 생겼다.
- 코어와 화면을 따로 만든 뒤 실제 언어 서버 다섯과 실제 cargo에 처음으로 이어 붙였다. 그때 드러난 것 가운데 고친 것은 "이어 붙이며 고친 것"에 있다.
- 실제 앱 창은 띄우지 않았다. 화면은 모두 화면 밖 WKWebView로 보았다. 합격(#4)은 사용자가 정한다. 절차는 끝에 있다.

## 구조

| 자리 | 하는 일 |
|---|---|
| `internal/lsp/servers.go`, `goenv.go`, `anchors.go` | 언어 다섯의 서버, 설정, 환경. 프로젝트마다 파일 하나를 열어 두어 답을 채우고, 채우지 못한 것은 까닭을 말한다 |
| `internal/lsp/hover.go` | 설명과 같은 이름. 서버마다 다른 꼴을 하나로 만들고 저장소와 홈의 경로를 가린다 |
| `internal/lsp/check.go`, `cargo.go`, `far.go`, `problems.go` | `cargo check`를 돌려 읽고, 폴더 밖과 빌드 스크립트의 입력이 바뀌는 것을 살피고, 다른 서버에는 오류를 묻는다 |
| `internal/lsp/toolchain.go` | 저장소가 고른 컴파일러를 알아본다. `cargo check`와 rust-analyzer가 같이 쓴다 |
| `internal/outside` | 라이브러리 폴더를 프로그램 없이 찾고, 답이 가리킨 원문만 읽는 문 |
| `internal/places`, `internal/repo/image.go` | 보던 자리, 이미지의 종류와 한도 |
| `frontend/src/lib/problems.ts` | 오류를 무엇이라 말하는지(`verdict`) |
| `frontend/src/lib/cm/hover.ts`, `names.ts`, `marks.ts` | 설명 상자, 같은 이름, 괄호 짝과 오류 표시 |
| `tabs.svelte.ts`, `place.ts`, `keys.ts`, `SidePane.svelte`, `SettingsSheet.svelte`, `ImageView.svelte`, `ProblemList.svelte` | 화면의 뼈대 |
| `tools/e2e/shell.sh` | 탭, 옆 면, 자리, 키의 화면 시험. 지어낸 답을 쓴다 |
| `tools/e2e/surface.sh` | 겹친 오류, 늦게 온 설명, 설정의 키, 무거운 이미지의 화면 시험 |
| `tools/e2e/library.sh` | 실제 언어 서버와 cargo를 화면까지 이은 시험. `make e2e`에 넣었다 |

## 정한 것

지시서에 없거나 만들면서 정한 것만 적는다.

- **모자랄 수 있는 사용처 수는 "사용처 3+"로 적는다.** 올리면 까닭이 나오고 누르면 목록이 열린다. 찾은 것이 0이면 아무 수도 적지 않는다. "0+"는 아무도 안 쓴다고 읽힌다. `.svelte`가 있는 폴더의 `.ts`가 늘 이렇다. 답에 까닭의 칸(`UseCount.reason`)을 더했다.
- **`const f = () => …`에도 수를 붙인다.** 이름 뒤에 `=>`나 `function`이 바로 있을 때만이다. `memo((p) => p)`처럼 싸인 것에는 붙이지 않는다. 이름 없는 함수(`map((n) => …)`)에는 수도 작성자도 붙이지 않는다.
- **먼 이동은 정의를 화면 위에서 여섯 줄 아래에 둔다.** 전에는 멀리 있는 자리면 같은 파일이어도 가운데로 왔다.
- **설명 상자의 링크는 라이브러리의 문을 열지 않는다.** 설명의 글은 주석을 쓴 사람이 만든다. 다른 답이 이미 연 파일이면 누를 수 있고, 아니면 어디인지만 보인다.
- **더 낮춘 답 둘.** `module.exports`로 내보낸 이름의 사용처, `go.work` 없이 서로 쓰는 Go 모듈의 사용처는 서버가 다 준 것처럼 답하지만 빠진 것이 있다. 확정이 아니라고 말한다.
- **`typescript-language-server`, `npx`, `npm`, `bun`, `deno task`, `uv run` 따위는 설정에 적혀 있어도 거절한다.** 연 폴더의 프로그램이나 적힌 명령을 실행한다. bun은 절대 경로를 주어도 폴더의 `bunfig.toml`에 적힌 것을 먼저 실행해서 모두 막는다. 설정에는 언어 서버의 절대 경로를 적는 것이 원칙이다.
- **저장소의 `rust-toolchain.toml`이 컴파일러의 자리를 직접 정하면**, (이스케이프한 키, 경로 한 줄짜리 `rust-toolchain` 포함) cargo나 rustc가 rustup의 대역일 때 rust-analyzer도 `cargo check`도 돌리지 않고 까닭을 말한다. 도는 중에 그 파일이 생기면 끈다. Homebrew의 rust는 그 파일을 따르지 않으므로 그대로 돈다.
- **신뢰를 거두면 서버가 끝나기를 기다리지 않고 라이브러리의 문을 먼저 닫는다.**
- **대화에 붙는 것**은 마지막으로 글쇠가 있던 면의 파일이다. 본문에 파일을 새로 열면 본문의 것이다.
- **언어 서버가 프로젝트를 다 읽지 못했으면**(상태 표시줄의 ⚠) 사용처는 모자랄 수 있는 답이다. 깨진 `Cargo.toml`에서 rust-analyzer는 준비됐다고 하면서 0곳을 준다.
- **git이 무시하는 소스도 언어 서버와 검사가 따라간다.** 생성된 코드가 바뀌면 답도 바뀐다. 폴더마다 항목 2,000개, 합쳐 5,000개까지다. 변경함은 전처럼 무시된 파일을 보지 않는다.
- **`cargo check`는 폴더 밖의 경로 의존성, 빌드 스크립트의 입력, 잠금 파일의 도장도 2초마다 본다.** 내용은 읽지 않고, 20,000개까지다. 바뀌면 "바뀌기 전 결과"라고 하고, 화면이 물을 때 다시 돈다.
- **폴더 전체의 답은 보지 못한 crate의 이름을 말한다.** `workspace.exclude`나 두 단계 아래의 crate가 그렇다.
- **찾지 못한 모듈**: import를 찾지 못한 것은 "설치 안 된 모듈"이 아니라 "찾지 못한 모듈"이라고 한다. 이름이 틀린 것일 수도 있다.
- **탭이 있는 파일의 자리는 본문 것이다.** 옆 면에서 굴린 자리가 본문의 자리를 덮지 않는다.
- **옆 면에는 오류를 표시하지 않는다.** 상태 표시줄은 "본문: 오류 1"처럼 어느 파일의 것인지 말한다.
- **보이지 않는 문자**(방향 바꿈, 폭 없는 문자)는 조판한 주석, 설명 상자, 대화의 답, 오류 글에서도 드러낸다. 복사하면 원래 글이다.
- **저장하지 못한 설정은 이번 실행에만 쓴다.** 되돌리지 않고 그렇게 말한다.

## 막은 것과 양성 대조

대조는 막지 않은 설정으로 같은 일을 시켜, 막은 일이 실제로 일어나는 것을 먼저 본 것이다.

| 막은 것 | 막지 않았을 때 | 시험 |
|---|---|---|
| 저장소의 `build.build-dir` 때문에 rust-analyzer가 저장소 안에 산출물을 만듦 | 저장소 안에 폴더가 생김 | `TestRustAnalyzerOutputStaysOut` |
| rustup만 있는 기기에서 `rust-toolchain.toml`의 `path`가 가리킨 rustc를 rust-analyzer가 실행 | 저장소의 rustc가 실행됨. 처음부터 있을 때와 도는 중에 생길 때 모두 | `TestRustAnalyzerToolchainFile` |
| 같은 두 가지를 `cargo check`에서. 이스케이프한 키와 경로 한 줄짜리 `rust-toolchain`도 | 같음 | `TestCheckOutputStaysOut`, `TestCheckToolchainFile`, `TestOwnToolchainForms` |
| 저장소의 cargo 설정이 고른 rustc, 래퍼 둘, runner, 별칭이 부르는 프로그램 | 저마다 실행됨. 저장소의 `cargo-check`와 자격 증명 도구는 막지 않아도 실행되지 않았다 | `TestCheckConfigOfRepository` |
| Go의 도구 모음과 모듈 내려받기, 사용자의 `-toolexec`, `GOCACHEPROG`, `gopackagesdriver`, `go.mod`와 `go.sum` 쓰기, 묶음 밖의 텔레메트리 프로세스 | 저마다 일어남 | `TestGoStaysInBounds` |
| 저장소의 tsserver와 플러그인(vtsls), content mapper(tsc), 타입 내려받기(둘 다) | 저마다 실행됨 | `TestTSRunsNothingOfTheRepository` |
| `typescript-language-server` | 저장소의 tsserver가 실행됨 | `TestTSLanguageServerRefused` |
| 설정에 적은 `bun x`, `bun run`, `deno task`, `uv run` | 저장소의 프로그램, 스크립트, 빌드 백엔드가 실행됨. `uv run`은 저장소에 `.venv`도 만듦 | `TestRunnersRunTheFolder` |
| 작은 이미지로 화면을 멈춤 | 131 KB짜리 JPEG에 22초, 64x64 PNG에 12초와 6.6 GB | `TestImageWork`, `TestImageTexts`, `surface.sh` |
| 라이브러리를 읽는 중에 신뢰를 거둠 | 늦게 온 원문이 화면에 남음 | `TestReadOutsideWhileTrustGoes`, `shell.sh` |
| 저장소의 `svelte.config.js`와 svelte 컴파일러 | `isTrusted: true`면 실행됨 | `TestTSRunsNothingOfTheRepository` |
| `extra-paths`, `replace`, 경로 의존성, tsconfig의 `paths`가 가리킨 폴더 밖의 파일 | 서버의 답이 그 파일을 가리키고, 그 파일은 읽힘 | `TestFolderLeadsOut`, `library.sh`의 `python` |
| 답이 가리킨 뒤 링크로 바꿔 놓은 파일 | 바꾸기 전에는 읽힘 | `TestReplacedAfterAdmit` |
| 라이브러리 원문이 대화, 감시, 사용처 수, 작성자에 들어감 | 화면의 가름을 하나씩 빼면 밖의 경로가 코어로 감 | `TestOutsideStaysOutside`, `shell.sh` |
| 돌지 못한 검사가 "통과"로 보임 | 컴파일러가 죽거나 잠금 파일이 없어도 오류는 0개로 옴 | `check_*_test.go`, `library.sh`의 `cargo`와 `nolock` |
| 파일이 열리기 전에 물어 개요가 비는 것 | 서버에 알리기 전에 둘째 물음이 나감 | `TestOpenIsToldBeforeAsking`, `TestSvelteNextFile` |

막지 못하는 것: cgo의 C 컴파일러와 저장소가 고른 링커는 돈다. 신뢰를 물을 때 그렇다고 적는다.

신뢰하기 전에는 어떤 서버도 cargo도 뜨지 않는다. 저장소의 파일은 앞뒤가 같다. 닫은 뒤 남은 프로세스가 없다. `library.sh`는 도는 내내 코어의 자식 프로세스를 모아 다른 언어의 서버가 뜨지 않는지도 본다.

## 이어 붙이며 고친 것

코어와 화면은 저마다의 시험을 통과했지만 이으니 어긋난 것들이다.

| 드러난 것 | 지금 |
|---|---|
| 둘째로 여는 `.svelte` 파일에 사용처 수, 작성자, 경로 표시가 나오지 않았다. 화면이 파일을 보였다고 알리면서 동시에 개요를 묻는데, 서버에 파일을 열었다고 알리기 전에 물음이 먼저 나갔다. svelteserver는 오류로 답하고 화면은 다시 묻지 않았다. 다른 서버는 디스크에서 읽어 드러나지 않았다 | 알릴 말을 고를 때부터 알릴 때까지 다른 물음이 기다린다 |
| `.svelte`가 있는 폴더의 `.ts`에 사용처 수가 하나도 없었다 | "사용처 2+" |
| 관계 그림이 까닭을 틀리게 말했다("색인이 끝났는지 알리지 않습니다") | 답에 든 까닭을 말한다 |
| `$state`, `$props`에서 물으면 이름이 비었다 | JavaScript와 Svelte에서는 `$`도 이름이다 |
| 라이브러리의 정의가 가운데로 왔다 | 위에서 여섯 줄 아래 |
| `map((n) => …)`의 줄에도 작성자가 붙었다 | 이름 없는 함수에는 붙지 않는다 |
| 라이브러리의 탭에서 파일 이름이 `__init__.…`로 잘렸다 | 라이브러리 이름이 먼저 줄어든다 |
| Go의 `type (…)` 안에서 선언 줄이 위에 남지 않았다 | 남는다 |
| 문구에 "은(는)", "이(가)"가 남아 있었다 | 이름에 맞는 조사를 쓴다 |

합치면서 하나로 줄인 것: `References`와 `ReferencesAny`, `openHash`와 `contentOf`, `ownToolchain`, 신뢰가 바뀔 때 변경함을 다시 훑는 규칙(`changes.svelte.ts`의 `trust`).

옛 약속을 지키던 화면 시험 둘을 새 약속으로 바꿨다. `relations.sh`는 표준 라이브러리의 노드가, `reading.sh`는 문서 주석의 `[Vec]`과 `Vec::new`의 엿보기가 열리지 않는 것을 지켰다. 이제 열리고, ⌘[ 로 처음 자리에 돌아오는 것을 본다.

## 돌린 확인

언어 서버: rust-analyzer(2026-12-13 판, rust 1.99.0), gopls 0.23.0(go 1.27.4), ty 1.5.0, tsc 7.1.2, vtsls 0.3.0, svelteserver 0.19.3. 뒤의 셋은 이 저장소의 임시 폴더에 받아 `CODE_READER_TEST_TSC`, `CODE_READER_TEST_VTSLS`, `CODE_READER_TEST_SVELTESERVER`로 가리켰다.

| 명령 | 결과 |
|---|---|
| `tools/e2e/library.sh` (cargo, rust, web, go, python, nolock) | 통과 |
| 같은 것을 TypeScript와 Svelte의 환경 변수 없이 | 통과. `LEFT OUT, no server: web (…)`이라고 말하고 건너뜀 |
| 있던 화면 시험 14개(run, lsp, titlebar, overlays, relations, modules, reading, author, lock, chat, changes, commits, shell, dev) | 모두 통과 |
| 그동안 뜬 언어 서버 | rust-analyzer와 ty뿐. gopls, tsc, vtsls, svelteserver는 0 |
| `go test ./...`와 `go test -tags dev ./internal/webpolicy` | 모두 통과. `internal/lsp` 154개는 다섯으로 나눠 돌렸다 |
| `go test -race ./internal/lsp` | 통과. 경합 없음 |
| `go vet ./...`, `go vet -tags dev ./...` | 통과 |
| `npx vitest run` | 34개 파일 460개 통과 |
| `svelte-check` | 새 오류 0. 전부터 있던 8개는 Node 형이 없어서다(`vite.config.ts`, `nohtml.test.ts`) |
| `tools/typo/run.sh` | 통과 |

`library.sh`가 화면에서 보는 것:

- 언어마다: 설명 상자(마우스와 F1), 상자의 링크로 가기, 라이브러리의 정의로 가서 띠와 이름을 보고 그 안에서 다시 설명·사용처·정의, 뒤로, 대화에 붙지 않음(화면과 코어 둘 다), 신뢰를 거두면 닫히고 다시 읽히지 않음.
- Rust: 같은 이름의 읽기와 쓰기. `cargo check` 통과, 검사에 들지 않은 파일, 오류 둘의 밑줄과 목록과 F2, 고치면 다시 검사, 잠금 파일이 없을 때의 말.
- Go: gopls의 오류. Python: `extra-paths`가 가리킨 파일은 어디인지만.
- TypeScript와 Svelte: "2+"와 까닭, 목록과 그림의 까닭, 룬의 정의, `.svelte` 마크업의 오류.

사진은 눈으로 보았다.

`library.sh`의 코어와 언어 서버는 실행마다 새 홈 폴더를 쓴다. 있던 스크립트(lsp, overlays, relations, modules, reading, author)는 글꼴을 찾으려고 진짜 홈을 그대로 쓴다. 전부터 그랬다.

## 확인 못 한 것과 한계

- **실제 앱 창.** 메뉴 막대의 ⌘W, 맥이 F1과 F2를 밝기로 쓰는 설정, 한글 입력 중의 ⌃J, 앱을 껐다 켜기.
- **큰 저장소.** 새 언어의 서버와 `cargo check`는 작은 표본으로만 보았다. 파일이 만 개를 넘는 TypeScript 저장소, 읽는 데 20초가 넘는 Go 저장소는 재지 않았다.
- **rustup만 있는 기기.** 가짜 `rustup` 폴더로 시험했다. 거절했을 때 상태 표시줄은 "없음"이라고 하고, 누르면 까닭과 설치할 것이 나온다.
- **답하지 않는 디스크.** 마지막 폴더가 끊긴 네트워크 드라이브에 있을 때는 코드에 지연을 끼워 흉내 냈다. 지금 연 폴더의 디스크가 죽으면 다른 폴더를 열 때 막힐 수 있다(코드로만 보았다).
- 8 MB 안에서 크게 풀리는 PNG는 화면을 1.7초까지 멈춘다. 막으려면 푸는 일을 화면 밖으로 옮겨야 한다.
- git이 무시하는 큰 폴더(항목 2,000개 초과)에서 바뀐 것은 모른다. `cargo check`가 읽은 `.rs`는 폴더의 크기와 상관없이 살핀다.
- 빌드 스크립트가 git이 무시하는 파일을 읽으면서 `rerun-if-changed`를 적지 않으면 cargo도 앱도 모른다.
- `uvx`, `node <상대 경로>`, `sh -c`로 감싼 명령은 설정에 적으면 막지 못한다.
- basedpyright, pyright, pyrefly로 라이브러리의 원문을 여는 것. git 의존성 크레이트와 내려받은 Python 꾸러미를 실제 서버로 여는 것.
- `.svelte`는 구문 강조가 없고 상태 표시줄에 "일반 글"로 나온다. 문법 꾸러미를 더하는 일은 하지 않았다.
- `.ts`에서 물은 사용처에는 `.svelte` 안의 것이 없다. 그렇다고 말한다. `.svelte`에서 물으면 둘 다 나온다.
- svelteserver는 tsconfig의 `include`가 뺀 파일의 사용처를 알리지 않고, 앱도 그것을 모른다.
- ty의 설정이 뺀 파일은 "ty가 알린 오류 0"으로 나온다. 빈 답만 오고 가를 신호가 없다.
- 크기와 수정 시각이 모두 같은 채 글만 바뀐 파일은 cargo도 앱도 알아채지 못한다.
- `cargo check`는 cargo 1.74 이상이 있어야 한다. 낮은 판으로는 돌려 보지 않았다.
- `typescript-language-server`를 다른 이름으로 다시 묶은 실행 파일은 알아보지 못한다.
- 라이브러리 이름이 길면 탭에서 잘린다. 파일 이름은 온전하고, 라이브러리 이름은 띠에 다 나온다.
- 관계 그림을 닫은 뒤 ⌘[ 로 되돌아가면 그림도 다시 열린다. 전부터의 규칙이다.
- 설명 상자의 글은 라이브러리의 문을 지나지 않는다. 언어 서버가 저장소 밖 파일의 주석이나 상수 값을 보내면 상자에 보인다. 신뢰를 물을 때 그렇다고 적는다.

## 언어 서버 설치

앱은 설치하지 않는다. 이미 있는 언어는 건너뛴다. 설치한 뒤에는 그 언어의 파일을 다시 연다.

| 언어 | 설치 | 확인 |
|---|---|---|
| Rust | `brew install rust-analyzer rust` | `rust-analyzer --version`, `cargo --version` |
| Python | `uv tool install ty` | `ty --version` |
| Go | `brew install go`, `go install golang.org/x/tools/gopls@latest` | `gopls version` (`~/go/bin`은 앱이 찾는다) |
| TypeScript·JavaScript | `brew install typescript` | `tsc --version`이 7 이상 |
| Svelte | `brew install node`, `npm install -g svelte-language-server` | `command -v svelteserver` |

앱이 찾지 못하면 설정 파일의 `languageServers.<이름>.command`에 자리를 적는다. 이름은 `rust`, `python`, `go`, `typescript`, `svelte`다. 설정 파일의 자리는 설정 화면(⌘,) 끝에 있다.

## 사용자가 눈으로 확인하는 절차

1. 위의 표에서 없는 서버를 설치하고 `make build`로 앱을 만들어 연다. 이 저장소를 고르고 신뢰한다. 신뢰를 묻는 창의 글이 읽을 만한지 본다.
2. `internal/lsp/query.go`를 연다. 함수 이름 위에 마우스를 0.3초 둔다. 타입과 설명이 나온다. 읽는 동안 거슬리지 않는지 본다. F1로도 연다(맥이 밝기로 쓰면 ⌃J).
3. `strings.`이나 `context.` 뒤의 이름에서 ⌘B를 누른다. "저장소 밖 · Go 표준 라이브러리" 띠와 함께 원문이 열린다. 그 안에서 다시 ⌘B, F1, ⌥F7을 눌러 본다. ⌘[ 로 돌아온다.
4. 라이브러리의 원문에서 ⌥⏎를 누른다. 대화에 붙이지 않는다고 말한다.
5. `frontend/src/lib/nav.ts`를 연다. 선언 끝에 "사용처 3+"처럼 나온다. 올려 까닭을 읽고, 눌러 목록을 연다.
6. `frontend/src/components/StatusBar.svelte`를 연다. 정의, 사용처, 설명이 되는지 본다. 구문 강조는 없다.
7. 이름 하나에 커서를 둔다. 같은 이름에 배경이 깔리고, 읽는 곳과 쓰는 곳의 색이 다르다. 상태 표시줄에 몇 곳인지 나온다.
8. 상태 표시줄의 오류 말을 읽고 ⌘6으로 목록을 연다. 다른 편집기로 일부러 틀리게 고쳐 저장하면 밑줄과 점이 생기고 F2로 간다. 되돌리면 사라진다. Rust 저장소가 있으면 거기서 "cargo check 통과"와 오류를 본다.
9. 정의를 몇 번 따라가 탭이 하나만 느는지 본다. 탭을 두 번 누르면 남는다. ⌘W를 되풀이해 눌러 창이 닫히지 않는지 본다.
10. ⌘\ 로 지금 파일을 옆에 두고, 본문에서 다른 파일을 읽는다. ⌥⌘클릭으로 정의를 옆에 연다.
11. ⌘E ⏎로 두 파일을 오간다. ⌘L에 `120`을 적어 간다.
12. ⌘+ 를 몇 번 누른다. 줄 번호와 코드가 어긋나지 않는지 본다. ⌃0으로 되돌린다.
13. png 파일을 연다. svg는 글로 나온다.
14. 상태 표시줄의 언어 이름을 눌러 신뢰를 거둔다. 열려 있던 라이브러리의 원문이 닫힌다. 다시 신뢰한다.
15. 앱을 끄고 다시 켠다. 같은 폴더, 탭, 줄이 열린다. 설정(⌘,)에서 끌 수 있다.

## 검토

