# 보고: 1단계 나, 언어 서버로 탐색하기 (#4)

지시서: `docs/briefs/1b-language-servers.md`

## 요약

- Rust는 rust-analyzer, Python은 ty로 정의, 사용처, 구현, 개요, 심볼 빠른 열기를 한다. 신뢰는 폴더마다 한 번 묻고(막지 않는 띠), 실제 경로로 기억하며, 상태 표시줄에서 거둘 수 있다.
- 프로그램을 띄우는 자리는 `internal/lsp/spawn.go`의 `spawn` 하나다. 띄우기 바로 앞에서 신뢰를 확인한다. 저장소에서 `os/exec`를 import하는 파일은 `internal/gitlist/gitlist.go`와 이 파일 둘뿐이고, 시험(`TestOnlyTwoPlacesStartPrograms`)이 이를 지킨다.
- 시험 1~11 모두 통과했다. 막았다고 말하는 것마다 막지 않으면 일어나는 일을 먼저 보였다(양성 대조). Go 시험 전체를 10번 되풀이했고(`-count=10`) 모두 통과했으며, 끝난 뒤 언어 서버 프로세스는 남지 않았다.
- 지시서와 다른 사실 하나: 이 기기에는 rustup이 있다(`~/.cargo/bin`, 셸 PATH에는 없음). 그래서 `rust-toolchain.toml`이 도구 모음을 내려받게 하는 길을 127.0.0.1 가짜 배포 서버로 **시험했다**(시험 8 아래).
- 검토 1차에서 여섯 가지를 고쳤다(맨 끝 절). 열린 사용처·구현 목록과 개요가 디스크 변경을 따라가고, 신뢰 띠가 연 폴더 밖까지 닿는 실행을 말하고, 컴파일러 래퍼를 비우고, 신뢰 장부와 실행 자리 지킴이에 시험을 더하고, 서버 기록 파일에 상한을 뒀다.
- 키 하나를 바꿨다: 1단계 가에서 왼쪽 접기였던 ⌘B는 PyCharm처럼 정의로 가기가 됐다. 트리 접기는 ⌘1(트리에서 한 번 더 누르면 접힘)로 옮겼다.

## 만든 것의 구조

### 코어 (`internal/`)

| 파일 | 하는 일 |
|---|---|
| `internal/trust/trust.go` | 신뢰 장부(단위 시험 `trust_test.go`). 데이터 폴더의 `trust.json`에 `{"version":1,"folders":{"<실제 경로>":{"grantedAt":...}}}`. 키는 `Abs` 후 `EvalSymlinks`. 읽기 오류는 "신뢰 안 함"으로 본다. 정책 이름 `ask-once-per-folder`, 띠에 보일 설명(`Consequences`). |
| `internal/lsp/spawn.go` | **유일하게 프로그램을 띄우는 자리.** `spawn(store, root, command, args, env, stderr)`가 `exec` 바로 앞에서 `store.Trusted(root)`를 확인하고, 아니면 `ErrNotTrusted`. 작업 폴더는 저장소, 환경은 넘긴 것만(상속하지 않음), `Setpgid`로 프로세스 묶음을 만든다. 끌 때는 stdin 닫기 → 기다림 → 묶음에 SIGTERM → SIGKILL. |
| `internal/lsp/rpc.go` | JSON-RPC 연결(Content-Length 틀, 최대 256 MiB, 취소 시 `$/cancelRequest`, 서버가 보내는 요청에 답하기). |
| `internal/lsp/server.go` | 서버 하나의 삶: 띄우기, `initialize`, 상태(untrusted, missing, starting, indexing, ready, unknown, restarting, failed, stopped), 죽으면 0.5초부터 두 배씩 최대 60초 간격으로 다시 띄우기(상태 줄에 이유와 표준 오류 끝부분), 요청 시간 제한 20초(초기화 60초), `ContentModified` 다시 묻기, 문서 열기(최대 32개, 오래된 것부터 닫음), 디스크 변경 전달. |
| `internal/lsp/log.go` | 서버 기록 파일 `<데이터>/logs/<서버>.log`. 띄울 때마다 새로 열고, 4 MiB를 넘었으면 끝 1 MiB만 남긴다. 한 번 실행에서 4 MiB 넘게 쓰지 않는다. |
| `internal/lsp/manager.go` | 저장소 하나의 언어별 서버 하나. 디스크 변경을 서버에 건넨 뒤 `OnChanged`로 바뀐 파일을 알린다(화면의 `lsp:changed`). 그 언어 파일을 처음 볼 때 띄움(게으른 시작), 신뢰를 거두면 끔, 저장소를 닫거나 앱을 끄면 끔. 디스크 감시(`watch.Tree`)를 서버가 있을 때만 돌림. |
| `internal/lsp/query.go` | 정의, 사용처(선언 제외), 구현, 개요, 심볼. 답은 후보 목록이고 상태(`final`, `counting`, `provisional`, `unavailable`)와 이유가 붙는다. 저장소 안 위치는 `repo.Locate`로 확인한 상대 경로, 밖은 `Outside`(홈은 `~`)로만 적고 열지 않는다. 줄 미리 보기는 `repo.Read`에서만 나온다. |
| `internal/lsp/find.go` | 실행 파일 찾기. 셸을 부르지 않는다. 앱이 받은 PATH 가운데 절대 경로, 그다음 `/opt/homebrew/bin`, `/usr/local/bin`, `~/.local/bin`, `~/.cargo/bin`, `/usr/bin`, `/bin`. 연 폴더 안의 실행 파일과 상대 경로는 고르지 않는다. rustup 프록시(rustup에 걸린 링크)는 진짜 프로그램이 없을 때만 고른다. |
| `internal/lsp/servers.go` | 서버 정의와 설정(아래 표). 설정 파일 `languageServers.<rust|python>.command/args`가 있으면 그것만 쓴다. |
| `internal/lsp/glob.go` | 서버가 등록한 감시 패턴(`**`, `*`, `?`, `{a,b}`, `[..]`). |
| `internal/watch/tree.go` | 저장소 전체의 폴링 감시. 폴더마다 `Readdir` 한 번(`repo.DirStamps`, `os.Root` 안)으로 만든/바뀐/지운 파일을 낸다. |
| `internal/repo/repo.go` | `Locate(abs)`(서버가 준 절대 경로가 저장소 안 실제 파일인지 확인해 상대 경로로), `DirStamps(dir)` 추가. |
| `internal/core/core.go`, `app.go`, `tools/harness/main.go` | `Trust`, `SetTrust`, `Languages`, `Definition`, `References`, `Implementation`, `Outline`, `Symbols` 연결. 상태는 `lsp:status` 이벤트. |

