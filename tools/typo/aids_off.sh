#!/bin/zsh
# With the reading aids off (doc comments as written, no minimap, no
# wrapping), the screen is the same, pixel for pixel, as the screen built from
# an earlier commit (before the aids existed). Both screens run on the same Go
# core (tools/harness built from the working tree) with the same fixture and
# are photographed in the same off-screen WKWebView; the code surface (above
# the status bar, which gained the aids' switches) is compared.
#   zsh tools/typo/aids_off.sh [run-name] [rev]     rev: default a6f6f40
# Output: .scratch/aids-off/<run>/ (never deleted).
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-run-$(date +%Y%m%d-%H%M%S)}
REV=${2:-a6f6f40}
OUT=$ROOT/.scratch/aids-off/$RUN
DIST=${SCREEN_DIST:-$ROOT/frontend/dist} # the built screen
PY=$ROOT/.scratch/venv/bin/python
mkdir -p $OUT/tmp $OUT/mc $OUT/old
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc
[[ -x $PY ]] || { echo "python venv missing: see docs/reports/1a-shell-and-code-surface.md (준비)"; exit 2; }
[[ -f $DIST/index.html ]] || { echo "frontend not built: run make frontend"; exit 2; }

# the earlier screen, built from the commit with today's node_modules
git -C $ROOT archive $REV frontend | tar -x -C $OUT/old
ln -s $ROOT/frontend/node_modules $OUT/old/frontend/node_modules
(cd $OUT/old/frontend && npx vite build --outDir $OUT/old/dist > $OUT/old/build.log 2>&1)

# one fixture for both (port 9 is never asked: nothing is loaded either way)
G=(env GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 git -C $OUT/repo)
python3 $ROOT/tools/e2e/reading_fixture.py $OUT/repo $OUT/outside 9
$G init -q -b main
$G add -A
$G -c user.name=fixture -c user.email=fixture@example.invalid commit -qm fixture

go build -o $OUT/harness $ROOT/tools/harness
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive $ROOT/tools/webdrive/drive.swift

cat > $OUT/steps.json <<'JSON'
[
 {"label": "ready", "wait": "document.body.dataset.ready === '1' && window.__cr && __cr.state().listing > 0", "timeout": 20000},
 {"label": "aids off where they exist", "eval": "if (__cr.setView) await __cr.setView({ docTypeset: false, minimap: false, wrap: false }); await __cr.open('src/lib.rs'); await new Promise(r => setTimeout(r, 600)); return !!__cr.setView"},
 {"snapshot": "lib-top.png"},
 {"label": "scroll", "eval": "__cr.scrollTo(30); await new Promise(r => setTimeout(r, 400)); return true"},
 {"snapshot": "lib-30.png"},
 {"label": "python", "eval": "await __cr.open('m.py'); await new Promise(r => setTimeout(r, 600)); return true"},
 {"snapshot": "m-py.png"},
 {"label": "prose", "eval": "await __cr.open('README.md'); await new Promise(r => setTimeout(r, 600)); return true"},
 {"snapshot": "readme.png"}
]
JSON

for side in old new; do
  dist=$DIST
  [[ $side == old ]] && dist=$OUT/old/dist
  mkdir -p $OUT/$side/data
  $OUT/harness -dist $dist -data $OUT/$side/data $OUT/repo > $OUT/$side/harness.log 2>&1 &
  HPID=$!
  URL=
  for i in {1..100}; do URL=$(sed -n 's/^listening //p' $OUT/$side/harness.log); [[ -n $URL ]] && break; sleep 0.05; done
  $OUT/drive "${URL}?harness=1" $OUT/steps.json -scale 2 -size 1280x800 -out $OUT/$side > $OUT/$side/result.json || true
  kill $HPID 2>/dev/null || true
  wait $HPID 2>/dev/null || true
done

$PY - $OUT <<'PY'
import json, sys
from pathlib import Path
import numpy as np
from PIL import Image
out = Path(sys.argv[1])
for side in ("old", "new"):
    d = json.loads((out / side / "result.json").read_text())
    if not d.get("ok"):
        print(side, "drive failed:", d.get("error")); sys.exit(1)
ok = True
STATUS = 26 * 2  # the status bar at the bottom (CSS 26 px at 2x) gained switches
for name in ("lib-top.png", "lib-30.png", "m-py.png", "readme.png"):
    a = np.asarray(Image.open(out / "old" / name).convert("RGB")).astype(int)
    b = np.asarray(Image.open(out / "new" / name).convert("RGB")).astype(int)
    if a.shape != b.shape:
        print(name, "size differs", a.shape, b.shape); ok = False; continue
    h = a.shape[0] - STATUS
    diff = np.abs(a[:h] - b[:h]).sum(axis=2) > 0
    n = int(diff.sum())
    print(f"{name}: {n} pixels differ above the status bar ({a.shape[1]}x{h})")
    if n:
        ok = False
        ys, xs = np.where(diff)
        print("  box", xs.min(), ys.min(), xs.max(), ys.max())
        Image.fromarray((diff * 255).astype(np.uint8)).save(out / f"diff-{name}")
print("aids-off:", "SAME" if ok else "DIFFERENT", "->", out)
sys.exit(0 if ok else 1)
PY
