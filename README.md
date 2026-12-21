# code-reader

에이전트가 쓴 코드를 사람이 읽는 읽기 전용 macOS 앱. AI는 설명하고 그림을 그릴 뿐 코드를 고치지 못한다.

상태: 1단계(읽는 면)를 만드는 중이다. 폴더를 열어 파일 트리와 읽기 전용 코드 면으로 읽을 수 있다. 정의로 가기, 대화, 그림은 아직 없다.

```sh
make build                                   # build/bin/code-reader.app
build/bin/code-reader.app/Contents/MacOS/code-reader <폴더>
make test                                    # 코어 시험과 화면 단위 시험
make typo                                    # 코드 면 글자 수치 회귀
```

Go, Node, Xcode 명령줄 도구가 필요하다. 코드 면의 글꼴은 이 기기의 PyCharm에 든 Droid Sans Mono Slashed를 찾아 쓰고, 없으면 시스템 고정폭 글꼴로 보인다.

- 무엇을 왜 만드는지: [docs/PLAN.md](docs/PLAN.md)
- 열린 일과 정해야 할 것: [이슈](https://github.com/itda-work/code-reader/issues)

code-reader는 임시 이름이다.