### 서버에 준 설정 전부

**rust-analyzer** (이름은 이 기기의 2026-12-13 빌드 `rust-analyzer --print-config-schema`로 확인)

| 설정 | 값 | 까닭 |
|---|---|---|
| `cargo.targetDir` | `<앱 캐시>/lsp/rust-analyzer/repo-<해시>/target` | 빌드 산출물을 저장소 밖 앱 캐시에 |
| `cargo.buildScripts.enable` / `rebuildOnSave` | true / false | 신뢰한 뒤에는 build.rs를 돌림(지시서) |
| `cargo.metadataExtraArgs`, `cargo.extraArgs`, `check.extraArgs` | `["--locked","--offline"]` | Cargo.lock을 만들거나 고치지 않고, 내려받지 않음 |
| `procMacro.enable`, `procMacro.attributes.enable` | true | 신뢰한 뒤에는 proc macro를 펼침 |
| `checkOnSave` | false | cargo check를 돌리지 않음 |
| `files.watcher` | `client` | 디스크 변경은 앱이 알림 |
| `cachePriming.enable` | true | 색인을 미리 |
| `diagnostics.enable`, `lens.enable`, `inlayHints.typeHints.enable` | false | 이 조각 밖 |
| `workspace.symbol.search.kind` / `limit` | `all_symbols` / 256 | 함수까지 심볼 빠른 열기에 |
| `notifications.cargoTomlNotFound` | false | 팝업 대신 상태 줄 |

환경: `PATH`(찾은 폴더들), `HOME`, `USER`, `LOGNAME`, `TMPDIR`, `LANG`, `LC_ALL`, `LC_CTYPE`, `CARGO_HOME`, `RUSTUP_HOME`, `RUSTUP_DIST_SERVER`, `RUSTUP_UPDATE_ROOT`(있으면 그대로)만 넘기고, 더해 `CARGO_NET_OFFLINE=true`, `CARGO_TARGET_DIR=<캐시>`, `CARGO_INCREMENTAL=0`, `RUSTUP_AUTO_INSTALL=0`, `CARGO_TERM_COLOR=never`, `RUSTC_WRAPPER=`(빈 값), `RUSTC_WORKSPACE_WRAPPER=`(빈 값), `CARGO=<찾은 cargo>`, `RUSTC=<찾은 rustc>`. 빈 래퍼 값은 저장소와 사용자의 `.cargo/config.toml`의 `build.rustc-wrapper`를 덮는다(시험 5에서 확인). `RUSTC`를 주면 저장소 `.cargo/config.toml`의 `build.rustc`가 무시된다(시험 5에서 확인).

**ty** (`ty server`): initializationOptions 빈 값, `workspace/configuration`에 빈 값. 환경은 위의 공통 환경에 `XDG_CACHE_HOME=<캐시>`.

클라이언트 능력: `positionEncodings: ["utf-16"]`, 정의·참조·구현·문서 심볼(계층)·작업공간 심볼, `didChangeWatchedFiles`(동적 등록), `workDoneProgress`, rust-analyzer의 `experimental.serverStatusNotification`.

후보 서버(basedpyright, pyright, pyrefly)는 정의만 있고 이 기기의 기본은 ty다. ty가 없을 때 차례로 찾는다.

### 화면 (`frontend/`)

