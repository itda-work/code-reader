#!/bin/zsh
# End-to-end for slice 1 c: sticky scopes and text search in a folder not
# trusted, then line-end use counts, inferred types, semantic marks, the
# switches, the symbol path and a disk change, on the real Go core
# (tools/harness) with the real language servers, in an off-screen WKWebView
# (tools/webdrive). Output: .scratch/e2e-overlays/<run>/ (never deleted).
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-run-$(date +%Y%m%d-%H%M%S)}
OUT=$ROOT/.scratch/e2e-overlays/$RUN
mkdir -p $OUT/tmp $OUT/mc $OUT/data $OUT/cargo-home
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc CARGO_HOME=$OUT/cargo-home
export E2E_REPO=$OUT/repo
G=(env GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 git -C $E2E_REPO)
python3 $ROOT/tools/e2e/overlays_fixture.py $E2E_REPO $OUT/outside
$G init -q -b main
$G add -A
$G -c user.name=fixture -c user.email=fixture@example.invalid commit -qm fixture

go build -o $OUT/harness $ROOT/tools/harness
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive $ROOT/tools/webdrive/drive.swift
# the one .js file is there to be searched; no server is to start for it
print -r -- '{"version":1,"languageServers":{"typescript":{"command":"/nonexistent/server"}}}' > $OUT/data/settings.json
: > $OUT/harness.log # there before the first look at it
$OUT/harness -v -confirm yes -dist ${SCREEN_DIST:-$ROOT/frontend/dist} -data $OUT/data $E2E_REPO > $OUT/harness.log 2>&1 &
HPID=$!
trap 'kill $HPID 2>/dev/null || true' EXIT
export E2E_HPID=$HPID E2E_OUT=$OUT
for i in {1..100}; do
  URL=$(sed -n 's/^listening //p' $OUT/harness.log); [[ -n $URL ]] && break; sleep 0.05
done
$OUT/drive "${URL}?harness=1" $ROOT/tools/e2e/overlays_steps.json -scale 2 -size 1280x800 -out $OUT > $OUT/result.json && ok=1 || ok=0
KIDS=($(awk '{print $2}' $OUT/servers-running.txt 2>/dev/null) $(ps -axo ppid=,pid= | awk -v p=$HPID '$1==p {print $2}'))
echo "language server processes before kill -9 of the harness: ${KIDS[*]:-none}"
kill -9 $HPID 2>/dev/null || true
wait $HPID 2>/dev/null || true
python3 - $OUT/result.json <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
print(json.dumps(d.get("saved", {}), ensure_ascii=False, indent=1))
if not d["ok"]:
    print("E2E FAIL:", d.get("error"))
PY
# positive control of the link step: a search that follows links reads the outside file
echo "grep -R (follows links) found the outside word in: $(sed "s|$E2E_REPO/||" $OUT/naive-grep.txt 2>/dev/null | tr '\n' ' ')"
grep -q 'link.txt' $OUT/naive-grep.txt 2>/dev/null || { echo "control failed: grep did not find the word through the link"; ok=0; }
sleep 2
left=0
for k in $KIDS; do ps -p $k > /dev/null 2>&1 && left=$((left+1)); done
echo "of ${#KIDS} language server processes, left 2s after kill -9: $left"
[[ $left == 0 ]] || ok=0
[[ $ok == 1 ]] && echo "e2e-overlays: PASS -> $OUT/result.json" || { echo "e2e-overlays: FAIL -> $OUT/result.json"; exit 1; }
