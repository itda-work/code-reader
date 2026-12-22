#!/bin/zsh
# Size test for the change inbox (brief 3a, test 19), on the real Go core in
# the off-screen web view: 300 changed Rust files, then Python, of about 1,000
# lines split into declarations, a folder of 20,000 files of 5 KB scanned, and single
# large files opened.
# Output: .scratch/size/<run>/ (never deleted; the folders are about 250 MB).
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-changes-$(date +%Y%m%d-%H%M%S)}
OUT=$ROOT/.scratch/size/$RUN
mkdir -p $OUT/tmp $OUT/mc
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc
go build -o $OUT/harness $ROOT/tools/harness
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive $ROOT/tools/webdrive/drive.swift
PYTHONPATH=$ROOT/tools/e2e python3 $ROOT/tools/size/changes.py $OUT
echo "size-changes -> $OUT"