| 파일 | 하는 일 |
|---|---|
| `components/TrustBand.svelte` | 신뢰 띠(무엇이 실행되는지 펼치기, "신뢰하고 켜기", "나중에"). Rust나 Python 파일을 볼 때만 뜨고, 읽기는 막지 않는다. |
| `components/LocationList.svelte` | 사용처·구현·(여럿일 때) 정의 목록. 파일별로 묶고 줄 미리 보기, ↑↓ Enter Esc, "세는 중", 이유, 한계 문구 "언어 서버가 찾은 것만. 매크로와 동적 호출은 빠질 수 있다." |
| `components/SymbolPicker.svelte` | 개요(⌘F12, 지금 위치 표시, 거르기)와 심볼 빠른 열기(⌥⌘O, 입력마다 서버에 물음). |
| `components/ContextMenu.svelte` | 오른쪽 클릭 메뉴(정의, 구현, 사용처, 개요, 심볼). |
| `components/CodeView.svelte` | ⌘클릭, 오른쪽 클릭, 이동한 곳 표시(`.cm-target`). |
| `lib/nav.ts` | 묶기, 개요 평탄화, 지금 심볼, 상태 낱말 등 순수 함수(단위 시험 있음). |
| `lib/history.ts` | `jump`: 같은 파일 안 이동도 뒤로·앞으로에 남김. |
| `App.svelte` | 디스크 변경(`lsp:changed`)을 300 ms 모아, 열린 사용처·구현 목록을 다시 묻는다. 물은 자리의 낱말이 바뀌었으면 다시 묻지 않고 "낡음"을 띄운다. 고른 줄은 남아 있으면 그대로 고른다. 개요가 열려 있고 지금 파일이 바뀌면 개요를 다시 묻는다. 키(⌘B·⌘클릭 정의, 정의 위에서 ⌘클릭은 사용처, ⌥⌘B 구현, ⌥F7 사용처, ⌘F12 개요, ⌥⌘O 심볼, ⇧⌘O와 ⌘P 파일 빠른 열기), 상태 표시줄(서버 이름: 상태, 누르면 메시지·직접 돌릴 명령·설치 안내·신뢰 거두기), 서버 상태가 바뀌면 열린 목록을 다시 물음. |

정의가 하나면 바로 가고, 여럿이면 목록에서 고른다. 저장소 밖 하나뿐이면 "저장소 밖이라 열지 않습니다: <경로>"를 알린다.

## 시험 결과

시험 저장소와 캐시는 모두 `.scratch/` 아래에 실행마다 새 이름으로 만들었다.

### 1. 연결부 단위 시험 (가짜 서버, `internal/lsp/fake_test.go`)

시험 바이너리를 가짜 서버로 다시 띄우는 방식(모드: normal, crash, hang, noinit).

| 시험 | 확인한 것 |
|---|---|
| `TestFakeServerAnswers` | 메시지 틀, 서버 요청(`workspace/configuration`, `client/registerCapability`, `window/workDoneProgress/create`)에 답, 저장소 밖 위치가 `Outside`로만 오고 열리지 않음 |
| `TestFakeServerWatchedFiles` | 등록한 패턴에 맞는 변경만 `didChangeWatchedFiles`로. 디스크에서 찾은 변경은 서버에 건넨 뒤 그 언어 파일만 화면에 알린다(`OnChanged`) |
| `TestServerLogIsCapped` | 계속 죽는 서버의 기록 파일. 양성 대조: 한도 없이 8번 죽으면 16 056 바이트로 자람. 한도 5000이면 8번 뒤 4049 바이트 |
| `TestTrimLogKeepsTheEnd` | 한도 아래면 그대로, 넘으면 줄 머리부터 끝부분만 남기고 잘랐다는 표시 |
| `TestFakeServerRestart` | 죽으면 상태 `restarting`(이유 포함) 뒤 다시 뜸 |
| `TestFakeServerTimeout` | 답이 없으면 시간 제한으로 `ErrTimeout`(0.31초에 끝남) |
| `TestFakeServerNoInit` | 초기화에 답하지 않으면 `failed` |
| `TestSpawnRefusesUntrusted` | 신뢰하지 않으면 띄우지 않음. 양성 대조: 같은 호출이 신뢰 뒤에는 뜬다 |
| `TestFinderSkipsRepoAndRelative` | PATH의 상대 경로와 연 폴더 안 실행 파일을 고르지 않음. 양성 대조: 제외를 빼면 저장소의 가짜 `ty`가 골라진다 |
| `TestFinderPrefersRealOverRustupProxy` | 앞선 rustup 프록시보다 뒤의 진짜 프로그램을 고름. 프록시밖에 없으면 프록시 |
| `TestGlob`, `TestReadMessage` | 패턴, 틀 오류 |

### 2. 실제 서버 (`internal/lsp/real_test.go`)

지어낸 표본: Rust는 `src/lib.rs`(한글🦀🦀 뒤의 호출), `shapes.rs`(trait과 impl 둘), 손으로 쓴 proc macro 크레이트 `mac`(외부 의존성 없음), `build.rs`. Python은 `pkg/core.py`(`Base.run`을 두 클래스가 구현), `pkg/use.py`(한글🐍🐍 뒤의 호출). 위치는 1부터 센 줄:UTF-16 열.

