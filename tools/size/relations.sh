#!/bin/zsh
# Size test for the relation pictures (4 a): a function called from 300
# places. Time to the first picture and the requests sent to the server, then
# a picture of more than 500 nodes dragged and zoomed while a 16 ms timer
# records the longest main-thread gap. Built screen, real Go core,
# rust-analyzer. Output: .scratch/size-relations/<run>/ (never deleted).
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-run-$(date +%Y%m%d-%H%M%S)}
OUT=$ROOT/.scratch/size-relations/$RUN
mkdir -p $OUT/tmp $OUT/mc $OUT/data $OUT/cargo-home
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc CARGO_HOME=$OUT/cargo-home
REPO=$OUT/repo
G=(env GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 git -C $REPO)
python3 $ROOT/tools/size/relations_fixture.py $REPO
$G init -q -b main
$G add -A
$G -c user.name=fixture -c user.email=fixture@example.invalid commit -qm fixture
go build -o $OUT/harness $ROOT/tools/harness
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive $ROOT/tools/webdrive/drive.swift
: > $OUT/harness.log # there before the first look at it
$OUT/harness -confirm yes -dist ${SCREEN_DIST:-$ROOT/frontend/dist} -data $OUT/data $REPO > $OUT/harness.log 2>&1 &
HPID=$!
trap 'kill $HPID 2>/dev/null || true' EXIT
export E2E_HPID=$HPID E2E_OUT=$OUT
for i in {1..100}; do
  URL=$(sed -n 's/^listening //p' $OUT/harness.log); [[ -n $URL ]] && break; sleep 0.05
done
# peak memory of the harness's children (the language server) while running
( while kill -0 $HPID 2>/dev/null; do
    ps -axo ppid=,rss=,comm= | awk -v p=$HPID '$1==p {print $2, $3}' >> $OUT/rss.txt; sleep 0.25
  done ) &
SPID=$!
$OUT/drive "${URL}?harness=1" $ROOT/tools/size/relations_steps.json -scale 2 -size 1280x800 -out $OUT > $OUT/result.json && ok=1 || ok=0
kill $HPID 2>/dev/null || true
wait $HPID 2>/dev/null || true
wait $SPID 2>/dev/null || true
python3 - $OUT <<'PY'
import json, sys, os
out = sys.argv[1]
d = json.load(open(out + "/result.json"))
print(json.dumps(d.get("saved", {}), ensure_ascii=False, indent=1))
if not d["ok"]:
    print("FAIL:", d.get("error"))
peak = {}
for line in open(out + "/rss.txt") if os.path.exists(out + "/rss.txt") else []:
    kb, name = line.split(None, 1)
    name = os.path.basename(name.strip())
    peak[name] = max(peak.get(name, 0), int(kb))
print("peak RSS:", {k: f"{v/1024:.0f} MB" for k, v in peak.items()})
if os.path.exists(out + "/servers-ready.txt"):
    print("RSS when ready:", open(out + "/servers-ready.txt").read().strip())
PY
[[ $ok == 1 ]] && echo "size-relations: PASS -> $OUT/result.json" || { echo "size-relations: FAIL -> $OUT/result.json"; exit 1; }
