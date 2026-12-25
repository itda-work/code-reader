#!/bin/zsh
# The real Claude Code of this machine, run through the app's own core. Not
# part of make test or make e2e. What is tried: tools/chat/real.py.
#   zsh tools/chat/real.sh <run-name>         with a made-up model: no login, no cost
#   zsh tools/chat/real.sh <run-name> paid    five questions with the user's login (haiku)
# Output: .scratch/chat/<run>/ (never deleted).
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:?run name}
shift
OUT=$ROOT/.scratch/chat/$RUN
mkdir -p $OUT/tmp
export TMPDIR=$OUT/tmp/
export REAL_CLAUDE=${REAL_CLAUDE:-$HOME/.local/bin/claude}
$REAL_CLAUDE --version
cd $ROOT
go build -o $OUT/harness ./tools/harness
go build -o $OUT/claude ./tools/fakeclaude
cd /   # not in a folder with a CLAUDE.md or settings of its own
(( $# )) || set -- hostile data agents write end trouble talk reader old reasons
python3 $ROOT/tools/chat/real.py $OUT "$@" && echo "chat-real: PASS -> $OUT" || { echo "chat-real: FAIL -> $OUT"; exit 1; }
