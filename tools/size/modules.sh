#!/bin/zsh
# Size test for the module picture (4 a, second slice): about 2000 files of
# one language. Time to make the index, requests sent, how long a definition
# waited meanwhile, the server's and the core's peak memory, and the time to
# follow one changed file. Built screen, real Go core.
# Usage: modules.sh <run> rust|python [files asked at once]
# Output: .scratch/size-modules/<run>/ (never deleted).
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-run-$(date +%Y%m%d-%H%M%S)}
LANG_=${2:-rust}
PAR=${3:-0}
OUT=$ROOT/.scratch/size-modules/$RUN
mkdir -p $OUT/tmp $OUT/mc $OUT/data $OUT/cargo-home
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc CARGO_HOME=$OUT/cargo-home
REPO=$OUT/repo
G=(env GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 git -C $REPO)
python3 $ROOT/tools/size/modules_fixture.py $REPO $LANG_
$G init -q -b main
$G add -A
$G -c user.name=fixture -c user.email=fixture@example.invalid commit -qm fixture
go build -o $OUT/harness $ROOT/tools/harness
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive $ROOT/tools/webdrive/drive.swift
: > $OUT/harness.log # there before the first look at it
$OUT/harness -modpar $PAR -confirm yes -dist ${SCREEN_DIST:-$ROOT/frontend/dist} -data $OUT/data $REPO > $OUT/harness.log 2>&1 &
HPID=$!
trap 'kill $HPID 2>/dev/null || true' EXIT
export E2E_HPID=$HPID E2E_OUT=$OUT E2E_REPO=$REPO SIZE_LANG=$LANG_
for i in {1..100}; do
  URL=$(sed -n 's/^listening //p' $OUT/harness.log); [[ -n $URL ]] && break; sleep 0.05
done
# peak memory of the harness's children (the language server) while running
( while kill -0 $HPID 2>/dev/null; do
    ps -axo ppid=,rss=,comm= | awk -v p=$HPID '$1==p {print $2, $3}' >> $OUT/rss.txt; sleep 0.25
  done ) &
SPID=$!
STEPS=$ROOT/tools/size/modules_steps.json
[[ $LANG_ == python ]] && STEPS=$OUT/steps.json && sed -e 's#src/g00/f00.rs#pkg/g00/f00.py#g; s#src/g01/f01.rs#pkg/g01/f01.py#g; s#src/g05/f07.rs#pkg/g05/f07.py#g; s#src/g05#pkg/g05#g; s#f07.rs#f07.py#g; s#langs.rust#langs.python#g; s#index.rust#index.python#g; s#use crate::g00::f00;#from pkg.g00 import f00#g' $ROOT/tools/size/modules_steps.json > $STEPS
$OUT/drive "${URL}?harness=1" $STEPS -scale 2 -size 1280x800 -out $OUT > $OUT/result.json && ok=1 || ok=0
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
if os.path.exists(out + "/core-rss.txt"):
    print("core RSS (KB) before the index, after it:", open(out + "/core-rss.txt").read().split())
PY
[[ $ok == 1 ]] && echo "size-modules: PASS -> $OUT/result.json" || { echo "size-modules: FAIL -> $OUT/result.json"; exit 1; }
