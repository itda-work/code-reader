# code-reader

에이전트가 쓴 코드를 사람이 읽는 읽기 전용 macOS 앱. AI는 설명하고 그림을 그릴 뿐 코드를 고치지 못한다.

상태: 읽는 면(1단계)과 변경 읽기(3단계 가)를 만들었고 사용자의 합격 판정을 기다린다.

- **읽기**: 폴더를 열어 파일 트리와 읽기 전용 코드 면으로 읽는다. Rust, Python, Go, TypeScript·JavaScript, Svelte에서 정의, 사용처, 구현, 개요, 심볼로 건너뛰고, 선언 줄 끝에 사용처 수와 추론된 타입과 마지막 작성자가 붙는다. 이름 위에 마우스를 올리면(F1) 타입과 설명이 보이고, 표준 라이브러리와 의존성의 원문도 읽기로 연다. 오류와 경고는 줄에 밑줄로, ⌘6으로 목록으로 보인다.
- **자리**: 탭, 옆 면(⌘\\), 최근 파일(⌘E), 줄로 가기(⌘L), 본문 찾기(⇧⌘F). 앱을 다시 켜면 보던 폴더와 자리가 열린다(설정 ⌘, 에서 끈다).
- **그림**: ⌃⌥H로 호출 관계, ⌃H로 타입 관계, ⌃⌥M으로 모듈 관계를 펴고, 그림에서 코드로 갔다가 ⌘[ 로 되돌아온다. 타입 그림은 Rust, Python, Go에, 모듈 그림은 Rust와 Python에만 있다.
- **대화와 변경**: 사용자의 Claude Code로 코드에 대해 묻고 답의 인용을 눌러 확인한다. 기준 커밋 뒤에 바뀐 것과 커밋이 바꾼 것을 선언 단위로 읽고 표시한다.

```sh
make build                                   # build/bin/code-reader.app
build/bin/code-reader.app/Contents/MacOS/code-reader <폴더>
make test                                    # 코어 시험과 화면 단위 시험
make typo                                    # 코드 면 글자 수치 회귀
```

Go, Node, Xcode 명령줄 도구가 필요하다. 코드 면의 글꼴은 이 기기의 PyCharm에 든 Droid Sans Mono Slashed를 찾아 쓰고, 없으면 시스템 고정폭 글꼴로 보인다.

정의와 사용처는 이 기기에 설치된 언어 서버가 찾는다. 앱은 설치하지 않는다. 없으면 상태 표시줄의 언어 이름을 눌러 무엇을 깔지 볼 수 있고, 읽기는 그대로 된다.

| 언어 | 필요한 것 | 설치 |
|---|---|---|
| Rust | rust-analyzer, cargo, rustc | `brew install rust-analyzer rust` |
| Python | ty | `uv tool install ty` |
| Go | gopls, go | `brew install go`, `go install golang.org/x/tools/gopls@latest` |
| TypeScript·JavaScript | tsc 7 이상(없으면 vtsls) | `brew install typescript` |
| Svelte | svelteserver, node | `brew install node`, `npm install -g svelte-language-server` |

언어 서버와 cargo는 저장소의 빌드 스크립트를 실행할 수 있어서, 폴더마다 한 번 신뢰를 묻고 그 전에는 띄우지 않는다. 신뢰한 Rust 폴더에서는 앱이 `cargo check`를 돌려 오류를 찾는다. 저장소에는 쓰지 않고 네트워크로 나가지 않으므로, `Cargo.lock`이나 의존성이 없으면 검사하지 못했다고 말한다.

- 무엇을 왜 만드는지: [docs/PLAN.md](docs/PLAN.md)
- 열린 일과 정해야 할 것: [이슈](https://github.com/itda-work/code-reader/issues)

code-reader는 임시 이름이다.
