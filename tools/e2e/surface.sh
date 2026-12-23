#!/bin/zsh
# End-to-end for the code surface of slice 1 f: many errors on one another, the
# dots of what is typeset or folded, the hover box when the pointer leaves, when
# the file changes and when the text is made to hold the screen up, letters that
# cannot be seen, keys after a button went off, and pictures that take long. On
# the real Go core (tools/harness) in an off-screen WKWebView; what a language
# server says is made up in the page. tools/e2e/surface.py makes the folder.
# SCREEN_DIST=<folder> takes another built screen.
# Output: .scratch/e2e-surface/<run>/ (never deleted).
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-run-$(date +%Y%m%d-%H%M%S)}
OUT=$ROOT/.scratch/e2e-surface/$RUN
mkdir -p $OUT/tmp $OUT/mc
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc

go build -o $OUT/harness $ROOT/tools/harness &
BPID=$!
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive $ROOT/tools/webdrive/drive.swift
wait $BPID
python3 $ROOT/tools/e2e/surface.py $OUT ${@:2} && ok=1 || ok=0
[[ $ok == 1 ]] && echo "e2e-surface: PASS -> $OUT" || { echo "e2e-surface: FAIL -> $OUT"; exit 1; }