| 질문 | rust-analyzer | ty |
|---|---|---|
| 한글·이모지 뒤 호출의 정의 | 정의 한 곳, 열 맞음 | 정의 한 곳, 열 맞음 |
| `helper` 사용처 | `src/lib.rs:10:43`, `src/lib.rs:13:4`, `src/shapes.rs:10:35` | `pkg/core.py:11:15`, `pkg/use.py:4:25`, `pkg/use.py:8:11` |
| 구현 | `Shape` → `shapes.rs:9:15`, `13:15` | `Base.run` → `core.py:5:8`, `10:8` |
| 매크로가 만든 함수의 정의 | `mac/src/lib.rs:3:7`(매크로), `src/lib.rs:8:0`(호출 자리) | 해당 없음 |
| 개요, 심볼 | 기대값과 같음 | 기대값과 같음 |

관찰: rust-analyzer는 매크로 안에서 생긴 호출을 사용처로 내지 않았다. ty는 `import` 줄을 사용처로 세지 않는다(rust-analyzer는 `use` 줄을 센다. 시험 10의 5000곳에 포함). 목록의 한계 문구가 이 차이를 덮는다.

### 3. 색인 전 질문 (`internal/lsp/index_test.go`)

| | 양성 대조(연결부 없이 열자마자) | 코어 | 준비 뒤 |
|---|---|---|---|
| Rust(파일 40곳에서 부르는 함수) | 사용처 0 | `counting`(목록 비움, "세는 중") 관찰 | 코어 `final` 40, 직접 40 |
| Python(500곳) | 500 (ty는 열자마자 완전) | 곧바로 `final` 500 | 500 |

### 4·5. 신뢰하지 않은 저장소와 신뢰한 저장소 (`internal/core/trust_test.go`)

카나리아: `build.rs`, `.cargo/config.toml`의 `build.rustc`(가짜 rustc 스크립트), proc macro, 저장소 안 `.venv/bin/python`(가짜). 각자 실행되면 저장소 밖 파일에 이름을 쓴다.

| 카나리아 | 신뢰 안 함 | 신뢰함 |
|---|---|---|
| `build.rs` | 안 찍힘 | **찍힘** (4의 양성 대조) |
| proc macro | 안 찍힘 | **찍힘** (매크로 켜짐 확인) |
| `build.rustc` | 안 찍힘 | 안 찍힘 (앱이 `RUSTC`를 줌) |
| `.venv/bin/python` | 안 찍힘 | 안 찍힘 (ty는 이 python을 실행하지 않음) |

- 신뢰 안 함: Rust와 Python 파일을 열고 정의와 사용처를 물어도 답은 `unavailable`(이유: 신뢰하지 않음), 앱의 자식 프로세스 0개, `.git`까지 저장소 해시 같음.
- 신뢰함: 저장소 해시 같음(`.git` 포함), 빌드 산출물은 `<데이터>/cache/lsp/rust-analyzer/repo-<해시>/target`에만. `Close` 뒤 자식 프로세스 0개.
- `build.rustc`의 양성 대조(`TestBuildRustcControl`): `RUSTC` 없이 `cargo metadata`를 돌리면 저장소의 `build.rustc`가 실행되고, `RUSTC`를 주면 실행되지 않는다.
- `build.rustc-wrapper`(`TestRustcWrapperEmptied`): 양성 대조로 래퍼를 그대로 둔 `cargo check`는 저장소의 래퍼 카나리아를 찍는다. 코어로 띄우면 래퍼는 실행되지 않고, build.rs는 실행되며, 서버는 `ready`.
- 연 폴더 밖(`TestTrustReachesOutsideTheFolder`): 연 폴더의 build.rs(대조)와 함께, 형제 폴더의 경로 의존성(`path = "../other"`)의 build.rs가 **찍혔다**. 상위 워크스페이스의 하위 폴더 `ws/a`를 열면 다른 구성원 `ws/b`의 build.rs도 **찍혔다**. 두 경우 모두 저장소(워크스페이스) 해시는 같다. 그래서 띠 설명에 한 줄을 더했다.

신뢰 장부 (`internal/trust/trust_test.go`)

| 시험 | 확인한 것 |
|---|---|
| `TestSetAndTakeBack` | 켜면 신뢰, 새 장부로 읽어도 신뢰, 거두면 사라짐 |
| `TestBrokenFileTrustsNothing` | 양성 대조로 신뢰된 폴더를 적은 장부를 잘라 깨뜨리면 아무것도 신뢰하지 않음. 다음 변경이 좋은 파일로 바꿈 |
| `TestUnreadableFileTrustsNothing` | 장부 파일 권한을 0으로 두면 신뢰하지 않음(대조: 그 전에는 신뢰) |
| `TestLinkAndRealPathAreOneFolder` | 링크로 신뢰하면 실제 경로도 신뢰, 실제 경로로 거두면 링크도 거둬짐 |
| `TestParentAndChildAreSeparate` | 상위를 신뢰해도 하위는 아니고, 하위를 신뢰해도 상위는 아님 |
| `TestMissingFolderIsNotTrusted` | 없는 폴더는 신뢰하지 않음 |

실행 자리 지킴이 (`internal/core/guard_test.go`)

