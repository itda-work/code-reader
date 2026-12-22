#!/bin/zsh
# The conversation panel on the built screen, with a stand-in for Claude Code
# (tools/fakeclaude), at http:// and wails://. What is tried: tools/e2e/chat.py.
# Nothing here talks to Anthropic; the real Claude Code is in tools/chat/.
#   zsh tools/e2e/chat.sh [run-name]
#   CHAT_DIST=<folder>  another built screen; CHAT_BASE=<folder>  an older one
#                       whose picture must be the same with the panel closed
# Output: .scratch/e2e-chat/<run>/ (never deleted).
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-run-$(date +%Y%m%d-%H%M%S)}
OUT=$ROOT/.scratch/e2e-chat/$RUN
mkdir -p $OUT/tmp $OUT/mc
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc
cd $ROOT
go build -o $OUT/harness ./tools/harness
go build -o $OUT/claude ./tools/fakeclaude
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive tools/webdrive/drive.swift
export CHAT_WAILS=$(go list -m -f '{{.Dir}}' github.com/wailsapp/wails/v2)
python3 tools/e2e/chat.py $OUT && echo "e2e-chat: PASS -> $OUT" || { echo "e2e-chat: FAIL -> $OUT"; exit 1; }
