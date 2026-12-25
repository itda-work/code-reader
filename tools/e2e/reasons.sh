#!/bin/zsh
# End-to-end for what was written along with a change (3 c), on the real Go core
# (tools/harness) in an off-screen WKWebView, with the keys pressed as the
# keyboard presses them. tools/e2e/reasons.py says what is run.
# Output: .scratch/e2e-reasons/<run>/ (never deleted).
#   reasons.sh <run> [names of runs]
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-run-$(date +%Y%m%d-%H%M%S)}
OUT=$ROOT/.scratch/e2e-reasons/$RUN
mkdir -p $OUT/tmp $OUT/mc
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc
export CHANGES_WAILS=$(cd $ROOT && go list -m -f '{{.Dir}}' github.com/wailsapp/wails/v2)

go build -o $OUT/harness $ROOT/tools/harness &
BPID=$!
go build -o $OUT/claude $ROOT/tools/fakeclaude
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive $ROOT/tools/webdrive/drive.swift
wait $BPID
python3 $ROOT/tools/e2e/reasons.py $OUT ${@:2} && ok=1 || ok=0
[[ $ok == 1 ]] && echo "e2e-reasons: PASS -> $OUT" || { echo "e2e-reasons: FAIL -> $OUT"; exit 1; }