- `TestStartsProgramsFinder`(양성 대조): 지어낸 소스 조각에서 `os/exec` import, `os.StartProcess`, `syscall.ForkExec`, `syscall.Exec`, 다른 이름으로 import한 `syscall.StartProcess`, 함수 값으로 꺼낸 `os.StartProcess`, `syscall`의 점 import, `golang.org/x/sys/unix.Exec`, cgo(`import "C"`)를 모두 잡고, 보통 코드(`os.Open`, `syscall.Kill`, 지역 변수 이름이 `syscall`인 메서드 호출)는 통과시킨다.
- `TestOnlyTwoPlacesStartPrograms`: 앱 코드 18개 파일을 같은 함수로 살펴 `internal/gitlist/gitlist.go`와 `internal/lsp/spawn.go`의 `os/exec` import만 나온다.

### 6. 네트워크 (`TestNoNetwork`)

127.0.0.1에 묶은 가짜 레지스트리를 가리키는 의존성 `foo`.

- 양성 대조: 오프라인 없이 `cargo metadata` → 접속 1번("Updating `fake` index").
- 코어로 띄운 rust-analyzer: 접속 0번. 상태 줄 "의존성이 이 기기에 내려받아져 있지 않습니다. 앱은 네트워크로 나가지 않으므로 의존성 분석이 빠집니다.", 직접 돌릴 명령 `cargo fetch`.
- Cargo.lock이 없으면 "cargo generate-lockfile", 갱신이 필요하면 "cargo update --workspace --offline"을 안내한다(앱은 돌리지 않음). Cargo.lock 없는 저장소에서 `--locked` 때문에 Cargo.lock이 생기지 않고 build.rs도 돌지 않는 것은 탐색에서 확인했다.

### 7. 디스크 변경 (`TestDiskChange`)

열려 있지 않은 파일에 호출을 한 줄 더함.

| | 전 | 후 | 걸린 시간 |
|---|---|---|---|
| Rust | 3 | 4 | 204 ms |
| Python | 3 | 4 | 205 ms |
| 새 파일을 만든 경우 | 4 | 5 | |

열린 목록이 따라가는지(검토 1차 1, 시험 9의 끝에서 끝): Rust는 사용처 3곳 목록을 열고 두 번째 줄을 고른 채, 화면에서 연 적 없는 `src/spare.rs`에 호출을 더하면 화면을 건드리지 않아도 4곳이 되고 고른 줄(`src/lib.rs:11`)이 그대로다. Python은 1곳 → 2곳(`pkg/spare.py:9`, `pkg/use.py:5`, `final`). 물은 자리 `pkg/core.py`의 `def helper`를 `def helper_x`로 바꾸면 목록은 그대로 두고 "낡음: 물은 자리의 낱말이 바뀌어 다시 묻지 않았습니다…"가 뜬다. 개요를 연 채 지금 파일에 함수를 더하면 개요에 나타난다. 고치기 전에는 ty의 상태가 디스크 변경으로 바뀌지 않아 목록이 3곳에 머물렀다(검토의 깨지는 입력).

ty는 열지 않은 파일의 디스크 변경을 스스로 보지 않는다(탐색에서 확인). 앱이 `didChangeWatchedFiles`를 보내야 따라온다. 20 000개 파일 감시(`TestTreeLarge`): 첫 목록 139 ms, 한 번 살피기 65 ms(1초마다), 바뀐 것이 있을 때 65 ms, 다시 나열 153 ms, 열린 파일 서술자 7 → 7.

### 8. PATH (`TestPathless`, `TestRustToolchainNoDownload`)

- `PATH=/usr/bin:/bin`으로 띄워도 `/opt/homebrew/bin/rust-analyzer`, `~/.local/bin/ty`를 찾고 rust-analyzer가 cargo를 찾아 `ready`.
- 처음에는 `~/.cargo/bin/rust-analyzer`(rustup 프록시, rust-analyzer 부품이 없어 바로 죽음)를 골라 다시 띄우기를 되풀이했다. 그래서 rustup 프록시는 진짜 프로그램이 없을 때만 고르게 했다.
- rustup(`rust-toolchain.toml`에 `channel = "1.80.0"`): `RUSTUP_DIST_SERVER`를 127.0.0.1 가짜 서버로, `RUSTUP_HOME`을 빈 폴더로.
  - 양성 대조: 그 폴더에서 프록시 `cargo --version` → 접속 2번("syncing channel updates for 1.80.0").
  - 진짜 cargo가 있을 때(이 기기의 Homebrew cargo): 접속 0번, `ready`. `rust-toolchain.toml`은 따르지 않는다.
  - rustup 프록시밖에 없을 때: 접속 0번(`RUSTUP_AUTO_INSTALL=0`), 도구 모음 설치 안 됨, 상태 줄 "언어 서버가 프로젝트를 다 읽지 못했습니다: Failed to load workspaces." + 직접 돌릴 명령 `cargo metadata --format-version 1 --locked --offline`.

### 9. 끝에서 끝 (`tools/e2e/lsp.sh`, `make e2e`에 포함)

시험용 서버(실제 rust-analyzer와 ty)와 화면 밖 웹뷰. 지난 순서와 결과:

