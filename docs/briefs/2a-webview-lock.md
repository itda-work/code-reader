# 지시서: 2단계 가, 웹뷰의 문 잠그기 (#5)

대화 패널보다 먼저 한다. 2단계부터 AI의 답(마크다운)이 저장소 코드와 같은 웹뷰에 그려진다. 그려진 글이 스크립트로 실행되더라도 저장소 신뢰를 켜지 못하게 하고, 애초에 실행되지 않게 한다. 먼저 읽을 것: `main.go`, `app.go`, `internal/core/core.go`의 `SetTrust`, `internal/trust/trust.go`, `internal/fonts`의 `Middleware`, `frontend/src/lib/bridge/wails.ts`, `tools/harness/main.go`, `tools/webdrive/drive.swift`, #5 댓글.

## 보장 변경

| 항목 | 내용 |
|---|---|
| 더하는 약속 | 저장소 신뢰는 사용자가 운영체제의 확인 창에서 눌러야만 켜진다. 웹뷰 안의 스크립트가 바인딩을 직접 불러도 켜지지 않는다. |
| 더하는 약속 | 앱 화면은 앱에 든 스크립트만 실행한다(내용 보안 정책). 인라인 스크립트, 이벤트 속성, `eval`, 밖에서 온 스크립트는 실행되지 않고, 화면이 앱 밖으로 요청을 보내지 않는다. |
| 바꾸는 약속 | 신뢰를 켜는 데 한 번 더 누른다(띠의 단추 → 확인 창). 거두기는 지금처럼 바로 된다. |
| 승인한 결정 | #5 댓글의 요구(신뢰 켜기는 사용자의 손짓에서만). 확인 창으로 한다는 것은 오케스트레이터 결정이고 사용자 승인 전이다. |
| 영향받는 쪽 | `App.SetTrust`와 `core.SetTrust`를 부르는 모든 곳(신뢰 띠, 상태 표시줄, harness, e2e 여덟 묶음, Go 시험), Wails가 넣는 스크립트(`/wails/ipc.js`, `/wails/runtime.js`), CodeMirror가 넣는 스타일, 글꼴, `make dev`. |
| 깨지는 입력 | 그려진 글에 든 `<img src=x onerror="window.go.main.App.SetTrust(true)">`. 지금은 이 글이 HTML로 들어가기만 하면 신뢰가 켜지고 저장소의 빌드 스크립트가 실행된다. |
| 사람의 부담과 대안 | 부담: 폴더마다 한 번 더 누른다. 대안: 화면에서 누른 손짓(`isTrusted`)만 확인하는 것. 스크립트가 바인딩을 직접 부르면 Go 쪽은 손짓이 있었는지 알 수 없어 막지 못한다. |

## 정해진 것

### 신뢰 확인

- 확인은 코어가 한다. `core.Options`에 확인 함수를 두고 `SetTrust(true)`가 그것을 부른다. 함수가 없으면 거절한다. 그래서 확인을 빠뜨린 껍데기는 신뢰를 켜지 못한다. 이미 신뢰한 폴더이면 묻지 않는다.
- 앱에서는 Wails의 `runtime.MessageDialog`(질문 창)로 묻는다. 폴더 경로와 무엇이 실행되고 읽히는지를 짧게 적는다. 단추는 "신뢰"와 "취소", 기본과 Esc는 "취소". 닫기, 오류, 모르는 답은 취소다.
- 창은 한 번에 하나. 떠 있는 동안 온 요청은 거절한다. 답을 기다리는 동안 다른 폴더를 열었으면 그 답은 버린다. 확인한 폴더와 켜는 폴더가 같은지 코어가 본다.
- 경로에 든 제어 문자와 방향 바꿈 문자는 걷고 보인다.
- 취소하면 띠는 그대로 있다. 오류로 보이지 않는다.
- harness는 확인 함수를 명령줄 옵션으로 정한다(예, 아니오, 물은 횟수 세기). 기본은 거절이다. e2e는 예를 명시한다.

### 내용 보안 정책

- 응답 머리글로 준다. `internal/`에 정책 글을 한 곳만 두고, 앱과 harness가 같은 미들웨어를 쓴다. 저장소 내용으로 정책이 바뀌는 길은 없다.
- 출발 꼴: `default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-src 'none'; object-src 'none'`. 필요 없는 허용은 빼고, 더한 것은 까닭을 적는다. `script-src`에 `'unsafe-inline'`과 `'unsafe-eval'`은 넣지 않는다. CodeMirror의 스타일이 `'unsafe-inline'` 없이 되면 뺀다.
- 화면이 다른 주소로 옮겨 가는 것(`location = …`, 링크, `window.open`)은 정책으로 막히지 않는다. Wails가 어떻게 하는지 소스로 확인하고 적는다. 막을 수 있으면 막고, 못 막으면 못 막는다고 적는다.
- 실제 앱은 `wails://` 주소로 싣는다. `'self'`가 http와 다르게 풀릴 수 있다. `tools/webdrive`에 같은 이름의 주소 처리기를 두어 앱과 같은 꼴로도 시험한다.
- `make dev`는 vite의 다시 싣기가 돌아야 한다. 개발 때만 푸는 것이 있으면 `dev` 빌드 태그로만 풀고, `make build` 결과에는 들지 않는 것을 시험한다.
- `innerHTML`, `outerHTML`, `insertAdjacentHTML`, `{@html}`, `document.write`가 `frontend/src`에 없다는 것을 소스 시험으로 지킨다. 시험이 지어낸 소스에서 하나씩 잡는 것을 먼저 보인다.

