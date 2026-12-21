# 0a 글꼴 스파이크 (#1)

PyCharm의 코드 면과 WebKit 웹뷰의 글자를 수치로 맞대고, 눈으로 판정할 자료를 만든다.
결과와 판정은 `docs/reports/0a-typography.md`에 있다.

## 파일

| 파일 | 하는 일 |
|---|---|
| `sample.rs` | 지어낸 Rust 예제 79줄. 문서 주석, 일반 주석, 한글 주석, enum, impl, match, 숫자, 문자열 |
| `index.html` | 의존성 없는 비교 페이지. 위쪽 막대에서 칸 폭 맞춤, smoothing, 줄 높이, 한글 대체 글꼴을 바꾼다. 쿼리로도 준다 |
| `sync_sample.py` | `sample.rs`를 `index.html` 안에 다시 넣는다. file:// 페이지는 `sample.rs`를 읽어 오지 못해서다 |
| `snapshot.swift` | WKWebView로 페이지를 그려 PNG로 떨어뜨린다. 화면 캡처 권한이 필요 없다 |
| `measure_lib.py` | 칸 폭, 줄 간격, 획, 한글 폭을 재는 공용 함수 |
| `measure_reference.py` | PyCharm 기준 화면을 잰다 |
| `measure_snapshots.py` | 스냅샷을 같은 방법으로 잰다 |
| `hangul_width.py` | 한글 폭만 따로 재는 첫 판. 같은 계산이 `measure_lib.measure_image`에 들어 있다 |
| `hangul_font_guess.py` | 후보 글꼴로 한글 음절을 그려 기준 화면과 맞대어 대체 글꼴을 추정한다 |
| `run_all.sh` | 변형 72개를 1배, 2배로 찍고 잰다 |
| `compare.py` | 측정 결과를 기준과 나란히 놓고 가까운 순으로 늘어놓는다 |

## 준비

글꼴 파일과 기준 화면은 저장소에 넣지 않는다. 둘 다 저장소 루트의 `.scratch/`에 둔다.

- `.scratch/DroidSansMonoSlashed.ttf`: PyCharm 앱 번들의 `Contents/jbr/Contents/Home/lib/fonts/`에 있다. Finder에서 복사해 둔다.
- `.scratch/pycharm-reference.png`: 재기에만 쓴다. 눈으로 보는 데는 필요 없다.
- 파이썬 도구: `.scratch/venv`에 pillow, numpy, fonttools.

```sh
UV_CACHE_DIR=.scratch/uv-cache uv venv .scratch/venv
VIRTUAL_ENV=.scratch/venv UV_CACHE_DIR=.scratch/uv-cache uv pip install pillow numpy fonttools
zsh spikes/0a-typography/run_all.sh run-$(date +%H%M)   # 스냅샷과 측정
.scratch/venv/bin/python spikes/0a-typography/compare.py .scratch/0a/<run>/measurements.json
```

## 눈으로 판정하기

판정은 사람이 한다. 같은 `sample.rs`를 PyCharm과 Safari에 나란히 띄운다.

1. 페이지를 Safari로 연다. 글꼴을 상대 경로로 읽으니 저장소 루트에서 정적 서버를 띄우는 편이 확실하다.

   ```sh
   python3 -m http.server 8765 --bind 127.0.0.1    # 저장소 루트에서
   open -a Safari "http://127.0.0.1:8765/spikes/0a-typography/index.html?snap=off&smooth=auto&lh=23px&ko=sdneo"
   ```

   쿼리 값은 보고서의 "가장 가까운 변형"을 쓴다. 막대에서 값을 바꾸면 주소도 따라 바뀐다.
   `open -a Safari spikes/0a-typography/index.html?...`처럼 파일로 열어도 되지만, 글꼴이 안 올라오면
   (숫자 0에 빗금이 없으면) 서버로 연다.
2. PyCharm에서 `spikes/0a-typography/sample.rs`를 연다. 설정은 기준과 같다(Droid Sans Mono Slashed 16, 줄 간격 1.2).
3. 두 창을 **같은 모니터**에 나란히 놓는다. 기준 화면은 1배 모니터에서 찍혔다. 2배 모니터에서는 둘 다 2배로 보이니 그대로 비교하면 된다. 다만 두 창을 서로 다른 배율의 모니터에 두면 비교가 되지 않는다.
4. Safari는 확대가 100%인지 본다(⌘0). 볼 것: 같은 열의 글자가 세로로 맞는지, 한글이 섞인 줄의 뒤쪽 글자 위치, 획 굵기, 줄 사이 간격.