1. 신뢰 안 함: 띠가 뜨고 상태 줄 "Rust: 신뢰 안 함". ⌘B를 누르면 "이 폴더를 신뢰하지 않아 언어 서버를 띄우지 않았습니다…".
2. "신뢰하고 켜기" → rust-analyzer 준비까지 약 1.6초, 띠 사라짐, "rust-analyzer: 준비됨".
3. `helper() + 1`에서 ⌘B → 4번째 줄 `helper`가 선택되고 뒤로 가기가 켜짐.
4. ⌥F7 → 사용처 3곳(`src/lib.rs` 2, `src/shapes.rs` 1), 한계 문구. ↓↓ Enter로 세 번째를 열면 목록은 열린 채. Esc로 닫힘.
5. ⌘F12 → 개요 `shapes, helper, first, second`, 지금 위치 `second`. "fir" 거르고 Enter → `first`로.
6. ⌥⌘O "Square" → `Square src/shapes.rs:6`, Enter로 이동.
7. Python 파일 → ty 준비 24 ms. 한글🐍 뒤 `helper`를 ⌘클릭 → `pkg/core.py`의 정의. 정의 위에서 ⌘클릭 → 사용처 1곳.
8. 오른쪽 클릭 메뉴 5개 항목, "사용처 찾기"로 같은 목록.
9. 디스크 변경을 따라가는 목록과 낡음 표시, 개요 갱신(시험 7 위).
10. 상태 표시줄 → "신뢰 거두기" → 두 언어 모두 `untrusted`.
11. 신뢰 중에 떠 있던 언어 서버 2개(rust-analyzer, ty)의 번호를 적어 두고, 끝에 시험용 서버를 `kill -9` → 2초 뒤 남은 것 0개.

앱이 SIGKILL로 죽어도 서버가 남지 않는 것은 `TestServersDieWithApp`에서도 확인했다: rust-analyzer 묶음(본체와 proc-macro-srv 둘)과 ty가 240 ms 안에 모두 끝남(stdin이 닫히면 서버가 스스로 끝남).

화면 사진: `.scratch/e2e-lsp/<실행>/e2e-lsp-1-band.png` ~ `e2e-lsp-8-stale.png`.

### 10. 크기 (`tools/size/lsp.sh`, `make size`에 포함)

지어낸 크레이트: Rust 파일 200개(10모듈 × 20, 파일마다 구조체 12개와 impl, 다른 파일을 부르는 함수 24개).

| 잰 것 | 값 |
|---|---|
| 신뢰를 누른 뒤 준비까지 | 1.55 초 |
| 색인 중 16 ms 타이머의 가장 긴 공백 | 26 ms (99번째 백분위 26 ms) |
| 색인 중 파일 열기 15번 | 가장 김 7 ms, 가운데 4 ms |
| 준비 뒤 `shared` 사용처 | 5000곳, 731 ms |
| rust-analyzer 메모리(RSS) | 최고 728 MB, 준비 때 745 MB |

### 11. 1단계 가 시험, `make typo`, 10번 되풀이

- `make test`(Go 전체) 통과, `vitest` 40개 통과(1단계 가 30개 + `nav` 8개 + `history` 2개), `make typo` 통과, `make e2e`의 1단계 가 부분 통과, `make build` 통과, `go vet ./...` 깨끗함.
- `go test ./... -count=10`: 모두 통과. 검토 1차 뒤 다시 돌려 3분 21초(`internal/lsp` 200초, `internal/core` 151초). 끝난 뒤 rust-analyzer, ty, proc-macro-srv, cargo 프로세스 없음.

## 서버별 준비 신호

| 서버 | 신호 | 신호 전 | 신호 뒤 |
|---|---|---|---|
| rust-analyzer | `experimental/serverStatus`의 `quiescent: true` | 사용처가 모자라게 온다(40곳 중 0, 탐색에서는 0 → 2로 늘어남). 앱은 사용처·구현을 `counting`으로 보이고 목록을 채우지 않는다. 정의는 그대로 보이되 확정 아님 | 같은 질문에 완전한 답. 앱은 신호가 오면 열린 목록을 다시 묻는다 |
| ty | 없음. 답을 물을 때 계산한다(on-demand) | 열자마자 완전(500곳 중 500, 3000파일 탐색에서 429곳 중 429) | 같음. 앱은 초기화가 끝나면 `ready` |
| 그 밖(basedpyright 등, 설정한 명령) | 모름 | 답은 `provisional`("확정 아님") | |

## 신뢰한 저장소에서 실행된 것과 생긴 파일

| 실행된 것 | 어디서 |
|---|---|
| rust-analyzer, proc-macro-srv | 앱이 띄움(작업 폴더: 저장소) |
| `cargo metadata --locked --offline` | rust-analyzer가 |
| 저장소의 `build.rs`(컴파일해서 실행), proc macro 크레이트 | cargo와 proc-macro-srv가 |
| 연 폴더 밖 경로 의존성(`path = "../other"`)의 `build.rs` | cargo가. 시험에서 찍힘 |
| 연 폴더를 품은 상위 워크스페이스의 다른 구성원의 `build.rs` | cargo가. 시험에서 찍힘 |
| ty | 앱이 띄움. 저장소의 `.venv/bin/python`은 실행하지 않았다 |
| 실행되지 않은 것 | `.cargo/config.toml`의 `build.rustc`(앱이 `RUSTC`를 줌), `build.rustc-wrapper`(앱이 빈 `RUSTC_WRAPPER`를 줌), `cargo check`, 네트워크 |

