#!/bin/zsh
# Live reload under the content security policy of `wails dev`: the screen from
# a vite server, through the app's middleware built with the dev tag, at the
# address `wails dev` gives the window (wails://wails.localhost:<port>, there
# through Wails' asset server) and at http://. The control is the same page
# under the release policy, where live reload does not work. No window is
# shown and a running `make dev` is not touched.
# Output: .scratch/e2e-dev/<run>/ (never deleted).
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-run-$(date +%Y%m%d-%H%M%S)}
OUT=$ROOT/.scratch/e2e-dev/$RUN
mkdir -p $OUT/tmp $OUT/mc $OUT/repo
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc
printf 'def one() -> int:\n    return 1\n' > $OUT/repo/app.py
WAILS_DIR=$(cd $ROOT && go list -m -f '{{.Dir}}' github.com/wailsapp/wails/v2)
go build -tags dev -o $OUT/harness-dev $ROOT/tools/harness &
B1=$!
go build -o $OUT/harness-release $ROOT/tools/harness &
B2=$!
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive $ROOT/tools/webdrive/drive.swift
wait $B1 && wait $B2

try() { # <name> <dev|release> <drive options…>
  local name=$1 build=$2 vpid hpid port= url=; shift 2
  local out=$OUT/$name
  mkdir -p $out/data
  : > $out/vite.log > $out/harness.log # there before the first look at them
  node $ROOT/tools/e2e/dev_server.mjs $ROOT/frontend $out > $out/vite.log 2>&1 &
  vpid=$!
  for i in {1..200}; do port=$(sed -n 's/^port //p' $out/vite.log); [[ -n $port ]] && break; sleep 0.05; done
  # Wails' scripts need the window's message handler, which only -scheme wails has
  local shell=()
  [[ $name == wails-* ]] && shell=(-wails $WAILS_DIR)
  $OUT/harness-$build $shell -vite http://127.0.0.1:$port -data $out/data $OUT/repo > $out/harness.log 2>&1 &
  hpid=$!
  for i in {1..100}; do url=$(sed -n 's/^listening //p' $out/harness.log); [[ -n $url ]] && break; sleep 0.05; done
  E2E_OUT=$out $OUT/drive "${url}?harness=1" $ROOT/tools/e2e/dev_steps.json -scale 2 -size 1280x800 -out $out -allow-violations "$@" > $out/result.json || true
  kill $hpid $vpid 2>/dev/null || true
  wait $hpid $vpid 2>/dev/null || true
}
try wails-dev dev -scheme wails -host wails.localhost &
try http-dev dev -scheme http &
try wails-release release -scheme wails -host wails.localhost &
wait
python3 - $OUT <<'PY'
import json, sys
fails = []
for name in ("wails-dev", "http-dev", "wails-release"):
    d = json.load(open(f"{sys.argv[1]}/{name}/result.json"))
    s = d["saved"]
    s["updates"] = open(f"{sys.argv[1]}/{name}/vite.log").read().count("hot update asked") or None
    v = sorted({(x["directive"], x["blocked"]) for x in d["violations"]})
    print(name, json.dumps({k: s.get(k) for k in ("page", "updates", "kept", "reloadMs", "restartMs")}), "breaches:", v, d.get("error") or "")
    if not d["ok"]:
        fails.append(f"{name}: {d.get('error')}")
    worked = [s.get(k) is not None for k in ("updates", "reloadMs", "restartMs")]
    if name.endswith("-dev") and not (all(worked) and s.get("kept") and not v):
        fails.append(f"{name}: live reload {worked}, breaches {v}")
    if name.endswith("-release") and (any(worked) or not v):
        fails.append(f"{name}: control: live reload {worked}, breaches {v}")
if fails:
    print("FAIL:\n  " + "\n  ".join(fails)); sys.exit(1)
PY
[[ $? == 0 ]] && echo "e2e-dev: PASS -> $OUT"
