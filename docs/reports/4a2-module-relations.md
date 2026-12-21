# 보고: 4단계 가 둘째 조각, 모듈 관계 그림 (#7)

지시서: `docs/briefs/4a2-module-relations.md`, 검토 1차 `docs/briefs/4a2-review-1.md`. 커밋, 푸시, 이슈 쓰기는 하지 않았다. 검토 1차에서 바꾼 규칙과 표는 제자리에 반영했고, 항목별 내용은 맨 끝 "검토 1차" 절에 있다.

## 요약

- 파일 하나를 가운데에 두고, 왼쪽에 이 파일을 가져오는 파일, 오른쪽에 이 파일이 가져오는 파일을 그린다. 호출 그림의 그림 면, 펴기, 더 보기, 조상 검사, 밖 묶음, 고른 노드 따라가기, 방향 말 줄, 이력을 그대로 쓴다. 방향 말은 "← 가져오는 쪽", "가져와지는 쪽 →"이다.
- 사실은 언어 서버의 답만 쓴다. 의미 토큰(`semanticTokens/full`)에서 모듈 이름 토큰(`namespace`, Rust는 `crate`·`super`·`self` 키워드도)을 고르고, 그 자리에서 정의 찾기를 한 번씩 한다. 답의 경로는 `Manager.locations`(→ `repo.Locate`)를 거친다. 화면의 구문 분석(Lezer)은 쓰지 않는다.
- 간선마다 자리(가져오는 줄)가 있고, 근거 없는 간선은 만들지 않는다. 노드를 누르면 그 파일이 열리고, 간선을 누르면 import 줄로 간다(자리가 여럿이면 차례로). 두 번 누르면 그 노드가 가운데가 된다. 셋 모두 이력의 한 걸음이다.
- 왼쪽은 그 언어의 파일을 모두 본 색인으로만 그린다. 다 보기 전에는 "모으는 중 (본 수 / 전체)"을 보인다. 색인은 그 언어로 모듈 그림을 처음 열 때 만들고, 바뀐 파일만 다시 묻는다.
- 폴더로 묶기(그림 면의 단추, 또는 트리에서 폴더를 오른쪽 클릭)를 켜면 노드는 파일이 든 바로 그 폴더가 된다. 간선은 안의 파일 간선을 합친 것이고, 수는 자리 수의 합이다. 같은 폴더 안의 관계는 빼고 그린다.
- ⌃⌥M, 코드 면 오른쪽 클릭 메뉴 "모듈 관계 그림", 파일 트리 오른쪽 클릭 메뉴(새로 만듦) "모듈 관계"로 연다. 그림 면 머리의 "호출 / 타입 / 모듈"로 관계를 바꿔 본다.
- 시험 1~8을 모두 통과했다. 자세한 것은 아래. 파일 2000개 저장소에서 색인은 Rust 0.6초, Python 2.2초였다.
- 하다가 고친 것: Rust에서 `use`로 들여온 이름을 코드에서 쓴 자리(`use crate::core::util;` 뒤의 `util::u()`)가 가져오는 자리로 함께 잡혔다. 같은 대상을 `use` 줄로 가져온 간선이면 `use` 밖의 자리를 뺀다. `use` 없이 경로로만 가리킨 것(`crate::a::inner::fi()`)은 그대로 자리로 남는다(시험 2, 대조 있음).
- 검토 1차에서 고친 것은 셋이다. Python의 `from 패키지 import 모듈`은 모듈 파일로만 이어진다. 빈 방향의 말이 어느 쪽인지 읽히게 바꿨다. 가운데 파일을 지우는 걸음을 e2e에 넣었다. 이 걸음을 넣으면서, 지워진 모듈 파일을 서버가 계속 가리킬 때 그것이 "밖"으로 그려지던 결함도 찾아 고쳤다.

## 구조

### 가져오는 자리를 얻는 방법과 고른 까닭

후보를 세 가지 놓고 실제 서버로 재 보았다(탐색 시험 `internal/lsp/modprobe_test.go`, `MODPROBE=1`일 때만 돈다).

| 방법 | 결과 |
|---|---|
| 줄 머리 읽기 + 정의 찾기(4단계 가 첫 조각 시험 9의 방법) | 여러 줄에 걸친 `use crate::{…}`, `super::`, `crate::` 경로로 바로 가리킨 것, Python의 `from . import m4`, `from .sub import deep`을 놓친다(시험 2의 대조). |
| 화면의 구문 분석(Lezer) | 지시서가 쓰지 말라고 했다. |
| **의미 토큰의 `namespace` + 정의 찾기 (고름)** | 서버가 모듈이라고 표시한 이름만 고르므로 줄 모양에 기대지 않는다. rust-analyzer는 모듈 이름을 `namespace`로, `mod a;`의 `a`에는 수식어 `declaration`을 붙인다. `crate`, `super`는 `keyword`, `self`는 `selfKeyword`이고, 정의 찾기를 하면 각각 lib.rs, 부모 모듈 파일, 그 파일 자신을 준다. ty는 import 문에서 `namespace`를 준다. |

후보를 고르는 규칙(`fileImports`):

- Rust
  - `namespace` 토큰. 단, `declaration`이 붙은 것(`mod a;`)은 선언이라 뺀다.
  - `crate`·`super`·`self` 키워드는 뒤에 `::`이 올 때만 쓴다.
  - 경로의 중간 마디는 버린다. `crate::a::f`에서는 `a`만 쓰고 `crate`는 쓰지 않는다.
  - `{…}` 묶음은 안의 항목이 모듈이면 그 항목을, 아니면 앞 마디를 쓴다. `crate::{c::{fc}, d::fd}`에서는 `c`와 `d`를 쓰고, `crate::c::{fc, fc2}`에서는 `c`를 쓴다.
  - 끝이 `self`인 것은 이 파일이라 뺀다.
  - `use` 문 안의 자리가 있는 간선은 `use` 밖의 자리를 뺀다. `use` 문의 범위는 의미 토큰의 `use` 키워드에서 묶음 밖의 `;`까지다.