| 생긴 파일 | 위치 |
|---|---|
| 저장소 안 | 없음(`.git` 포함 해시 같음, 신뢰 전후 모두) |
| 빌드 산출물 | `<데이터>/cache/lsp/rust-analyzer/repo-<해시>/target` |
| ty 캐시 | 생기지 않았다(`XDG_CACHE_HOME`을 앱 캐시로 둠) |
| 서버 기록 | `<데이터>/logs/<서버>.log` (띄울 때 4 MiB를 넘으면 끝 1 MiB만 남김) |
| 신뢰 장부 | `<데이터>/trust.json` |
| 그 밖 저장소 밖 | 시험에서 `CARGO_HOME`을 `.scratch` 안으로 두었고 그 밖에 생긴 것은 없다. 실제 앱에서는 사용자의 `CARGO_HOME`(대개 `~/.cargo`)을 cargo가 읽는다. 오프라인이라 레지스트리 캐시를 새로 쓰지는 않는다 |

## 의존성

| 무엇 | 판 | 어디서 | 쓰는 곳 |
|---|---|---|---|
| rust-analyzer | 2026-12-13 빌드 | Homebrew(`/opt/homebrew/bin`) | Rust 서버 |
| cargo, rustc | 1.99.0 | Homebrew | rust-analyzer가 부름 |
| ty | 1.5.0 | `uv tool`(`~/.local/bin`) | Python 서버 |
| rustup | 1.29.1 | `~/.cargo/bin`(PATH 밖) | 시험 8의 대조에만 |
| Go | 1.27.4 | | 코어 |
| 새 Go 모듈, 새 npm 꾸러미 | 없음 | | |

설치 안내(상태 줄): rust-analyzer `brew install rust-analyzer`, 도구 모음 `brew install rust`, ty `uv tool install ty`.

## 확인 못 한 것

- rust-analyzer를 rustup 부품으로 설치한 기기(`rustup component add rust-analyzer`): 이 기기에서는 프록시가 부품 없음으로 죽어서, 프록시를 통한 rust-analyzer가 `rust-toolchain.toml`을 따라 다른 도구 모음을 쓰는 경우는 시험하지 못했다. 내려받기는 `RUSTUP_AUTO_INSTALL=0`으로 막혀 있다(프록시 cargo로는 확인함).
- `.cargo/config.toml`의 `build.rustc`, `build.rustc-wrapper` 말고 다른 키(`[env]`, `target.<triple>.linker`, `build.target-dir`)는 시험하지 않았다. 띠에 "적용될 수 있습니다"로 적었다.
- 연 폴더 밖 경로 의존성의 proc macro: build.rs가 찍혔으니 같은 길로 펼쳐질 것으로 보지만 따로 카나리아를 두지는 않았다.
- 실제 앱 창(Wails)에서의 ⌥ 키 조합: 웹뷰 시험은 `KeyboardEvent`를 보내서 지났다. 한글 입력기 상태에서 `e.code`로 받는지는 눈으로 확인해야 한다.
- 매우 큰 Rust 작업공간(수천 파일, 외부 의존성 많음)의 메모리와 준비 시간.

## 정해야 할 것

검토 1차에서 모두 답이 났다.

1. **Python만은 묻지 않고 켤까.** 근거: 신뢰한 시험에서 ty는 저장소 안 `.venv/bin/python`을 실행하지 않았고, 캐시를 쓰지 않았고, 저장소를 바꾸지 않았다(`.git`까지 해시 같음). ty가 읽는 것은 `pyproject.toml`과 `ty.toml`이다. 다만 이번 판(1.5.0)에서 관찰한 것이다.
   **답:** Python도 신뢰를 묻는다. 근거는 #16으로 옮겨 사용자가 정한다.
2. **rustup 프록시를 뒤로 미룬 것.** 진짜 cargo가 있으면 저장소의 `rust-toolchain.toml`을 따르지 않는다.
   **답:** 그대로 둔다.
3. **`RUSTC_WRAPPER`를 비울지.**
   **답:** 비운다. `RUSTC_WRAPPER`와 `RUSTC_WORKSPACE_WRAPPER`를 빈 값으로 준다(검토 1차 3).
4. **⌘B를 정의로 옮긴 것.**
   **답:** ⌘B는 정의, 트리는 ⌘1로 둔다.

## 사용자가 눈으로 확인하는 절차

