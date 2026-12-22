#!/bin/zsh
# The locks of the web view (2 a): drawn text that tries to trust the folder,
# to run scripts, to send requests out and to leave the page, with and without
# each lock, at http:// and at wails://. tools/e2e/lock.py says what is run.
# Output: .scratch/e2e-lock/<run>/ (never deleted).
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-run-$(date +%Y%m%d-%H%M%S)}
OUT=$ROOT/.scratch/e2e-lock/$RUN
mkdir -p $OUT/tmp $OUT/mc $OUT/repo $OUT/other
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc
printf 'def one() -> int:\n    return 1\n\n\nprint(one())\n' > $OUT/repo/app.py
printf '# made up\n' > $OUT/repo/README.md
printf 'made-up secret' > $OUT/other/secret.txt
export LOCK_WAILS=$(cd $ROOT && go list -m -f '{{.Dir}}' github.com/wailsapp/wails/v2)

go build -o $OUT/harness $ROOT/tools/harness
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive $ROOT/tools/webdrive/drive.swift
python3 $ROOT/tools/e2e/lock.py $OUT && ok=1 || ok=0
[[ $ok == 1 ]] && echo "e2e-lock: PASS -> $OUT" || { echo "e2e-lock: FAIL -> $OUT"; exit 1; }
