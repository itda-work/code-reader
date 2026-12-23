#!/bin/zsh
# End-to-end for the shell of the screen (1 f): tabs, the side pane, recent
# files, going to a line, the place where one was reading, pictures, the size of
# the letters, ⌘W. On the real Go core (tools/harness) in an off-screen
# WKWebView. tools/e2e/shell.py makes the folder and says what is run.
# tools/e2e/shell_slow.py is the start on a slow disk ("slow" among the names).
# SCREEN_DIST=<folder> takes another built screen.
# Output: .scratch/e2e-shell/<run>/ (never deleted).
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-run-$(date +%Y%m%d-%H%M%S)}
OUT=$ROOT/.scratch/e2e-shell/$RUN
mkdir -p $OUT/tmp $OUT/mc
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc

go build -o $OUT/harness $ROOT/tools/harness &
BPID=$!
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive $ROOT/tools/webdrive/drive.swift
wait $BPID
SLOW=
if (( $# < 2 )) || (( ${${@:2}[(Ie)slow]} )); then
  mkdir -p $OUT/slow
  ln -s ../drive $OUT/slow/drive
  python3 $ROOT/tools/e2e/shell_slow.py $OUT/slow &
  SLOW=$!
fi
python3 $ROOT/tools/e2e/shell.py $OUT ${@:2} && ok=1 || ok=0
[[ -z $SLOW ]] || wait $SLOW || ok=0
[[ $ok == 1 ]] && echo "e2e-shell: PASS -> $OUT" || { echo "e2e-shell: FAIL -> $OUT"; exit 1; }