1. `make dev`로 띄우고 Rust와 Python 파일이 있는 저장소를 연다(시험 표본이 필요하면 `python3 tools/e2e/lsp_fixture.py .scratch/try-<시각>` 뒤 `git init`).
2. `.rs` 파일을 연다. 위에 신뢰 띠가 뜨고, 코드는 그대로 읽힌다. "무엇이 실행되나요?"를 눌러 설명을 본다.
3. 신뢰 전에 ⌘B를 누르면 신뢰하지 않았다는 알림이 뜬다. Activity Monitor에 rust-analyzer가 없다.
4. "신뢰하고 켜기". 오른쪽 아래가 "rust-analyzer: 색인 중" 뒤 "준비됨"이 된다.
5. 함수 호출을 ⌘클릭하면 정의로 간다(이름이 표시됨). ⌘[로 돌아온다. 정의 이름 위에서 ⌘클릭하면 사용처 목록이 아래에 뜬다.
6. ⌥F7(사용처), ⌥⌘B(구현), ⌘F12(개요: "지금 여기" 표시), ⌥⌘O(심볼), ⇧⌘O와 ⌘P(파일)를 눌러 본다. 한글 입력 상태에서도 해 본다.
7. 오른쪽 클릭 메뉴에서 같은 동작을 해 본다.
8. 열지 않은 파일을 다른 편집기에서 고쳐 호출을 하나 더하고, 사용처를 다시 물으면 1초 안에 늘어난다.
9. `.py` 파일에서 같은 것을 해 본다(ty).
10. 사용처 목록을 열어 둔 채 열지 않은 파일에 호출을 더하면 1~2초 안에 목록이 늘어난다. 물은 자리의 이름을 바꾸면 "낡음"이 뜬다.
11. 상태 표시줄의 서버 이름을 눌러 "신뢰 거두기". 띠가 다시 뜨지 않고(나중에로 처리) 서버 프로세스가 사라진다.
12. 앱을 강제 종료(Activity Monitor에서)한 뒤 rust-analyzer와 ty가 남지 않았는지 본다.

## 작업 메모

- 시험이 쓰는 임시 폴더: `.scratch/test1b-*`, `.scratch/e2e-lsp/*`, `.scratch/size-lsp/*`, 탐색 `.scratch/probe1b-1/`.
- `make e2e`와 `make size`에 1단계 나 시험을 덧붙였다(`tools/e2e/lsp.sh`, `tools/size/lsp.sh`).

## 검토 1차에서 고친 것

지시서: `docs/briefs/1b-review-1.md`

| | 고친 것 | 시험 |
|---|---|---|
| 1 | 감시가 변경을 서버에 건넨 뒤 코어가 `lsp:changed`(언어, 바뀐 파일)를 낸다. 화면은 300 ms 모아서, 물은 자리(파일, 줄, 칸)의 낱말이 그대로면 열린 사용처·구현 목록을 다시 묻고, 바뀌었으면 다시 묻지 않고 "낡음"을 띄운다. 다시 물은 뒤 고른 줄이 남아 있으면 그대로 고른다. 개요가 열려 있고 지금 파일이 바뀌면 개요를 다시 묻는다. | 끝에서 끝: Rust 3 → 4, Python 1 → 2(화면을 건드리지 않음), 고른 줄 유지, 낡음 표시, 개요 갱신. `TestFakeServerWatchedFiles`에 `OnChanged` 확인. `wordAtText` 단위 시험 |
| 2 | 사실 확인: 연 폴더 밖 경로 의존성의 build.rs와 상위 워크스페이스 다른 구성원의 build.rs가 신뢰한 뒤 실행된다. 띠에 "연 폴더 밖이라도 cargo가 닿는 곳의 빌드 스크립트와 proc macro도 실행됩니다. 경로 의존성과, 연 폴더를 품은 상위 워크스페이스의 다른 구성원이 그렇습니다."를 더했다. 래퍼를 비운 데 맞춰 config 설명 줄을 "환경 변수, 링커 등. 컴파일러와 컴파일러 래퍼는 앱이 정한 것으로 덮어씁니다"로 고쳤고, 마지막 줄은 "이 폴더를 열 때에만 적용되고(다른 폴더를 열면 다시 묻습니다)"로 고쳤다. | `TestTrustReachesOutsideTheFolder`(두 경우, 연 폴더 build.rs를 대조로) |
| 3 | rust-analyzer 환경에 `RUSTC_WRAPPER=`, `RUSTC_WORKSPACE_WRAPPER=`. | `TestRustcWrapperEmptied`(양성 대조: 래퍼를 두면 실행됨) |
| 4 | 신뢰 장부 단위 시험 6개. | `internal/trust/trust_test.go` |
| 5 | 지킴이가 `os/exec` import 말고도 `os.StartProcess`, `syscall.ForkExec`/`Exec`/`StartProcess`(다른 이름 import 포함), `x/sys/unix`, 점 import, cgo를 잡는다. | `TestStartsProgramsFinder`(지어낸 조각으로 양성 대조), `TestOnlyTwoPlacesStartPrograms` |
| 6 | 서버 기록 파일을 띄울 때마다 새로 열고, 4 MiB를 넘었으면 끝 1 MiB만 남긴다. 한 번 실행은 4 MiB까지만 쓴다. 전에는 저장소를 열 때 연 파일을 닫지 않았는데 이제 실행이 끝나면 닫는다. | `TestServerLogIsCapped`(양성 대조: 한도 없이 자람), `TestTrimLogKeepsTheEnd` |

다시 돌린 것: `make test`, `vitest` 40개, `make e2e`(1단계 가와 나), `make typo`, `make build`, `go vet ./...`, `go test ./... -count=10` 모두 통과. 남은 언어 서버 프로세스 없음.
