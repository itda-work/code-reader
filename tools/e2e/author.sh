#!/bin/zsh
# End-to-end for last authors: nothing before trust, names after it (without
# holding up the counts), a change on disk, a commit and a reset outside the
# app, the switch, and trust taken back, on the real Go core (tools/harness)
# with the real language server, in an off-screen WKWebView (tools/webdrive).
# Output: .scratch/e2e-author/<run>/ (never deleted).
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-run-$(date +%Y%m%d-%H%M%S)}
OUT=$ROOT/.scratch/e2e-author/$RUN
mkdir -p $OUT/tmp $OUT/mc $OUT/data $OUT/cargo-home $OUT/bin
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc CARGO_HOME=$OUT/cargo-home
export E2E_REPO=$OUT/repo E2E_OUT=$OUT
zsh $ROOT/tools/e2e/author_fixture.sh $E2E_REPO

go build -o $OUT/harness $ROOT/tools/harness &
BPID=$!
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive $ROOT/tools/webdrive/drive.swift
wait $BPID

# The app's git: logs each command, and holds blame until the steps let it go,
# so that "the counts do not wait for git" is seen and not left to luck.
GITBIN=$(whence -p git)
python3 - $OUT $GITBIN <<'PY'
import os, sys
out, git = sys.argv[1:]
with os.fdopen(os.open(out + "/bin/git", os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o755), "w") as f:
    f.write(f"""#!/bin/sh
echo "$*" >> '{out}/git.log'
case " $* " in *' blame '*) while [ ! -e '{out}/go' ]; do sleep 0.05; done;; esac
exec '{git}' "$@"
""")
PY
: > $OUT/harness.log # there before the first look at it
PATH=$OUT/bin:$PATH $OUT/harness -v -confirm yes -dist ${SCREEN_DIST:-$ROOT/frontend/dist} -data $OUT/data $E2E_REPO > $OUT/harness.log 2>&1 &
HPID=$!
trap 'kill $HPID 2>/dev/null || true' EXIT
export E2E_HPID=$HPID
for i in {1..100}; do
  URL=$(sed -n 's/^listening //p' $OUT/harness.log); [[ -n $URL ]] && break; sleep 0.05
done
$OUT/drive "${URL}?harness=1" $ROOT/tools/e2e/author_steps.json -scale 2 -size 1280x800 -out $OUT > $OUT/result.json && ok=1 || ok=0
KIDS=($(awk '{print $2}' $OUT/servers-running.txt 2>/dev/null) $(ps -axo ppid=,pid= | awk -v p=$HPID '$1==p {print $2}'))
kill -9 $HPID 2>/dev/null || true
wait $HPID 2>/dev/null || true
python3 - $OUT/result.json <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
print(json.dumps(d.get("saved", {}), ensure_ascii=False, indent=1))
if not d["ok"]:
    print("E2E FAIL:", d.get("error"))
PY
echo "git commands the app started, by kind:"
sed -E 's/.* (ls-files|rev-parse|blame) .*/\1/' $OUT/git.log | sort | uniq -c
if grep ' blame ' $OUT/git.log | grep -vqE -- '--no-textconv --porcelain [0-9a-f]{40} -- '; then echo "E2E FAIL: a blame without its options"; ok=0; fi
sleep 1
left=0
for k in $KIDS; do ps -p $k > /dev/null 2>&1 && left=$((left+1)); done
gits=$(ps -axo command= | grep -c "^/bin/sh $OUT/bin/git" || true)
echo "of ${#KIDS} processes, left after kill -9: $left; git left: $gits"
[[ $left == 0 && $gits == 0 ]] || ok=0
[[ $ok == 1 ]] && echo "e2e-author: PASS -> $OUT/result.json" || { echo "e2e-author: FAIL -> $OUT/result.json"; exit 1; }
