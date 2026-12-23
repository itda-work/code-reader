#!/bin/zsh
# End-to-end for 1 f on the real language servers and the real cargo: the box
# with type and docs, the source of libraries outside the folder (#18), the same
# name, errors. On the real Go core (tools/harness) in an off-screen WKWebView.
# tools/e2e/library.py makes the folders and says what is run.
#   library.sh [run] [names…]
# CODE_READER_TEST_TSC and CODE_READER_TEST_SVELTESERVER name the servers of
# TypeScript and Svelte; without them it says what was left out.
# The home folder of the core, and so of the servers, is one of the run's own.
# Output: .scratch/e2e-library/<run>/ (never deleted).
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-run-$(date +%Y%m%d-%H%M%S)}
OUT=$ROOT/.scratch/e2e-library/$RUN
mkdir -p $OUT/tmp $OUT/mc
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc

go build -o $OUT/harness $ROOT/tools/harness &
BPID=$!
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive $ROOT/tools/webdrive/drive.swift
wait $BPID
python3 $ROOT/tools/e2e/library.py $OUT ${@:2} && ok=1 || ok=0
[[ $ok == 1 ]] && echo "e2e-library: PASS -> $OUT" || { echo "e2e-library: FAIL -> $OUT"; exit 1; }
