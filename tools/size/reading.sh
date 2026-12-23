#!/bin/zsh
# Size test for the reading aids: 10 000-line Rust and Python files with
# 3 000 lines of doc comments, and a markdown file of one 200 KB line, opened
# in the built screen on the real Go core (off-screen web view), not trusted
# (no language server). Targets: open 100 ms, no frame over 50 ms.
# After the scroll it waits 3 s and counts the typeset blocks again: the
# parser reaches a far part of the file in the background.
# Output: .scratch/size/<run>/ (never deleted).
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-reading-$(date +%Y%m%d-%H%M%S)}
OUT=$ROOT/.scratch/size/$RUN
mkdir -p $OUT/tmp $OUT/mc $OUT/data
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc
REPO=$OUT/repo
G=(env GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 git -C $REPO)
python3 $ROOT/tools/size/reading_fixture.py $REPO
$G init -q -b main
$G add -A
$G -c user.name=fixture -c user.email=fixture@example.invalid commit -qm fixture
go build -o $OUT/harness $ROOT/tools/harness
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive $ROOT/tools/webdrive/drive.swift
: > $OUT/harness.log # there before the first look at it
$OUT/harness -dist ${SCREEN_DIST:-$ROOT/frontend/dist} -data $OUT/data $REPO > $OUT/harness.log 2>&1 &
HPID=$!
trap 'kill $HPID 2>/dev/null || true' EXIT
for i in {1..100}; do
  URL=$(sed -n 's/^listening //p' $OUT/harness.log); [[ -n $URL ]] && break; sleep 0.05
done
$OUT/drive "${URL}?harness=1" $ROOT/tools/size/reading_steps.json -scale 2 -size 1280x800 -out $OUT > $OUT/result.json
python3 - $OUT/result.json <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
if not d["ok"]:
    print("FAIL:", d.get("error")); sys.exit(1)
s = d["saved"]
print("| 파일 | 줄 | 문서 블록 | 열기 | 40번 뛰며 스크롤 | 프레임 | 50 ms 넘는 프레임 | 가장 긴 프레임 | 타이머 공백 | 미니맵 그리기(최대) |")
print("|---|---|---|---|---|---|---|---|---|---|")
for k in ("rust", "python", "markdown", "rustOff"):
    r = s[k]
    print(f"| {r['path']}{' (끔)' if k == 'rustOff' else ''} | {r['lines']} | {r['docBlocks']} | {r['openMs']:.0f} ms | {r['scrollMs']:.0f} ms | {r['frames']} | {r['framesOver50']} | {r['maxFrameMs']:.0f} ms | {r['maxTimerGapMs']:.0f} ms | {r['minimap']['maxMs']:.1f} ms ({r['minimap']['draws']}번) |")
bad = False
for k in ("rust", "python", "markdown", "rustOff"):
    r = s[k]; lr = r["lastRow"]
    same = lr["number"] is not None and lr["line"] is not None and abs(lr["number"] - lr["line"]) < 1
    bad |= not same
    print(f"{r['path']}{' (off)' if k == 'rustOff' else ''}: last line number at y {lr['number']}, last line at y {lr['line']} ({'same' if same else 'DRIFTED'}); wrapped {r['wrap']}")
for k in ("rust", "python"):
    r = s[k]
    print(f"{r['path']}: typeset blocks right after the last jump {r['atEnd0']}, 3 s later {r['atEnd']['blocks']} (the parser catching up); docStats {json.dumps(r['docStats'])}")
if bad: sys.exit(1)
PY
echo "size-reading -> $OUT/result.json"