- Python
  - import 문(괄호와 `\`로 이어진 줄 포함) 안의 `namespace` 토큰만 쓴다. import 문이 아닌 곳의 `pkg.m2.f2()`는 ty가 엉뚱한 답(여럿, 빈 답, `__init__.py:1:5`)을 주어서 뺀다.
  - `import pkg.m`의 `pkg`처럼 뒤에 `.`과 모듈이 오는 마디는 버린다.
  - `from 패키지 import 이름들`에서 가져온 이름이 모두 그 패키지 폴더 안의 모듈 파일로 풀리면, 같은 문에서 패키지 `__init__.py`로 가는 간선은 만들지 않는다(검토 1차). `from pkg.base import util`은 `util.py`만, `from .sub import deep`은 `deep.py`만이다. 이름 가운데 하나라도 모듈이 아니면(함수, 클래스, 패키지가 내보낸 이름) `__init__.py`도 남는다. 그 이름이 거기서 오기 때문이다. 모듈인지는 서버의 답으로 가른다. `namespace` 토큰이고 정의 찾기가 그 패키지 폴더 안 파일을 준 이름만 모듈로 본다.
- 정의 찾기의 답
  - 그 파일 자신이면 뺀다(안쪽 모듈, `self`).
  - 연 폴더 안의 같은 언어 파일이면 간선으로 둔다.
  - 밖이면 "밖" 노드로 두고, 이름은 토큰의 글이다(`collections`, `os`).
  - 답이 없으면 그 파일을 "풀리지 않은 것이 있음"으로 표시한다. 나중에 파일이 생기면 다시 묻는다.
  - 답이 연 폴더 안의 경로인데 **그 자리에 아무것도 없으면**(방금 지워진 모듈 파일을 서버가 여전히 가리킴) 간선도 "밖"도 아니다. 답이 없는 것과 같이 다룬다(검토 1차, 검토 2차에서 좁힘). 있는지는 `repo.Present`(뿌리 안에서 마지막 마디를 따라가지 않는 `Lstat`)로 본다.
  - 무엇이 있는데 `repo.Locate`가 받지 않으면(폴더 밖으로 가는 링크, 밖으로 풀리는 폴더 아래) 전처럼 "밖" 노드다. 어디인지만 보이고, 그 파일을 "풀리지 않음"으로 두지 않는다(검토 2차).
- 연 폴더가 내주지 않는 파일(밖으로 가는 링크, 글이 아닌 파일)은 서버에 묻지 않고 "가져오는 것 없음"으로 둔다(검토 2차에서 찾아 고친 결함, 아래).
- 한 간선 안에서 자리는 줄마다 하나다.

한 파일에 드는 요청은 의미 토큰 1개와 후보마다 정의 찾기 1개다. 화면과 코어는 언어 서버를 띄우는 곳을 늘리지 않았다(`TestOnlyTwoPlacesStartPrograms` 통과).

### 색인의 모양과 고치는 때 (`internal/lsp/modules.go`)

| 무엇 | 내용 |
|---|---|
| 질문 | `Manager.Modules(ctx, lang, path, side)`. `path`는 파일이나 폴더다(폴더면 바로 아래 그 언어 파일들). 답은 `ModAnswer{State, Reason, Path, Dir, Files, Gone, Edges, Outside, Seen, Total, Failed, Asked}`이고 간선은 `ModEdge{From, To, Sites}`다. `internal/core`의 `Modules`, `app.go`, 하네스가 그대로 감싼다. 화면 없이 부를 수 있다. |
| 색인 | 언어마다 하나(`modIndex`). 파일마다 `{판, 가져오는 것[대상, 자리], 풀리지 않음, 실패}`를 둔다. 판은 디스크 변경 때 오르는 수이고, 항목의 판이 같아야 "본 파일"이다. 역방향 표는 따로 두지 않고, 왼쪽을 물을 때 항목들을 훑어 뒤집는다(2000파일에서 간선 4천~8천 개라 훑기가 짧다). |
| 만드는 때 | 그 언어로 `Modules`를 처음 부를 때. 저장소를 열 때는 만들지 않는다. `repo.Files`로 목록을 받고, 본 적 없거나 낡은 파일을 `ModParallel`개 일꾼이 나눠 묻는다. 진행은 150ms마다 `lsp:modules` 이벤트(`ModProgress{Seen, Total, Done, Dropped}`)로 화면에 간다. |
| 오른쪽 | 색인에 그 파일의 신선한 항목이 있으면 그것을 쓰고, 없으면 바로 묻는다. 그래서 색인이 다 돌기 전에도 바로 그린다. 방금 바뀐 파일은 색인이 다시 물을 때까지 최대 5초 기다린다. |
| 왼쪽 | 모든 파일이 신선할 때만 답한다. 아니면 `collecting`과 본 수/전체를 돌려준다. 이미 한 번 다 만든 색인이 디스크 변경으로 낡았으면 5초까지 기다렸다 답한다. |
| 디스크 변경 | 1단계 나의 감시가 바뀐 파일을 알리면 `Manager.changed`가 서버에 건넨 뒤 `invalidate`를 부른다. 바뀐 파일은 판을 올린다(낡음). 지워진 파일은 빼고, 그 파일을 가져오던 파일을 낡음으로 둔다. 새로 생긴 파일은 넣고, 풀리지 않은 것이 있던 파일을 낡음으로 둔다. 도는 도중에 바뀐 파일은 판이 다르므로 다시 묻는다. |
| 버리는 때 | 서버가 준비 상태를 잃으면(색인 중, 멈춤, 다시 띄움) 그 언어의 색인을 버리고, 신뢰를 거두거나 서버를 모두 멈추면 모든 색인을 버린다. 묻던 일은 취소된다. 버렸다는 것을 화면에 알리고(`Dropped`), 다음 질문에서 다시 만든다. 묻는 도중에 준비 상태를 잃은 답도 버린다. |
| 나란히 묻는 수 | `ModParallel = 2`. 근거는 시험 7. Rust는 1→2에서 색인 시간이 1.0초→0.6초로 줄고, 4·8에서는 0.38초로 더 줄지만 그동안 정의 찾기의 기다림이 2ms에서 4ms로 는다. ty는 1·2·4가 모두 2.2초 안팎이다(서버 안에서 차례로 처리하는 것으로 보인다). 실제 저장소는 파일 하나가 이 시험보다 무거우므로, 화면의 질문이 앞의 요청 둘 이상 뒤에 서지 않는 2로 두었다. |
| 수 세기 | `Manager.ModStats()`가 색인마다 파일 수, 본 수, 만든 시간, 보낸 요청 수, 간선 수, 자리 수를 준다(하네스 `ModStats`). 시험이 이것으로 "바뀐 파일 몫만 물었는지"를 센다. |

### 화면

| 파일 | 하는 일 |
|---|---|
| `src/lib/modgraph.ts` (새) | 모듈 답(파일·폴더, 방향)을 관계 그림의 답(`RelAnswer`)으로 바꾼다. 파일 노드는 이름이 파일 이름, 담긴 곳이 폴더다. 폴더 노드는 이름이 `폴더/`, 종류가 "폴더"다. 묶기에서는 상대 끝 파일의 바로 위 폴더로 모으고, 같은 폴더는 빼고, 자리를 합친다(같은 자리는 한 번). 밖은 밖 경로마다 하나로 모은다. `collecting`이면 본 수와 전체를 싣는다. 폴더의 언어는 바로 아래 파일에 많은 쪽, 없으면 그 아래 전체에서 많은 쪽이다. |
| `src/lib/graph.ts` | 관계 종류에 `modules`, 그림 상태(`GraphView`, 이력에 실린다)에 `group`과 `lang`을 더했다. 빈 방향의 말과 상태 줄에 "모으는 중 (본 수 / 전체) — 다 보면 그립니다"를 더했다. |
| `src/components/RelationPanel.svelte` | 머리에 "호출 / 타입 / 모듈" 단추와 (모듈일 때) "폴더로 묶기" 단추. 모듈의 한계 문구, 방향 말, 간선 누르기(가져오는 줄로), 종류 말("폴더", "모듈"). |
| `src/App.svelte` | ⌃⌥M과 `openModules`(파일, 또는 폴더면 묶은 그림), 코드 면 메뉴 한 줄, 트리 메뉴. 노드 누르기는 파일을 연다. 폴더 노드는 코드를 그대로 두고 트리에서 그 폴더를 펴서 보이며, 그림만 바뀐 걸음을 이력에 남긴다(`relStepHere`). 묶기 단추도 그런 걸음이다. 켜면 가운데 파일의 폴더가, 끄면 그 폴더의 파일(지금 연 파일이 그 폴더에 있으면 그 파일, 아니면 이름 순 첫 파일)이 가운데가 된다. `lsp:modules` 이벤트로 "모으는 중"의 수를 고치고, 다 모이거나 색인이 버려지면 다시 묻는다. 디스크 변경은 호출 그림과 같은 `relRefresh`를 쓰고, 가운데가 사라지면 "시작한 파일 「…」이(가) 사라졌습니다"를 띄운다. |
| `src/components/FileTree.svelte` | 오른쪽 클릭 메뉴(`oncontext`). `reveal(path, focus, openSelf)`로 폴더 자신도 편다. |
| `src/lib/bridge/*` | `modules`, `onModules`. Wails를 아는 곳은 여전히 `wails.ts`뿐이다. |

### 폴더로 묶는 방법

코어에 폴더를 물으면 그 폴더 바로 아래의 그 언어 파일들의 간선을 한 답으로 준다. 화면은 상대 끝 파일의 바로 위 폴더로 간선을 모으고, 자리를 합치며, 가운데 폴더와 같은 폴더는 뺀다. 그래서 수는 그 폴더 쌍 사이 파일 간선들의 자리 수의 합이다. 묶은 그림의 노드를 펴면 그 폴더를 다시 폴더로 묻는다.

## 시험 결과

시험 저장소, 캐시, 출력은 모두 `.scratch/` 아래 실행마다 새 이름이다.

### 1. 단위 시험

Go(`internal/lsp/modules_test.go`, 가짜 서버). 가짜 서버는 `use NAME` 줄에 `namespace` 토큰을 주고 `NAME.rs`를 정의로 답한다. `mod NAME`에는 `declaration`을 붙이고, `stdNAME`은 밖으로 답한다. 받은 의미 토큰 요청을 파일마다 로그에 남겨 센다.

| 시험 | 확인한 것 |
|---|---|
| `TestModulesIndexFake` | a.rs의 오른쪽 = [b.rs@1, c.rs@2, 밖 stdx@3]. 답이 없는 `nothing`은 간선이 되지 않는다. `mod a`는 간선이 아니다. 뒤집기: c.rs의 왼쪽 = [a.rs@2, b.rs@1]. 파일마다 물은 횟수 {a:2, b:1, c:2, d:1}(처음 오른쪽을 바로 물은 a, c 한 번씩 + 색인). 색인이 선 뒤 a.rs의 오른쪽은 요청 0개. b.rs 한 파일을 바꾸면 b.rs만 한 번 더 묻는다. **양성 대조**: 색인을 버리면 모든 파일을 한 번씩 더 묻는다. 지워진 c.rs는 `Gone`이고 a.rs의 오른쪽에서 빠진다. 새로 생긴 nothing.rs는 왼쪽에 a.rs@4가 선다(풀리지 않던 파일을 다시 물음). |
| `TestModulesChangeWhileBuildingFake` | 12개 파일, 파일마다 40ms. 색인이 10.rs를 물은 직후 10.rs를 바꾸면, 다 선 색인에서 21.rs의 왼쪽에 10.rs@1이 있고 10.rs는 두 번 물었다. |
| `TestModulesDroppedFake` | 서버가 색인 중으로 돌아가면 색인을 버리고 답이 `counting`, 화면에 `Dropped`를 알린다. 준비되면 다시 만든다. 신뢰를 거두면 색인이 없고 답은 `untrusted`. |
| `TestModulesFolderFake` | 폴더 `.`의 파일 = [a.rs, b.rs](바로 아래만). 폴더의 왼쪽도 색인이 선 뒤 `final`. |
| `TestModulesBeforeAllSeenFake` | 시험 4 |

화면(vitest, `src/lib/modgraph.test.ts`, 8개. 전체 78개 통과).

| 시험 | 확인한 것 |
|---|---|
| 파일 | 노드가 상대 끝 파일이고 담긴 곳이 폴더다. 밖은 "밖 1개"로 접힌다. |
| 폴더 묶기 | `src/a`의 오른쪽 = [b/ 자리 3](x.rs→p.rs, x.rs→q.rs, y.rs→p.rs). 같은 폴더 안 x.rs→y.rs는 빠진다. `src/b`의 오른쪽 = [src/ 2]. q.rs→p.rs는 빠진다. 자리는 파일 간선의 자리를 한 번씩 모은 것이다. **대조**: 빼지 않으면 `src/b`가 자기 자신을 가리키는 간선이 하나 생긴다. 양쪽으로 편 묶은 그림에서 상자가 겹치지 않는다. |
| 모으는 중 | 왼쪽이 `collecting`이면 노드 없이 "모으는 중 (3 / 6) — 다 보면 그립니다"가 서고 상태 줄도 같다. **대조**: 반쯤 돈 색인을 그대로 그리면 가져오는 쪽이 모자란다. |
| 사라짐 | 가운데가 없으면 답에 가운데가 없다(화면이 "사라졌습니다"를 띄우는 근거). |
| 이력 | 파일 그림 → 노드 고르기 → 묶기 켬 → 폴더 노드를 가운데로. ⌘[와 ⌘]가 그림 종류(파일·폴더), 묶기 여부, 고른 노드, 코드 위치를 차례로 되살린다. |
| 폴더의 언어 | 많은 쪽을 고르고, 바로 아래에 없으면 그 아래에서 고른다. |
| 빈 방향의 말(검토 1차) | 왼쪽 "이 파일을 가져오는 파일을 찾지 못함", 오른쪽 "이 파일이 가져오는 모듈을 찾지 못함". 묶으면 "이 폴더를", "이 폴더가". 호출 그림의 말은 그대로다. |

### 2. 실제 서버의 모양 (`internal/lsp/modules_real_test.go`, 표본 `modules_fixture_test.go`)

기대값을 박아 두었다. Rust 1.6초, Python 0.3초 안팎으로 돈다.

| 파일 | 방향 | 답 | 보이는 것 |
|---|---|---|---|
| Rust `src/b.rs` | 오른쪽 | a/mod.rs@1, c.rs@3, d.rs@4, a/inner.rs@11, e.rs@9, 밖 collections@6 | 한 줄 `use`, 여러 줄 `use crate::{c::{…}, d::…}`, 함수 안 `use`(e.rs@9), `use` 없는 경로 `crate::a::inner::fi()`(@11), std(밖) |
| Rust `src/a/inner.rs` | 오른쪽 | a/mod.rs@1, a/sib.rs@2, lib.rs@12 | `super::fa`, `super::sib::fs`, `self::deep`(이 파일이라 빠짐), `crate::top()` |
| Rust `src/f.rs` | 오른쪽 | a/sib.rs@1 | `use crate::a::sib;` 뒤의 `sib::fs()`와 `crate::a::sib::fs()`는 자리가 아니다. **대조**(`TestModulesRealUseOnlyControl`): 이 규칙을 끄면 sib.rs@1,4 |
| Rust `src/lib.rs`, `src/a/mod.rs` | 오른쪽 | 없음 | `mod a;`는 선언이다 |
| Rust `src/a/mod.rs` | 왼쪽 | a/inner.rs@1, b.rs@1 | 뒤집기 |
| Rust `src/e.rs` | 왼쪽 | b.rs@9, d.rs@2 | `cfg`가 꺼진 d.rs의 `use`도 든다 |
| Python `pkg/m1.py` | 오른쪽 | 밖 os@1, m2@2, m3@3, m4@7, m6@13, `pkg/__init__.py`@9, sub/deep.py@8 | `import pkg.m2`, 괄호로 여러 줄인 `from pkg.m3 import (…)`, `from . import m4`, `from .sub import deep`(모듈만), `from pkg import passed`(패키지), 함수 안 import |
| Python `pkg/m11.py` | 오른쪽 | m2@3, m3@3, `sub/__init__.py`@2, sub/deep.py@1,2 | `from pkg.sub import deep`(모듈만), `from pkg.sub import deep, helper`(모듈과 함수: 둘 다), `from pkg import m2, m3`(모듈만). **대조**(`TestModulesRealPackageControl`): 규칙을 끄면 `pkg/__init__.py`@3, `sub/__init__.py`@1,2가 따라붙고, m1에도 `sub/__init__.py`@8이 붙는다 |
| Python `pkg/sub/deep.py` | 오른쪽 | m2@1 | `from ..m2 import f2` |
| Python `pkg/m2.py` | 왼쪽 | m1@2, m11@3, sub/deep@1 | 뒤집기 |

**옛 방법의 대조**(`TestModulesLineMethodMisses`): 4단계 가 시험 9의 줄 머리 읽기 방법으로 같은 파일을 재면 다음을 놓친다.

- Rust b.rs: inner.rs, c.rs, d.rs. 경로로 바로 가리킨 것과 여러 줄 묶음 안의 모듈이다.
- Rust inner.rs: a/mod.rs, lib.rs. `super::`와 `crate::`다.
- Python m1: m4, sub/deep.py. 상대 import다.

지시서는 "함수 안 import도 놓칠 것"으로 보았으나, 그 방법은 줄 앞 공백을 떼고 읽어서 함수 안 import는 잡았다. 그래서 대조에서 뺐다.

### 3. 빠지고 섞이는 것 (`TestModulesRealLimits`, 단언으로 박음)

| 경우 | 그림에서 | 단언 |
|---|---|---|
| Rust 다시 내보내기 `pub use d::fd;`(relay.rs)를 거쳐 쓴 c.rs | c.rs → relay.rs로 이어지고 d.rs로는 이어지지 않는다 | c.rs 오른쪽 = [relay.rs@2], relay.rs 오른쪽 = [d.rs@1] |
| Rust 꺼진 조건 `#[cfg(feature = "never")] use crate::e;` | 간선으로 든다 | d.rs 오른쪽 = [e.rs@2] |
| Rust 매크로가 만든 모듈 `make_mod!(made)` | 매크로 몸 안의 경로는 보이지 않는다. 만든 모듈을 쓴 쪽은 매크로를 부른 파일(lib.rs)로 이어진다 | lib.rs 오른쪽 없음, e.rs → lib.rs@6 |
| Rust `use`로 들여온 이름을 코드에서 쓴 것 | 자리가 아니다(`use` 줄만) | f.rs 오른쪽 = [sib.rs@1] |
| Python `try: import pkg.m9` | 든다 | m8 오른쪽 = [밖 importlib@5, m9@2] |
| Python 동적 import `importlib.import_module("pkg.m10")` | 빠진다 | m10 왼쪽 = 없음 |
| Python `from . import helper`(패키지 `__init__`의 이름) | 빠진다. 정의가 그 파일 안 함수라서 | sub/other 오른쪽 = [sub/deep.py@2] |
| Python 다시 내보내기(`__init__`의 `from .m5 import f5`)를 거쳐 쓴 것 | `__init__.py`로 이어진다 | m5 왼쪽 = [`pkg/__init__.py`@1] |
| Python `from pkg.sub import deep`, `from .sub import deep` | 모듈(deep.py)로만 이어진다(검토 1차) | m1의 @8은 deep.py 하나, m11@1 |
| Python `from pkg.sub import deep, helper`(모듈과 함수가 섞임) | 모듈과 패키지(`sub/__init__.py`) 둘 다 | m11@2 두 간선 |
| 지워진 모듈 파일을 서버가 여전히 가리킴 | 그 이름은 풀리지 않은 것으로 남고, 그림에 나오지 않는다(검토 1차) | `TestModulesRealDisk` |
| 연 폴더 안의 모듈 파일이 폴더 밖으로 가는 링크 | rust-analyzer와 ty 모두 **링크의 경로**(폴더 안)로 답한다. 그림에는 "밖" 노드로 서고 펴면 링크의 자리가 보인다. 링크가 가리키는 밖 파일은 읽지 않는다(검토 2차) | `TestModulesRealLinkOut`, `TestModulesLinkOutFake` |
| Python `from pkg import lnk`에서 `lnk`가 밖으로 가는 링크 | 모듈로 확인되지 않으므로 `pkg/__init__.py` 간선도 남는다 | `TestModulesRealLinkOut` |

다듬은 한계 문구(그림 면에 늘 적는다):

> 이름으로 가리킨 모듈만. 다시 내보낸 것은 거쳐 온 파일로 이어진다. 꺼진 조건(cfg)의 import도 든다. 동적 import와 매크로가 만든 모듈은 빠진다.

지시서의 문구에서 "매크로가 만든 모듈"을 더했다. 검토 1차에서 Python의 패키지 규칙을 바꾼 뒤에도 문구는 그대로 맞는다. `from . import helper`처럼 패키지 `__init__`의 이름을 상대 경로로 가져온 것이 빠지는 것은 그대로다(위 표).

### 4. 다 보기 전 (`TestModulesBeforeAllSeenFake`, e2e)

- 12개 파일 가운데 11개가 21.rs를 가져온다. 파일마다 40ms다.
- 색인이 몇 파일을 본 때 21.rs의 왼쪽을 물으면 `collecting`이다. 본 수는 0보다 크고 전체보다 작으며, 간선은 없다.
- **양성 대조**: 그 순간 문(`modNoGate`)을 열면 `final`로 답하지만 가져오는 쪽이 11개 중 2개뿐이다(본 수 2 / 12).
- 다 본 뒤에는 11개가 모두 선다.
- 화면에 간 마지막 진행은 `Done`, 본 수 12다.
- e2e에서는 그림을 연 직후 "모으는 중 (0 / 7) — 다 보면 그립니다"가 실제로 화면에 섰다가 바뀌는 것을 기록했다(`first.notes`).
- 목록을 받기 전 아주 짧은 사이에는 "모으는 중 (0 / 0)"이 보였다. 이것은 "모으는 중 (파일 목록을 읽는 중)"으로 고쳤다.

### 5. 디스크 변경 (`TestModulesRealDisk`, Rust와 Python, e2e)

| 단계 | Rust | Python |
|---|---|---|
| 한 파일에 import 한 줄 더함 → 왼쪽에 노드가 늘어남 | sib.rs가 c.rs의 왼쪽에 섬 | m4.py가 m3.py의 왼쪽에 섬 |
| 그동안 색인이 보낸 요청 / 그 파일 하나의 요청 | 2 / 2 | 2 / 2 |
| 그 줄을 지움 → 노드가 사라짐 | 통과 | 통과 |
| 가운데 파일을 지움 → `Gone`, 색인에서 빠짐(파일 수 −1) | 통과 | 통과 |
| 그 파일을 가져오던 파일의 오른쪽에 그 파일도, 그 자리의 "밖"도 없음(검토 1차). **대조**: 규칙(`modDropMissing`)을 끄면 지운 파일이 밖 노드로 돌아온다 | 통과 | 통과 |

e2e(`tools/e2e/modules.sh`)에서는 다음을 확인했다.

- `src/net/mod.rs`에 `use crate::core::util;`을 더하면 util.rs의 왼쪽에 mod.rs가 1.0초 안에 섰다. 그동안 색인 요청은 2개였다.
- 지우면 0.9초 안에 사라졌다.
- rust-analyzer는 파일이 바뀌어도 준비 상태를 잃지 않았다. 그래서 색인이 버려지지 않았다(요청 수가 증거다).

e2e에서는 그림을 연 채 가운데 util.rs를 시험 단계의 python `os.remove`로 지운다(그 파일 하나만). 손대지 않아도 1.0초 안에 "시작한 파일 「util.rs」이(가) 사라졌습니다"가 뜬다. 그 파일을 가져오던 types.rs의 그림을 다시 열면 util.rs도 밖 노드도 없고 "이 파일이 가져오는 모듈을 찾지 못함"이 선다(검토 1차).

### 6. 끝에서 끝 (`tools/e2e/modules.sh`, `make e2e`에 넣음)

표본은 `tools/e2e/modules_fixture.py`다. Rust는 `src/core/{mod,types,util}.rs`, `src/net/{mod,client}.rs`, `src/app.rs`이고, Python은 `pkg/base/{util,types}.py`, `pkg/net/client.py`, `pkg/app.py`다. 걸음마다 `__t.cover()`(노드가 방향 말·도움 줄 밑에 있는지)를 37번 검사했고 걸린 것이 없었다. 고른 노드가 그림 면 안에 있는지도 걸음마다 보았다.

| 걸음 | 결과 |
|---|---|
| Rust: util.rs에서 ⌃⌥M | 왼쪽 [app.rs, types.rs, client.rs(자리 2)], 오른쪽 "이 파일이 가져오는 모듈을 찾지 못함". 방향 말과 한계 문구를 확인했다. |
| 두 단계 따라가기 | client.rs를 누르면 코드가 client.rs로 간다. client.rs를 펴서 그 뒤의 app.rs(깊이 2)를 누르면 app.rs로 간다. 고른 노드가 영역 안에 있다. |
| 간선으로 import 줄 | client.rs 간선을 두 번 누르면 client.rs 2줄, 7줄로 가고 `util`이 선택된다. |
| ⌘[ | 자리 둘, 두 걸음, 시작으로 차례로 돌아온다. 경로, 커서 줄, 고른 노드가 맞고 영역 안에 있다. 줄 끝 정보(사용처 수, 추론 타입)가 시작 때와 같다. |
| 두 번 누르기 | client.rs가 가운데가 된다. 왼쪽 [app.rs], 오른쪽 [types.rs, util.rs(2), 밖 1개]. ⌘[로 되돌아온다. |
| 폴더 묶기 켬 | 가운데 core/, 왼쪽 [src/(1), net/(3)], 오른쪽 "이 폴더가 가져오는 모듈을 찾지 못함". core/ 안의 types.rs→util.rs는 빠진다. 코드는 그대로다. |
| 폴더 노드 누르기 | 코드는 그대로이고 트리에서 src/net이 펴진다. net/ 간선은 client.rs의 1·2·7줄을 차례로 돈다. |
| 묶기 끔, ⌘[ | 다시 파일 그림이 된다. ⌘[ 7번이 간선 자리 넷 → 폴더 노드 → 묶기 켬 → 처음 파일 그림으로 돌아온다. |
| 트리 오른쪽 클릭, 폴더 src/net | 메뉴 "모듈 관계 (폴더로 묶어)". net/ 왼쪽 [src/], 오른쪽 [core/(3), 밖 1개]. |
| 트리 오른쪽 클릭, 파일 src/app.rs | 묶지 않은 app.rs 그림. 왼쪽 "이 파일을 가져오는 파일을 찾지 못함". 묶으면 src/의 왼쪽 "이 폴더를 가져오는 파일을 찾지 못함" |
| 가운데 파일 지움 | 5절 |
| 머리의 관계 바꾸기 | "호출"을 누르면 커서의 `u`로 호출 그림(왼쪽 run, t, twice, c), "모듈"을 누르면 util.rs 모듈 그림 |
| Python: util.py에서 ⌃⌥M | 왼쪽 [types.py, client.py(2)]. client.py → app.py 두 단계, 간선으로 3줄·7줄, ⌘[로 네 걸음 되돌아옴 |
| Python 폴더 묶기 | base/ 왼쪽 [net/(3)]. 수가 import 줄 수(client.py 2·3·7줄)와 같다 |
| Python 트리 오른쪽 클릭, pkg/net | 왼쪽 [pkg/(1)], 오른쪽 [base/(3), 밖 1개] |
| 끝난 뒤 | 하네스의 언어 서버 자식 프로세스 4개(Rust, Python), 하네스를 `kill -9`하고 2초 뒤 남은 것 0개 |

화면 사진(`.scratch/e2e-modules/m6-222238/e2e-4a2-*.png`)을 직접 열어 보았다.

- 첫 그림: 방향 말이 양 끝에 있고 노드와 겹치지 않는다. 노드 밑에 폴더가 적혀 있다(src, src/core, src/net). client.rs 간선에 "2"가 있다. 머리에서 "모듈"이 눌려 있다.
- 묶은 그림: `core/ 폴더`, `src/ (맨 위)`, `net/ 폴더 src`, net/ 간선에 "3"이 있다.
- Python 폴더 그림: `pkg/`→`net/` 2, `net/`→`base/` 5, 밖 1개가 있고 트리가 펴져 있다.
- 간선을 누른 뒤의 "가져오는 자리 2/2" 알림이 다음 사진까지 남아 있었다. 호출 그림의 "부르는 자리"와 같은 알림이다.

### 7. 크기 (`tools/size/modules.sh`, `make size`에 넣음)

표본은 폴더 40개 × 파일 50개, 약 2040개 파일이다. 파일마다 import 2~3줄이 있다. 화면은 빌드한 것, 코어는 실제 Go, 서버는 rust-analyzer와 ty다.

| 잰 것 | Rust (ModParallel 2) | Python (ModParallel 2) |
|---|---|---|
| 색인 시간(⌃⌥M부터 왼쪽이 그려질 때까지) | 0.58초 | 2.2초 |
| 오른쪽이 그려질 때까지 | 24ms | 26ms |
| 색인이 보낸 요청 | 6083 (토큰 2041 + 정의 찾기) | 10124 |
| 그동안 정의 찾기가 기다린 시간(250ms마다 한 번) | 중앙 2ms, 최대 3ms (색인 전 2~3ms) | 중앙 2ms, 최대 3ms |
| 서버 최대 메모리 | rust-analyzer 706 MB | ty 52 MB |
| 한 파일 변경 뒤 새 노드가 그려질 때까지 | 0.95초 | 0.98초 |
| 그때 보낸 요청 | 4 (그 파일 하나 몫) | 7 (그 파일 하나 몫) |
| 색인의 메모리(코어 RSS 전 → 후) | 19.7 MB → 23.4 MB (+3.6 MB) | 18.0 MB → 24.8 MB (+6.8 MB) |

나란히 묻는 수에 따른 색인 시간:

| ModParallel | Rust 색인 | 정의 찾기 중앙값 | Python 색인 |
|---|---|---|---|
| 1 | 1.02초 | 2ms | 2.35초 |
| 2 | 0.58초 | 2ms | 2.21초 |
| 4 | 0.38초 | 4ms | 2.19초 |
| 8 | 0.37초 | 4ms | — |

- 한 파일 변경 뒤의 시간 대부분은 감시가 변경을 알아채는 데 든다. 다시 묻는 데는 요청 몇 개면 된다.
- 서버 메모리는 실행 전체의 최댓값이다. 색인 전과 후를 나눠 재지는 않았다. 나란히 묻는 수 1·4·8에서는 rust-analyzer 665~666 MB였다.
- 이 표본은 파일이 짧아 실제 저장소보다 빠르게 나온다. 실제 큰 저장소의 수치는 재지 않았다.

### 8. 기존 시험, 글자, 되풀이, 남은 프로세스

모두 통과했다. 결과는 맨 끝 "최종 실행"에 있다.

## 의존성과 번들 크기

새 의존성은 없다(Go, npm 모두).

| 파일 | 앞(HEAD) | 뒤 |
|---|---|---|
| `index-*.js` | 631.34 kB (gzip 218.69 kB) | 639.67 kB (gzip 221.42 kB), +8.33 kB (gzip +2.73 kB) |
| `index-*.css` | 16.84 kB (gzip 3.71 kB) | 17.11 kB (gzip 3.76 kB) |

## 확인 못 한 것

1. 실제 큰 저장소(수천 파일, 긴 파일)에서 색인 시간과 그동안의 정의 찾기 기다림은 재지 않았다. 지어낸 2000파일 표본만 쟀다.
2. 폴더 노드를 펴면 그 폴더를 다시 폴더로 묻는다. 깊게 편 묶은 그림의 모양은 시험 하나(화면 단위의 펴기와 겹침 검사)만 있다.
3. ty가 import 문이 아닌 곳의 모듈 사용(`pkg.m2.f2()`)에 엉뚱한 답을 주는 까닭은 보지 않았다. 그 자리는 쓰지 않는다.
4. Rust에서 `use` 문 범위는 `use` 키워드에서 묶음 밖의 첫 `;`까지로 잡는다. 문자열 안의 `;`이나 `{`가 든 특이한 `use`는 시험하지 않았다.
5. Python에서 가져온 이름이 모듈인지는 ty가 `namespace` 토큰을 주고 정의 찾기가 파일을 주는지로만 가른다. 이 둘이 어긋나는 경우(예: 하위 모듈과 같은 이름의 함수를 `__init__.py`가 내보냄)는 시험하지 않았다. 그때는 모듈로 보고 `__init__.py` 간선을 뺀다.
6. 검토 1차의 대조 시험을 처음 쓸 때, 서버가 막 준비된 직후 색인을 기다리지 않고 m1.py를 바로 물었더니 `import os`의 답이 비어 밖 os가 빠진 적이 한 번 있었다. 색인이 선 뒤 물으면 늘 나온다. 첫 오른쪽 답에서 표준 라이브러리 모듈이 잠깐 빠질 수 있다는 뜻으로 보이지만 따로 재지는 않았다.
7. 가운데 파일이 지워진 그림은 옛 왼쪽 노드를 그대로 두고 알림만 띄운다(호출 그림과 같다). 검토 1차의 사진에서는 맨 위 노드(app.rs)가 그림 면 위 가장자리에 반쯤 잘려 보였다. 검토 2차에서 고쳤다. 손대지 않았는데 그림이 바뀔 때 전에 전체가 보였으면 다시 맞춘다. 고친 뒤의 사진에는 잘린 노드가 없다.

## 정한 것 (검토 1차의 답)

1. `ModParallel`: 2로 둔다. 실제 큰 저장소에서 재는 것은 이슈로 남긴다.
2. Python의 패키지와 모듈: `from 패키지 import 모듈`은 모듈 파일로만 이어진다(위 규칙, "검토 1차"의 1).
3. 간선을 누른 뒤의 알림: 그대로 둔다.
4. `internal/lsp/modprobe_test.go`: 둔다. 파일 머리에 무엇을 재는 시험이고 언제 돌리는지(`MODPROBE=1`, 언어 서버가 바뀌었을 때) 적었다.
5. `./harness`: 오케스트레이터가 `.gitignore`에 넣었다. 이번에는 도구를 `-o`로 `.scratch/` 아래에만 빌드했다.

## 사용자가 눈으로 확인하는 절차

1. `make dev REPO=<Rust와 Python 파일이 있는 저장소>`로 띄우고 신뢰를 켠다.
2. Rust 파일을 열고 ⌃⌥M을 누른다. 오른쪽은 바로, 왼쪽은 "모으는 중 (n / 전체)" 뒤에 그려지는지 본다. 노드마다 파일 이름 밑에 폴더가 있는지, 간선에 자리 수가 있는지 본다.
3. 왼쪽 노드를 누르면 그 파일이 열리는지, 노드 옆 +로 펴서 한 단계 더 따라가는지, 간선을 누르면 import 줄로 가는지(여럿이면 차례로) 본다. ⌘[로 걸음마다 돌아오는지, 줄 끝의 사용처 수가 그대로인지 본다.
4. 노드를 두 번 누르면 그 파일이 가운데가 되는지 본다.
5. 머리의 "폴더로 묶기"를 누른다. 노드가 폴더가 되는지, 같은 폴더 안의 관계는 빠지는지, 폴더 노드를 누르면 코드는 그대로이고 트리에서 폴더가 펴지는지 본다. 다시 눌러 끄고 ⌘[로 묶은 그림으로 돌아오는지 본다.
6. 파일 트리에서 폴더를 오른쪽 클릭해 "모듈 관계 (폴더로 묶어)"를, 파일을 오른쪽 클릭해 "모듈 관계"를 연다.
7. 머리의 "호출 / 타입 / 모듈"을 눌러 관계를 바꿔 본다.
8. 다른 편집기로 어떤 파일에 import 한 줄을 더하고 저장한다. 1초쯤 뒤 노드가 늘어나는지, 지우면 사라지는지 본다.
9. Python 파일에서 2~8을 되풀이한다.
10. 한계 문구가 그림 면 위에 늘 있는지 본다.

## 최종 실행

모든 변경을 마친 코드로 차례로 돌렸다(`.scratch/final-222745/`, 한 번에 하나씩).

| 명령 | 결과 |
|---|---|
| `make test` (Go 전체, vitest 77개) | 통과 |
| `go test ./... -count=10` (TMPDIR은 `.scratch` 아래) | 통과. 패키지 9개 모두 `ok`. `internal/lsp` 565초, `internal/core` 154초 |
| TMPDIR 없이 `go test ./internal/... -count=3` | 통과. `internal/lsp` 168초 |
| `make e2e` (1단계 가·나·제목 띠·1단계 다·관계 그림·이번 모듈 그림) | 모두 PASS. 단계마다 하네스를 `kill -9`하고 2초 뒤 남은 언어 서버 0개 |
| `make typo` | PASS. 코드 면의 글꼴, 줄 높이, 여백은 건드리지 않았다 |
| `make size` (1단계, 언어 서버, 관계 그림, 이번 모듈 그림 Rust·Python) | 모두 PASS. 모듈 그림은 7절과 같은 범위였다(코어 RSS +2.8 MB / +6.4 MB) |
| 끝난 뒤 남은 rust-analyzer, ty 프로세스 | 없음(시작 전에도 없었다) |
| `gofmt -l`, `go vet ./...`, `svelte-check`(원래 있던 `vite.config.ts` 오류 4개 밖에 없음) | 깨끗함 |

### 바뀐 파일

- 새 파일
  - 코어: `internal/lsp/modules.go`
  - 화면: `frontend/src/lib/modgraph.ts`
  - 시험: `internal/lsp/modules_test.go`, `modules_real_test.go`, `modules_fixture_test.go`, `modprobe_test.go`(탐색), `frontend/src/lib/modgraph.test.ts`
  - 시험 도구: `tools/e2e/modules.sh`, `tools/e2e/modules_fixture.py`, `tools/e2e/modules_steps.json`, `tools/size/modules.sh`, `tools/size/modules_fixture.py`, `tools/size/modules_steps.json`
- 고친 파일
  - 코어: `internal/lsp/manager.go`(색인을 버리고 고치는 때), `internal/repo/repo.go`(`Stat`의 `Dir`), `internal/core/core.go`, `app.go`
  - 시험 도구: `internal/lsp/fake_test.go`(가짜 서버의 모듈 모드), `tools/harness/main.go`(`Modules`, `ModStats`, `-modpar`), `Makefile`(`e2e`, `size`에 새 시험)
  - 화면: `frontend/src/App.svelte`, `components/RelationPanel.svelte`, `components/FileTree.svelte`, `lib/graph.ts`, `lib/bridge/{types,http,wails,fake}.ts`

## 검토 1차 (`docs/briefs/4a2-review-1.md`)

### 1. Python: 패키지의 `__init__.py`로 가는 간선

- 고친 것: `internal/lsp/modules.go`의 `pyFromStatements`, `pyPackageSkips`.
  - `from … import …` 문마다 `import` 낱말의 자리와 가져온 이름들을 읽는다. 괄호, `\`, `as` 별칭, 주석을 다룬다.
  - `import` 앞의 마지막 모듈 토큰이 패키지 `__init__.py`로 풀리고, 가져온 이름이 모두 그 패키지 폴더 안의 파일로 풀리는 `namespace` 토큰이면, 그 문에서 `__init__.py`로 가는 간선을 만들지 않는다.
  - 모듈이 아닌 이름이 하나라도 있으면 둘 다 남긴다. `helper` 같은 함수는 `namespace` 토큰이 아니어서 서버의 답으로 모듈이 아님을 안다. `*`도 모듈이 아닌 이름으로 본다.
- 시험(실제 ty, 표본 `pkg/m11.py`를 더함)
  - `from pkg.sub import deep` → deep.py@1만
  - `from pkg.sub import deep, helper` → deep.py@2와 `sub/__init__.py`@2
  - `from pkg import m2, m3` → m2@3, m3@3만
  - m1의 `from .sub import deep` → deep.py@8만
  - `from pkg import passed` → `pkg/__init__.py`@9 그대로
- **양성 대조**(`TestModulesRealPackageControl`): 규칙(`modPyPackageRule`)을 끄면 m11에 `pkg/__init__.py`@3, `sub/__init__.py`@1,2가, m1에 `sub/__init__.py`@8이 따라붙는다.
- 옛 줄 읽기 방법의 대조(`TestModulesLineMethodMisses`)
  - 이제 그 방법이 m1에서 `sub/__init__.py`를 더 찾는다. 그림이 일부러 빼는 것이라 "일부러 뺀 것"으로 적어 두었다.
  - 그 밖에 그 방법만 찾는 것은 없다.
- e2e의 묶은 수가 import 줄 수와 같다.
  - net/ → base/ 3: client.py의 2·3·7줄. 전에는 5였다.
  - pkg/ → net/ 1: app.py의 1줄. 전에는 2였다.
- 한계 표(시험 3)를 고쳤다. `from . import helper`가 빠지는 것은 그대로 남겼다.

### 2. 빈 방향의 말

- 고친 것: `src/lib/graph.ts`의 `sideNote`가 묶기 여부를 받는다. 모듈 그림의 빈 방향은 다음과 같이 적는다.

  | 그림 | 왼쪽 | 오른쪽 |
  |---|---|---|
  | 파일 | "이 파일을 가져오는 파일을 찾지 못함" | "이 파일이 가져오는 모듈을 찾지 못함" |
  | 폴더로 묶음 | "이 폴더를 가져오는 파일을 찾지 못함" | "이 폴더가 가져오는 모듈을 찾지 못함" |

  호출 그림과 타입 그림의 말은 그대로다.
- 시험
  - vitest가 네 말과 호출 그림의 말이 그대로인 것을 본다.
  - e2e가 네 말을 모두 본다: util.rs 오른쪽, core/ 오른쪽, app.rs 왼쪽, src/ 왼쪽.
  - 말 상자 안에 글이 다 드는지는 이미 있는 검사가 보고 통과했다.

### 3. 가운데 파일이 지워졌을 때, 화면 끝까지

- e2e(Rust)에 걸음을 더했다.
  - util.rs 그림을 연 채 시험 단계의 python `os.remove`로 `$E2E_REPO/src/core/util.rs` 하나를 지운다.
  - 손대지 않아도 1.0초 안에 "시작한 파일 「util.rs」이(가) 사라졌습니다"가 뜬다.
  - 그것을 가져오던 types.rs의 그림을 다시 열면 util.rs 노드가 없다.
- **이 걸음에서 찾은 결함**
  - 처음 돌렸을 때 types.rs의 오른쪽에 "밖 1개"가 섰다. 펴 보니 지워진 `src/core/util.rs`였다. rust-analyzer는 `mod.rs`의 `pub mod util;`이 남아 있어 `super::util`을 그 경로로 계속 답한다. `repo.Locate`는 없는 파일이라 받지 않았고, 그래서 "밖"으로 그려졌다.
  - 고친 것(`modMissing`): 연 폴더 안을 가리키지만 확인되지 않는 답은 간선도 밖도 아니다(검토 2차에서 "그 자리에 아무것도 없는 답"으로 좁혔다). 답이 없는 것으로 다룬다. 그 파일은 "풀리지 않음"이 되어, 모듈 파일이 다시 생기면 다시 묻는다.
  - 고친 뒤 types.rs의 오른쪽은 "이 파일이 가져오는 모듈을 찾지 못함"이다.
  - **양성 대조**(`TestModulesRealDisk`, Rust와 Python): 규칙(`modDropMissing`)을 끄면 지운 파일(src/e.rs, pkg/m6.py)이 가져오던 쪽의 오른쪽에 밖 노드로 돌아온다. 켜면 없다.
- `internal/lsp/modprobe_test.go` 머리에 무엇을 재는 시험이고 언제 돌리는지 적었다.

### 시험 하나의 기대를 넓힌 것

- TMPDIR 없이 `-count=3`으로 돌릴 때 `TestModulesIndexFake`가 두 번 실패했다. c.rs를 물은 횟수가 기대한 2가 아니라 1이었다.
- 까닭: 첫 질문이 색인을 띄우므로, 색인이 c.rs를 먼저 물으면 c.rs 오른쪽은 색인에서 나와 따로 묻지 않는다. 어느 쪽이 먼저인지는 경합이고, 시험의 기대가 한쪽만 맞다고 박아 두었다. 코드의 결함이 아니다.
- 고친 것: 색인이 파일마다 꼭 한 번 묻고, a.rs와 c.rs만 오른쪽 때문에 한 번 더 물을 수 있는 것으로 단언한다. 한 파일 변경 뒤에는 그 파일만 한 번 더 묻는다는 단언과 대조는 그대로다.
- 고친 뒤 가짜 서버 시험을 `-count=30`, `-race -count=5`로 돌려 통과했다.

### 다시 돌린 결과

검토 2차의 모든 변경을 마친 코드로 다시 돌린 결과는 "검토 2차"의 "다시 돌린 결과"에 있다. 아래는 검토 1차를 마쳤을 때의 결과다.

| 명령 | 결과 |
|---|---|
| `make test` (Go 전체, vitest 78개) | 통과(`.scratch/r1-final2-230816/`) |
| TMPDIR 없이 `go test ./internal/... -count=3` | 처음에는 `TestModulesIndexFake`가 두 번 실패했다(위 "시험 하나의 기대를 넓힌 것"). 고친 뒤 통과(`.scratch/r1-final2-230816/`) |
| `make e2e` (1단계 가·나·제목 띠·1단계 다·관계 그림·모듈 그림) | 모두 PASS(`.scratch/r1-final-230030/`). 그 뒤에 고친 것은 시험 파일 하나라 e2e에 닿지 않는다. 단계마다 하네스를 `kill -9`하고 2초 뒤 남은 언어 서버 0개 |
| `make typo` | PASS. 코드 면의 글꼴, 줄 높이, 여백은 건드리지 않았다 |
| 끝난 뒤 남은 rust-analyzer, ty 프로세스 | 없음 |
| `gofmt -l`, `go vet ./...` | 깨끗함 |

### 화면 사진을 보고 확인한 것

사진은 `.scratch/e2e-modules/r1b-225922/`에 있다.

- `e2e-4a2-r1-gone.png`
  - 코드 면은 "디스크에 없는 파일 src/core/util.rs"이다.
  - 그림 머리에 주황 글씨로 "시작한 파일 「util.rs」이(가) 사라졌습니다"가 있다.
  - 오른쪽은 "이 파일이 가져오는 모듈을 찾지 못함"이다.
  - 옛 왼쪽 노드는 남아 있고, 맨 위 app.rs가 그림 면 위 가장자리에 반쯤 잘려 있다("확인 못 한 것" 7).
- `e2e-4a2-r1-empty-words.png`: src/ 묶은 그림이다. 왼쪽 점선 상자에 "이 폴더를 가져오는 파일을 찾지 못함"이 한 줄로 다 들어 있다. 오른쪽은 core/, net/이다.
- `e2e-4a2-7-python-folder.png`: pkg/ → net/ 간선에는 수가 없고(1), net/ → base/는 3, 밖 1개다.

## 검토 2차 (`docs/briefs/4a2-review-2.md`)

### 1. 없는 파일만 뺀다

- 고친 것
  - `internal/repo/repo.go`에 `Present(rel)`을 더했다. 뿌리(`os.Root`) 안에서 `Lstat`한다. 아무것도 없으면 `false`이고, 파일·폴더·링크(밖으로 가는 링크라도)가 있으면 `true`다. 밖으로 나가는 링크를 지나야 하는 경로는 오류로 준다. 밖을 읽거나 따라가지 않는다.
  - `modMissing`은 답의 경로가 연 폴더 안이고 `Present`가 "아무것도 없음"이라 할 때만 참이다. 그 밖(있는데 `Locate`가 받지 않음, 오류)은 전처럼 "밖" 노드다. 앱 코드에서 서버가 준 경로에 `os.Stat`을 부르지 않는다.
- 시험
  - `TestPresent`(repo): 파일, 폴더, 밖으로 가는 링크는 있음이다. 없는 파일과 없는 폴더 안의 파일은 없음이다. 밖으로 가는 폴더 링크를 지나는 경로와 `..`은 오류다. 대조로 그 링크가 실제로 밖의 파일로 이어지는 것을 보인다.
  - `TestModulesLinkOutFake`(가짜 서버)
    - 연 폴더 안 `lnk.rs`가 폴더 밖 파일로 가는 링크이고, 정의 찾기가 그 링크 경로를 답한다. a.rs의 오른쪽에 "밖 lnk@1"이 서고, 그 밖 노드의 자리는 링크의 경로다.
    - 지워진 `gone.rs`를 가짜가 계속 이름으로 답해도 그림에 나오지 않는다. 대조로 `modDropMissing`을 끄면 밖 노드로 돌아온다.
  - **양성 대조**: 1차의 규칙(`modMissingWide`, "안이고 확인 안 되면 뺌")으로 돌리면 링크의 import가 말없이 사라진다(a.rs 오른쪽 = [b.rs@3]뿐).
  - `TestModulesRealDisk`(지워진 파일과 그 대조)는 그대로 통과했다.
  - `TestModulesRealLinkOut`(실제 서버)
    - rust-analyzer: `use crate::lnk::fl;`(lib.rs에 `pub mod lnk;`)의 답은 링크 경로 `…/repo/src/lnk.rs`다. 그림에는 "밖 lnk@1"로 선다.
    - ty: `from pkg import lnk`의 답은 링크 경로 `…/repo/pkg/lnk.py`다. 그림에는 "밖 lnk@1"과 `pkg/__init__.py`@1로 선다.
    - 두 서버 모두 링크가 가리키는 밖의 경로가 아니라 폴더 안의 링크 경로로 답한다. 한계 표에 적었다.
- **이 시험에서 찾은 결함: 링크 하나가 색인을 멈춘다**
  - 실제 서버 시험을 처음 돌렸을 때 Rust와 Python 모두 색인이 2분 안에 서지 않았다. 왼쪽이 끝없이 "모으는 중"이었다.
  - 까닭: 색인은 목록의 모든 그 언어 파일을 묻는다. 링크 파일은 `repo.Read`가 내주지 않아 서버에 건넬 수 없었고, `prepare`가 실패했다. 이것을 "서버가 준비되지 않음"으로 읽어 그 차례를 버리고 처음부터 다시 돌았다.
  - 고친 것: `fileImports`가 서버에 묻기 전에 `repo.Read`로 읽는다. 읽을 수 없거나 글이 아니면 서버에 묻지 않고 "가져오는 것 없음"으로 둔다. 서버의 준비 상태와 섞이지 않는다.
  - 시험: `TestModulesLinkOutFake`가 링크가 있는 폴더에서 색인이 서는 것(b.rs 왼쪽 = [a.rs@3])을 본다. **양성 대조**: 순서를 잠시 옛 것으로 되돌려 돌리면 "timed out waiting for index built"로 실패했다. 되돌린 뒤 통과했다.
  - 고친 뒤 `TestModulesRealLinkOut`은 3.2초에 통과한다.

### 2. 저절로 바뀐 그림의 보기 위치

- 고친 것(`RelationPanel.svelte`, 호출·타입·모듈 그림이 같이 쓴다)
  - 화면이 디스크 변경이나 모으기 끝으로 다시 물은 답을 넣기 직전에 `unattended()`를 부른다(`App.svelte`의 `relRefresh`). 그 순간 모든 노드(펴기 단추 포함)가 그림 면 안에 있었는지 기억한다.
  - 다음 그리기에서, 기억한 것이 "전체가 보였음"이면 "맞춤"과 같은 `fit()`을 한다. 새로 연 그림과 같은 모습이다.
  - 일부만 보이던 때(읽는 사람이 키우거나 옮김)는 지금처럼 새 노드만 따라 옮기고 크기는 그대로다.
  - 읽는 사람이 한 일(펴기, 고르기, 뒤로·앞으로, 새 가운데)의 따라 옮기기는 그대로다. 끄는 동안에는 맞추지 않는다.
- 시험(e2e 모듈, `tools/e2e/modules_steps.json`)
  - util.rs 그림 전체가 보일 때 `src/net/mod.rs`에 줄을 더한다. 왼쪽이 넷이 되면 네 노드와 오른쪽 말이 모두 그림 면 안에 있다. 줄을 빼 셋이 되어도 셋 모두 안에 있다.
  - **양성 대조**: 고친 것을 끄고(`setAutoFit(false)`) 같은 걸음을 하면 넷일 때 app.rs가 면 밖이다(`ctrlAfterAdd`, 사진 `e2e-4a2-r2-control.png`).
  - 일부만 보던 때: 2.2배로 키워 일부만 보이게 한 뒤 줄을 더하면, 배율이 그대로다(2.70 → 2.70).
- 시험(e2e 관계, 호출 그림)
  - leaf의 호출 그림에서 low를 편 뒤 맞춤으로 전체를 보이게 한다. 다른 파일에 부르는 함수를 더하면 spare2가 생긴 뒤에도 모든 노드가 그림 면 안에 있다.
- 사진을 직접 보고 확인한 것(`.scratch/e2e-modules/r2a-232026/`)
  - `e2e-4a2-5-added.png`: 가져오는 파일 넷(app.rs, types.rs, client.rs, mod.rs)이 모두 온전히 보인다. 맨 위 app.rs도 잘리지 않았다. 그림은 새로 연 때처럼 조금 작아졌다.
  - `e2e-4a2-r1-gone.png`: "시작한 파일 「util.rs」이(가) 사라졌습니다"와 함께 왼쪽 셋이 모두 온전히 보인다. 1차 사진의 반쯤 잘린 app.rs는 없다.

### 다시 돌린 결과

검토 2차의 모든 변경을 마친 코드로 돌렸다(`.scratch/r2-final-232251/`).

| 명령 | 결과 |
|---|---|
| `make test` (Go 전체, vitest 78개) | 첫 번에는 `internal/core`의 `TestTrustReachesOutsideTheFolder/member_of_a_parent_workspace`가 "workspace changed"로 한 번 실패했다(`test.log`). 이번에 건드리지 않은 시험이고, 모듈 색인을 부르지 않는다. 같은 시험만 `-count=3`으로 다시 돌리니 통과했고, `make test`를 다시 돌리니 모두 통과했다(`test2.log`). 우연히 일어나는 실패로 보이지만 원인은 확인하지 못했다 |
| TMPDIR 없이 `go test ./internal/... -count=3` | 통과(`notmpdir.log`) |
| `make e2e` (1단계 가·나·제목 띠·오버레이·관계 그림·모듈 그림) | 모두 PASS(`e2e.log`). 단계마다 하네스를 `kill -9`하고 2초 뒤 남은 언어 서버 0개 |
| `make typo` | PASS. 코드 면의 글꼴, 줄 높이, 여백은 건드리지 않았다 |
| 끝난 뒤 남은 rust-analyzer, ty 프로세스 | 없음 |
| `gofmt -l`, `go vet ./...` | 깨끗함 |

### 바꾼 파일

- `internal/repo/repo.go`(`Present`), `internal/repo/repo_test.go`(`TestPresent`)
- `internal/lsp/modules.go`: `modMissing`을 좁힘, `modMissingWide`, `fileImports`가 서버에 묻기 전에 읽음
- `internal/lsp/modules_test.go`(`TestModulesLinkOutFake`), `internal/lsp/modules_real_test.go`(`TestModulesRealLinkOut`), `internal/lsp/fake_test.go`(가짜가 `gone…` 이름은 지워져도 답함)
- `frontend/src/components/RelationPanel.svelte`(`unattended`, `setAutoFit`), `frontend/src/App.svelte`(`relRefresh`가 `unattended()`를 부름)
- `tools/e2e/modules_steps.json`, `tools/e2e/relations_steps.json`
