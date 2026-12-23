# code-reader

에이전트가 쓴 코드를 사람이 읽는 읽기 전용 macOS 앱. Go + Wails v2, 화면은 Svelte와 CodeMirror 6, 언어 서버는 rust-analyzer와 ty. 1단계(읽는 면)를 만드는 중이다.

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

## 코드에서 지킬 것

- 연 저장소는 신뢰하지 않는다. git은 `internal/gitlist`에서만 부르고, 방어 옵션과 환경을 붙이는 `gitlist.Command`로만 만든다. git 객체(작성자, 이력)는 `internal/gitlist/history.go`의 `runHistory`로만 읽고, 그 함수가 신뢰를 확인한다. 쓸 수 있는 git 명령은 `checkArgs`에 적힌 것뿐이다.
- 파일 내용이 화면에 닿는 문은 셋이다. 지금 내용은 `repo.Read`, 변경함과 커밋의 두 쪽은 `internal/changes`의 `Text`(바인딩 `ChangeText`), 읽음으로 표시할 때 남긴 글은 `ReadText`다. 뒤의 둘은 마지막 훑기의 목록에 있는 경로만 받는다. 화면은 git 객체나 사본을 해시로 부르지 못한다. git 객체의 내용을 읽는 `gitlist.Blob`은 `internal/changes`만 부른다. 작업 트리와의 비교는 Go에서 파일을 읽어 해시한다. 작업 트리를 보는 git 명령(`status`, `diff`, `diff-index`)은 저장소의 필터를 실행하므로 허용 목록에 넣지 않는다. 목록에는 연 폴더 안에 실제로 있다고 확인한 이름만 넣는다.
- 변경함의 기준은 사용자가 고를 때만 옮긴다. 읽음 표시 파일(`internal/readmarks`)을 쓸 수 없으면 HEAD로 대신하지 않고 `noBase`로 다시 묻는다.
- 커밋의 읽음 표시는 옛 해시와 새 해시의 짝이고, 옮긴 행에는 그 파일의 토큰도 넣는다. 작업 트리의 표시, 기준과 섞지 않는다. 고른 커밋은 모두 코어로 보낸다. 이력에 함께 들지 않는 것이 있으면 코어가 거절한다.
- 읽은 글의 사본은 `internal/readmarks/texts.go`에서만 쓰고 읽고 지운다. 코어가 스스로 읽은 글만 남기고 `chat.Secret`에 걸리는 이름은 남기지 않는다. 이 앱이 만든 꼴의 이름만 지우고 링크를 따라가지 않는다. 사본이 없거나 쓰지 못해도 표시는 그대로다. 화면은 그 글에서 찾은 선언의 해시가 표시에 있고 표시의 기준이 지금 기준일 때만 쓴다. 되돌리기는 화면이 `undo`로 알리고, 돌아온 표시는 코어에서 다시 읽는다.
- 언어 서버는 `internal/lsp/spawn.go`의 `spawn`에서만 띄우고, 그 함수가 신뢰(`internal/trust`)를 확인한다. 띄울 명령은 앱 설정에서만 정한다.
- Claude Code는 `internal/chat/spawn.go`의 `spawn`에서만 띄우고, 그 함수가 읽기만 하게 하는 옵션과 환경을 모두 붙인다. 질문은 초기화 이벤트가 기대와 맞을 때만 보낸다. 대화로 넘기지 않는 파일의 목록은 `internal/chat/secret.go` 하나다. 앱 데이터 폴더도 거기서 통째로 닫는다.
- 앱 코드에서 다른 프로그램을 띄우는 곳은 `gitlist`, `lsp/spawn.go`, `chat/spawn.go` 셋뿐이다. cgo는 창을 옮기는 `drag_darwin.go`에만 쓴다(`guard_test.go`가 지킨다).
- 웹뷰 안의 스크립트는 바인딩을 모두 부를 수 있다고 본다. 신뢰 켜기와 폴더 고르기는 코어가 웹뷰 밖의 시스템 창으로 묻고, `OpenRepo`는 사용자가 고른 폴더만 연다. 내용 보안 정책은 `internal/webpolicy`에만 적는다.
- 저장소의 글과 AI의 답은 DOM 노드로만 그린다. `innerHTML`류를 쓰지 않는다(`nohtml.test.ts`가 지킨다).
- 화면에서 저장소의 글 끝을 자를 때 `/[ \t]+$/` 같은 정규식을 쓰지 않는다. 긴 줄에서 화면이 멈춘다. `frontend/src/lib/trim.ts`를 쓴다.
- 언어 서버의 답은 후보다. 답에 든 경로는 `repo.Locate`로 확인한 것만 열고, 밖이면 어디인지만 보인다.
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
