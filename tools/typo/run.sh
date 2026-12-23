#!/bin/zsh
# Typography regression: draw spikes/0a-typography/sample.rs on the real code
# surface (built screen + real Go core via tools/harness) in an off-screen
# WKWebView at 1x and 2x, measure with the step 0 a method and compare.
# Measured twice, both gated: doc comments as written, and doc comments
# typeset (only the code lines, cut out and stacked); the minimap is on.
# Output goes to a new folder .scratch/typo/<run>/ (never deleted).
#   zsh tools/typo/run.sh [run-name]
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-run-$(date +%Y%m%d-%H%M%S)}
OUT=$ROOT/.scratch/typo/$RUN
DIST=${SCREEN_DIST:-$ROOT/frontend/dist} # the built screen
PY=$ROOT/.scratch/venv/bin/python
mkdir -p $OUT/tmp $OUT/mc $OUT/data
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc
[[ -x $PY ]] || { echo "python venv missing: see docs/reports/1a-shell-and-code-surface.md (준비)"; exit 2; }
[[ -f $DIST/index.html ]] || { echo "frontend not built: run make frontend"; exit 2; }

go build -o $OUT/harness $ROOT/tools/harness
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive $ROOT/tools/webdrive/drive.swift

$OUT/harness -dist $DIST -data $OUT/data $ROOT/spikes/0a-typography > $OUT/harness.log 2>&1 &
HPID=$!
trap 'kill $HPID 2>/dev/null || true' EXIT
for i in {1..100}; do
  URL=$(sed -n 's/^listening //p' $OUT/harness.log)
  [[ -n $URL ]] && break
  sleep 0.05
done
[[ -n $URL ]] || { cat $OUT/harness.log; exit 1; }
# Without the reference font there is nothing to compare: say so.
python3 - $URL <<'PY' || exit 2
import json, sys, urllib.request
r = urllib.request.urlopen(urllib.request.Request(sys.argv[1] + "api/Typography", data=b"[]", method="POST"))
f = json.load(r)["value"]["font"]
if f["fallback"]:
    print(f"typo: FAIL: the reference font ({f['wanted']}, DroidSansMonoSlashed.ttf) was not found in the app settings, PyCharm, ~/Library/Fonts or /Library/Fonts; {f['family']} would be measured instead")
    sys.exit(1)
print(f"font: {f['file']} from {f['source']}")
PY

specs=()
refs=()
docs=()
for s in 1 2; do
  mkdir -p $OUT/${s}x
  $OUT/drive "${URL}?harness=1" $ROOT/tools/typo/steps.json -scale $s -size 1180x1980 -out $OUT/${s}x > $OUT/${s}x/drive.json || {
    echo "typo: FAIL: the screen at ${s}x: $(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("error"))' $OUT/${s}x/drive.json)"
    exit 1
  }
  $PY -c "import json,sys; d=json.load(open(sys.argv[1])); json.dump(d['saved']['geometry'], open(sys.argv[2],'w')); json.dump(d['saved']['geometryDoc'], open(sys.argv[3],'w'))" \
    $OUT/${s}x/drive.json $OUT/${s}x/geometry.json $OUT/${s}x/geometry-doc.json
  specs+=("$OUT/${s}x/surface.png:$OUT/${s}x/geometry.json:$s")
  docs+=("$OUT/${s}x/surface-doc.png:$OUT/${s}x/geometry-doc.json:$s")
  refs+=("$OUT/${s}x/surface-guides.png:$OUT/${s}x/geometry.json:$s")
done
echo "== with indent guides (reference, not gated)"
$PY $ROOT/tools/typo/measure.py --report-only $OUT/result-guides.json $ROOT/spikes/0a-typography/sample.rs $refs
echo "== glyphs only, doc comments as written, minimap on (gated)"
$PY $ROOT/tools/typo/measure.py $OUT/result.json $ROOT/spikes/0a-typography/sample.rs $specs && plain=0 || plain=$?
echo "== glyphs only, doc comments typeset (code lines only), minimap on (gated)"
$PY $ROOT/tools/typo/measure.py $OUT/result-doc.json $ROOT/spikes/0a-typography/sample.rs $docs && doc=0 || doc=$?
[[ $plain == 0 && $doc == 0 ]]
