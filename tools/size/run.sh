#!/bin/zsh
# Size test: a made-up repository with 20 000 files and a 10 000-line file,
# opened in the built screen on the real Go core (off-screen web view).
# Targets: tree first screen 1 s, quick open 50 ms per keystroke, big file 300 ms.
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-run-$(date +%Y%m%d-%H%M%S)}
OUT=$ROOT/.scratch/size/$RUN
mkdir -p $OUT/tmp $OUT/mc $OUT/data
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc
REPO=$OUT/repo
G=(env GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 git -C $REPO)
python3 $ROOT/tools/size/fixture.py $REPO
$G init -q -b main
$G add -A
$G -c user.name=fixture -c user.email=fixture@example.invalid commit -qm fixture
python3 -c "import json,sys; s=json.load(open(sys.argv[1])); [x.update(eval=x['eval'].replace('SIZE_REPO', json.dumps(sys.argv[2]))) for x in s if 'eval' in x]; json.dump(s, open(sys.argv[3],'w'))" \
  $ROOT/tools/size/steps.json $REPO $OUT/steps.json
# The steps start from the empty state and time the opening; the app opens only
# folders the user chose, so the repository is in the recent list.
printf '{"version":1,"reopen":false,"recentRepos":["%s"]}\n' $REPO > $OUT/data/settings.json
# Go side alone: time to list the files through the core
go build -o $OUT/harness $ROOT/tools/harness
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive $ROOT/tools/webdrive/drive.swift
: > $OUT/harness.log # there before the first look at it
$OUT/harness -dist ${SCREEN_DIST:-$ROOT/frontend/dist} -data $OUT/data > $OUT/harness.log 2>&1 &
HPID=$!
trap 'kill $HPID 2>/dev/null || true' EXIT
for i in {1..100}; do
  URL=$(sed -n 's/^listening //p' $OUT/harness.log); [[ -n $URL ]] && break; sleep 0.05
done
$OUT/drive "${URL}?harness=1" $OUT/steps.json -scale 2 -size 1280x800 -out $OUT > $OUT/result.json
python3 - $OUT/result.json <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
s = d["saved"]
print(json.dumps(s, ensure_ascii=False, indent=1))
q = s["quick"]
print(f"open->tree {s['open']['ms']:.0f} ms (max main-thread gap {s['open']['maxGapMs']:.0f} ms), files {s['open']['files']}")
print(f"confirm step (Go, inside open->tree): {s['open'].get('confirmMs')} ms for {s['open'].get('candidates')} git names")
print(f"quick open per key: max {max(x['ms'] for x in q):.1f} ms, median {sorted(x['ms'] for x in q)[len(q)//2]:.1f} ms; rank only max {max(x['rankMs'] for x in q):.1f} ms")
print(f"10k-line file {s['big']['ms']:.0f} ms")
for r in s["search"]["runs"]:
    print(f"search {r['q']!r}: first row {r['screenFirstMs']} ms, done {r['screenDoneMs']:.0f} ms on screen; core first {r['coreFirstMs']:.0f} ms, total {r['coreTotalMs']:.0f} ms; {r['matches']} matches{' (more)' if r['more'] else ''}, {r['searched']}/{r['files']} files read")
print(f"search: max main-thread gap {s['search']['maxGapMs']:.0f} ms")
PY
echo "size -> $OUT/result.json"
