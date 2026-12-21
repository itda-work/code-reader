# 보고: 신뢰 시험의 "저장소가 바뀌었다"가 무엇을 봤는지 말하게 하기 (#22)

지시서: `docs/briefs/trust-tree-flake.md`

## 요약

- `treeHash`가 이제 항목마다 지문을 돌려준다. 새 `treeDiff`는 앞뒤가 다르면 달라진 항목을 스무 개까지 적는다. 더해진 이름, 사라진 이름, 그리고 같은 이름이면 모드·크기·수정 시각·내용 가운데 무엇이 달라졌는지를 적는다. 이것을 쓰는 시험 모두가 실패하면 그 목록을 내놓는다. 단언은 그대로다. 앞뒤가 조금이라도 다르면 실패한다.
- 부하를 준 채 `TestTrustReachesOutsideTheFolder`를 18분 동안 191번 되풀이했다. "workspace changed"는 한 번도 다시 일어나지 않았다. 그래서 원인은 아직 모른다. 다음에 일어나면 시험이 달라진 항목을 직접 말한다.
- 앱 코드는 고치지 않았다.

## 고친 것

`internal/core/trust_test.go`

- `treeHash(t, root) tree`
  - `.git`을 포함해 root 아래 모든 항목을 본다. 링크는 따라가지 않는다(`Lstat`).
  - 경로마다 `entryPrint`를 남긴다: 모드, 크기, 수정 시각(나노초), 그리고 보통 파일이면 내용의 sha256 앞 16자리.
  - 전에는 이 모두를 한 해시로 묶어 "바뀌었다"만 말할 수 있었다. 이름 목록은 첫 신뢰 시험 하나만 따로 비교했다.
- `treeDiff(before, after) string`
  - 같으면 `""`을 돌려준다.
  - 다르면 `N entries differ:` 뒤에 한 줄씩 적는다.
    - 더해진 이름: `+ 이름 (모드, 크기, 수정 시각)`
    - 사라진 이름: `- 이름 (모드, 크기)`
    - 달라진 항목: `~ 이름: mode … -> …, size … -> …, mtime … -> …, content`
  - 이름 순으로 스무 줄까지 적고, 넘치면 `… and K more`를 붙인다.
- 쓰는 곳은 모두 `if d := treeDiff(before, treeHash(…)); d != "" { t.Errorf("…changed: %s", d) }` 꼴로 바꿨다.
  - `TestTrust…`의 신뢰 전과 신뢰 후
  - `TestNoNetwork`의 본 단언, 그리고 대조가 저장소를 바꾸었을 때의 메모
  - `reach_test.go`의 두 하위 시험("repository changed", "workspace changed")
- 이름 목록만 견주던 도우미 `diff`는 더 쓰지 않아 지웠다.
- `TestTreeDiff`를 더했다. 아무것도 바꾸지 않으면 `""`이다. 수정 시각만 바꾼 파일, 내용을 바꾼 파일, 새 파일, 지운 파일, 그리고 그 때문에 수정 시각이 바뀐 폴더(`.`)가 각각 맞는 줄로 나온다. 수정 시각만 바꾼 파일은 "content"로 나오지 않는다.

  ```
  5 entries differ:
    ~ .: mtime …28.040683108+09:00 -> …28.041003692+09:00
    ~ a.txt: mtime …28.040571024+09:00 -> …(한 시간 뒤)
    ~ b/c.txt: mtime … -> …, content
    - gone.txt (-rw-r--r--, 2 bytes)
    + new.txt (-rw-r--r--, 0 bytes, …)
  ```

`internal/repo/adversarial_test.go`에도 이름이 같은 `treeHash`가 있다. 다른 패키지의 다른 함수이고, 이번에 문제가 된 시험이 쓰지 않으므로 그대로 두었다.

## 되풀이한 조건과 횟수

모두 `.scratch/flake-load-234438/`에 있다(`run.sh`, 회차마다 `core-N.log`, `lsp-N.log`).

| 항목 | 내용 |
|---|---|
| 되풀이한 시험 | `TestTrustReachesOutsideTheFolder`(하위 시험 두 개). 미리 빌드한 시험 실행 파일로 `-test.run 'TestTrustReachesOutsideTheFolder' -test.count=1 -test.v`를 차례로 실행 |
| 시간 | 18분(23:44 ~ 00:02). 20분을 넘기지 않았다 |
| 부하 1 | CPU를 다 쓰는 python 프로세스 여섯 개(`while True: pass`). 끝날 때 모두 끝냈고 `timeout`으로도 묶었다 |
| 부하 2 | `internal/lsp` 시험 전체를 나란히 되풀이(실제 rust-analyzer와 ty를 띄우는 시험 포함). 15번 돌았다 |
| 회차 | 191번. 매번 두 하위 시험이 모두 통과했다(`member of a parent workspace` PASS 191번, 건너뜀 없음) |
| 다시 일어났나 | 일어나지 않았다 |

끝난 뒤 이 실행이 띄운 python, 시험 실행 파일, rust-analyzer, ty 프로세스가 남지 않은 것을 확인했다.

원래 실패한 때(`.scratch/r2-final-232251/test.log`)는 `make test`가 패키지들을 나란히 돌리던 중이었고, 그 직전에 다른 무거운 시험이 함께 돌았다. 이번 부하는 그 상황을 흉내 낸 것이다. 같은 상황을 그대로 다시 만든 것은 아니다.

### 원인에 대해

다시 일어나지 않아 원인을 가르지 못했다. 원래 실패의 로그는 "workspace changed"만 남겼다. 그래서 시험 준비의 경합인지, 앱·언어 서버·cargo가 저장소 안을 건드린 것인지 말할 수 없다.

- 빌드 결과는 저장소 밖으로 간다(`internal/lsp/servers.go`의 `CARGO_TARGET_DIR`, `targetDir`). 그러니 target 폴더가 저장소 안에 생기는 경로는 아니다.
- 이제 다시 일어나면 시험이 달라진 항목을 말한다. 그 이름(`.git/…`인지, `Cargo.lock`인지, 폴더의 수정 시각인지)이 지시서 3번의 판단 근거가 된다.

### 함께 본 것(이번 일의 범위 밖)

부하 2의 7번째 회차에서 `internal/lsp`의 `TestCallsStaleFake`가 `hierarchy_test.go:179: timed out waiting for the change given to the server`로 한 번 실패했다(`lsp-7.log`). 다른 14번은 통과했다. 강한 부하에서 가짜 서버를 기다리는 시간이 모자란 것으로 보이지만, 확인하지 않았고 고치지 않았다. 따로 정할 일이다.

## 다시 돌린 결과

`.scratch/flake-final-000309/`

| 명령 | 결과 |
|---|---|
| `make test` (Go 전체, vitest 78개) | 통과(`test.log`) |
| TMPDIR 없이 `go test ./internal/core -count=3` | 통과(`core3.log`) |
| `go vet ./...`, `gofmt -l internal` | 깨끗함. 위 결과를 낸 뒤 `gofmt`로 `trust_test.go`의 빈 줄 하나를 지웠다. 코드는 바뀌지 않았다 |
| 끝난 뒤 남은 rust-analyzer, ty 프로세스 | 없음 |

## 바꾼 파일

- `internal/core/trust_test.go`: `treeHash`, `entryPrint`, `tree`, `treeDiff`, `TestTreeDiff`, 쓰는 곳들. `diff`는 지웠다
- `internal/core/reach_test.go`: 두 하위 시험의 단언 메시지