### 바인딩 훑기

- `app.go`가 내놓는 함수와 Wails 런타임이 화면에 내놓는 것(주소 열기, 클립보드 등)을 표로 만든다. 칸은 "스크립트가 부르면 무슨 일이 생기나, 지금 막는 것". 고치는 것은 신뢰뿐이고, 나머지는 보고서의 "정해야 할 것"에 적는다.

## 넣지 않는 것

대화 패널, Claude Code 실행, 마크다운 답 그리기, 리더 도구, 비밀 파일 기준.

## 시험

막았다고 말하는 것마다 막지 않으면 일어나는 것을 먼저 보인다(양성 대조).

1. **정책 없이는 켜진다.** 정책과 확인을 뺀 화면에 깨지는 입력을 `innerHTML`로 넣으면 신뢰가 켜진다. 정책만 넣으면 실행되지 않는다. 정책을 빼고 확인만 넣으면 실행은 되지만 신뢰는 꺼진 채이고 물은 횟수가 는다.
2. **정책의 종류마다.** 인라인 `<script>`, `onerror`, `javascript:` 링크, `eval`, `new Function`, 밖 주소의 스크립트·그림·fetch·iframe·form. 시험이 세운 서버에 온 요청 수로 센다. `http://`와 `wails://` 두 꼴에서.
3. **확인.** 예, 아니오, 닫기, 오류, 확인 함수 없음, 동시에 두 번, 묻는 동안 폴더 바뀜, 이미 신뢰함, 거두기는 묻지 않음. `-race`로도 돌린다.
4. **앱이 그대로 돈다.** 있던 e2e 묶음 모두와 `make typo`가 정책을 켠 채 통과하고, 그동안 정책 위반(`securitypolicyviolation`)이 0건이다.
5. `make test`, `make build`, `go vet ./...`, `go vet -tags dev .`, `TMPDIR` 없는 Go 시험. 끝난 뒤 언어 서버, git, harness 프로세스가 남지 않는다.
6. 새 e2e 묶음을 `make e2e`에 넣는다. 화면 사진을 남기고 직접 본다.

오래 걸리는 시험은 서로 기대지 않는 것끼리 넷까지 나란히 돌린다.

## 금지선

- 확인이 걸린 셸 명령(`rm`, `cp`, `mv`, `rsync`, `chmod`, `chown`, `curl`, `sudo`, `git push`)을 쓰지 않고, 같은 효과를 다른 명령(`install`, `sed -i`, heredoc으로 파일 쓰기 등)으로 내지도 않는다. 저장소의 파일은 Edit와 Write 도구로만 고친다. 스크립트는 `zsh 파일`로 부른다. 문서는 WebFetch로 읽는다.
- 임시 폴더는 지우지 않고 `.scratch/` 아래에 실행마다 새 이름으로 만든다. Go 빌드 결과는 `-o`로 `.scratch/` 아래에 둔다. 저장소 맨 위나 밖에 파일을 만들지 않는다.
- 앱 코드에서 프로그램을 띄우는 곳을 늘리지 않는다(`TestOnlyTwoPlacesStartPrograms`).
- 실제 앱 창이나 확인 창을 띄워 포커스를 뺏지 않는다. 실제 창에서만 볼 수 있는 것은 "사용자가 눈으로 확인하는 절차"에 넣는다. 사용자의 `make dev`를 멈추거나 그 포트를 차지하지 않는다.
- `docs/PLAN.md`, `docs/briefs/`, `README.md`, `CLAUDE.md`를 고치지 않는다. 커밋, 푸시, 이슈 쓰기를 하지 않는다.
- 공개 저장소다. 다른 프로젝트의 이름·경로·코드, 사용자 이름이 든 경로를 적지 않는다. `.scratch/`의 기준 화면 사진(`pycharm-reference.png`, `ref-crop-*`)은 열지 않는다.

## 보고

`docs/reports/2a-webview-lock.md`에 쓴다: 구조, 최종 정책 글과 허용마다의 까닭, 바인딩 표, 시험 1~6의 결과(양성 대조와 함께), 의존성 표, 확인 못 한 것, 정해야 할 것, 사용자가 눈으로 확인하는 절차(`make dev`와 `make build` 결과 둘 다). 끝나면 보고서 경로만 답한다.
