#!/bin/zsh
# End-to-end: the built screen on the real Go core (tools/harness), driven in an
# off-screen WKWebView (tools/webdrive). Opens a made-up repository from the
# recent list, uses the tree, quick open, back/forward, and changes a file on
# disk. Output: .scratch/e2e/<run>/ (never deleted).
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-run-$(date +%Y%m%d-%H%M%S)}
OUT=$ROOT/.scratch/e2e/$RUN
mkdir -p $OUT/tmp $OUT/mc $OUT/data
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc
export E2E_REPO=$OUT/repo
G=(env GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 git -C $E2E_REPO)
python3 $ROOT/tools/e2e/fixture.py $E2E_REPO
$G init -q -b main
$G add -A
$G -c user.name=fixture -c user.email=fixture@example.invalid commit -qm fixture
printf 'untracked\n' > $E2E_REPO/untracked.rs
# seed the recent list so the empty state offers the repository
printf '{"version":1,"reopen":false,"recentRepos":["%s"]}\n' $E2E_REPO > $OUT/data/settings.json

go build -o $OUT/harness $ROOT/tools/harness
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive $ROOT/tools/webdrive/drive.swift
: > $OUT/harness.log # there before the first look at it
$OUT/harness -v -dist ${SCREEN_DIST:-$ROOT/frontend/dist} -data $OUT/data > $OUT/harness.log 2>&1 &
HPID=$!
trap 'kill $HPID 2>/dev/null || true' EXIT
for i in {1..100}; do
  URL=$(sed -n 's/^listening //p' $OUT/harness.log); [[ -n $URL ]] && break; sleep 0.05
done
$OUT/drive "${URL}?harness=1" $ROOT/tools/e2e/steps.json -scale 2 -size 1280x800 -out $OUT > $OUT/result.json && ok=1 || ok=0
python3 - $OUT/result.json <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
print(json.dumps(d.get("saved", {}), ensure_ascii=False, indent=1))
if not d["ok"]:
    print("E2E FAIL:", d.get("error"))
PY
[[ $ok == 1 ]] && echo "e2e: PASS -> $OUT/result.json" || { echo "e2e: FAIL -> $OUT/result.json"; exit 1; }
