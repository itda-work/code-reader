# code-reader

에이전트가 쓴 코드를 사람이 읽는 읽기 전용 macOS 앱. AI는 설명하고 그림을 그릴 뿐 코드를 고치지 못한다.

상태: 1단계(읽는 면)를 만드는 중이다. 폴더를 열어 파일 트리와 읽기 전용 코드 면으로 읽을 수 있다. Rust와 Python 파일에서는 정의, 사용처, 구현, 개요, 심볼로 건너뛰고, 선언 줄 끝에 사용처 수와 추론된 타입이 붙는다. 스크롤하면 지금 줄을 감싼 선언 줄이 위에 남고, ⇧⌘F로 본문을 찾는다. ⌃⌥H로 호출 관계, ⌃H로 타입 관계, ⌃⌥M으로 모듈(파일과 폴더) 관계를 그림으로 펴고, 그림에서 코드로 갔다가 ⌘[ 로 되돌아온다. 대화는 아직 없다.

```sh
make build                                   # build/bin/code-reader.app
build/bin/code-reader.app/Contents/MacOS/code-reader <폴더>
make test                                    # 코어 시험과 화면 단위 시험
make typo                                    # 코드 면 글자 수치 회귀
```

Go, Node, Xcode 명령줄 도구가 필요하다. 코드 면의 글꼴은 이 기기의 PyCharm에 든 Droid Sans Mono Slashed를 찾아 쓰고, 없으면 시스템 고정폭 글꼴로 보인다.

정의와 사용처는 언어 서버가 찾는다. Rust는 rust-analyzer와 cargo, Python은 ty가 이 기기에 있어야 한다(`brew install rust-analyzer rust`, `uv tool install ty`). 언어 서버는 저장소의 빌드 스크립트를 실행할 수 있어서, 폴더마다 한 번 신뢰를 묻고 그 전에는 띄우지 않는다. 신뢰하지 않아도 읽기는 그대로 된다.

- 무엇을 왜 만드는지: [docs/PLAN.md](docs/PLAN.md)
- 열린 일과 정해야 할 것: [이슈](https://github.com/itda-work/code-reader/issues)

code-reader는 임시 이름이다.
