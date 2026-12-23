#!/bin/zsh
# End-to-end for slice 1 d: prose wrapping, the minimap, doc comments as
# prose (with code links and nothing ever requested), and the peek, on the
# real Go core (tools/harness) with the real language servers, in an
# off-screen WKWebView (tools/webdrive). A small HTTP server counts every
# request the page makes to the addresses the doc comments name.
# Output: .scratch/e2e-reading/<run>/ (never deleted).
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-run-$(date +%Y%m%d-%H%M%S)}
OUT=$ROOT/.scratch/e2e-reading/$RUN
mkdir -p $OUT/tmp $OUT/mc $OUT/data $OUT/cargo-home
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc CARGO_HOME=$OUT/cargo-home
export E2E_REPO=$OUT/repo E2E_OUT=$OUT

# the request counter: every request is one line in requests.txt
: > $OUT/requests.txt
python3 $ROOT/tools/e2e/reading_counter.py $OUT/requests.txt > $OUT/counter.log 2>&1 &
CPID=$!
for i in {1..100}; do PORT=$(sed -n 's/^port //p' $OUT/counter.log); [[ -n $PORT ]] && break; sleep 0.05; done
[[ -n ${PORT:-} ]] || { echo "counter did not start"; kill $CPID; exit 1; }
export E2E_PORT=$PORT

G=(env GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 git -C $E2E_REPO)
python3 $ROOT/tools/e2e/reading_fixture.py $E2E_REPO $OUT/outside $PORT
$G init -q -b main
$G add -A
$G -c user.name=fixture -c user.email=fixture@example.invalid commit -qm fixture

go build -o $OUT/harness $ROOT/tools/harness
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive $ROOT/tools/webdrive/drive.swift
: > $OUT/harness.log # there before the first look at it
$OUT/harness -v -confirm yes -dist ${SCREEN_DIST:-$ROOT/frontend/dist} -data $OUT/data $E2E_REPO > $OUT/harness.log 2>&1 &
HPID=$!
trap 'kill $HPID $CPID 2>/dev/null || true' EXIT
export E2E_HPID=$HPID
for i in {1..100}; do
  URL=$(sed -n 's/^listening //p' $OUT/harness.log); [[ -n $URL ]] && break; sleep 0.05
done
# the steps read the counter's port from the page's own query string
$OUT/drive "${URL}?harness=1&port=$PORT" ${READING_STEPS:-$ROOT/tools/e2e/reading_steps.json} -scale 2 -size 1280x800 -out $OUT > $OUT/result.json && ok=1 || ok=0
KIDS=($(awk '{print $2}' $OUT/servers-running.txt 2>/dev/null) $(ps -axo ppid=,pid= | awk -v p=$HPID '$1==p {print $2}'))
echo "language server processes before kill -9 of the harness: ${KIDS[*]:-none}"
kill -9 $HPID 2>/dev/null || true
wait $HPID 2>/dev/null || true
# The control, on a page without the content security policy (which would stop
# the requests by itself) and in a folder nobody trusts.
mkdir -p $OUT/data-control
: > $OUT/harness-control.log # there before the first look at it
$OUT/harness -csp off -dist ${SCREEN_DIST:-$ROOT/frontend/dist} -data $OUT/data-control $E2E_REPO > $OUT/harness-control.log 2>&1 &
HPID=$!
URL=
for i in {1..100}; do
  URL=$(sed -n 's/^listening //p' $OUT/harness-control.log); [[ -n $URL ]] && break; sleep 0.05
done
$OUT/drive "${URL}?harness=1" $ROOT/tools/e2e/reading_control.json -scale 2 -size 1280x800 -out $OUT > $OUT/result-control.json || { echo "E2E FAIL: the control run"; ok=0; }
kill -9 $HPID 2>/dev/null || true
wait $HPID 2>/dev/null || true
kill $CPID 2>/dev/null || true
python3 - $OUT/result.json <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
print(json.dumps(d.get("saved", {}), ensure_ascii=False, indent=1))
if not d["ok"]:
    print("E2E FAIL:", d.get("error"))
PY
echo "requests the counter saw (all runs of this test):"; cat $OUT/requests.txt
sleep 2
left=0
for k in $KIDS; do ps -p $k > /dev/null 2>&1 && left=$((left+1)); done
echo "of ${#KIDS} language server processes, left 2s after kill -9: $left"
[[ $left == 0 ]] || ok=0
# nothing loaded: no request before or after pressing the links and pictures
# of the typeset comment, none either without the policy, and the same comment
# as HTML (the positive control) does make requests to the counter
if [[ -f $OUT/count-0.txt && -f $OUT/count-2.txt ]]; then
  c0=$(<$OUT/count-0.txt) c1=$(<$OUT/count-1.txt) c1b=$(<$OUT/count-1b.txt) c2=$(<$OUT/count-2.txt)
  echo "requests: before pressing $c0, after pressing $c1, the same without the policy $c1b, after the innerHTML control $c2"
  [[ $c0 == 0 && $c1 == 0 && $c1b == 0 && $c2 -gt 0 ]] || { echo "E2E FAIL: request counts"; ok=0; }
else
  echo "E2E FAIL: no request counts"; ok=0
fi
# the peek did not show the outside file, which can be read (positive control)
if [[ -f $OUT/outside-read.txt ]]; then
  [[ -s $OUT/outside-read.txt ]] || { echo "E2E FAIL: the outside file could not be read directly"; ok=0; }
fi
[[ $ok == 1 ]] && echo "e2e-reading: PASS -> $OUT/result.json" || { echo "e2e-reading: FAIL -> $OUT/result.json"; exit 1; }
