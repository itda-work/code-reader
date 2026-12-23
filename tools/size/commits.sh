#!/bin/zsh
# Size test for commits and kept texts (brief 3b), on the real Go core: a commit
# that changed 300 of 20,000 files, then what a mark costs with and without a
# text to keep, also when the kept texts are at their limit of 64 MB.
# Output: .scratch/size/<run>/ (never deleted; about 200 MB).
set -eu
ROOT=${0:A:h:h:h}
RUN=${1:-commits-$(date +%Y%m%d-%H%M%S)}
OUT=$ROOT/.scratch/size/$RUN
mkdir -p $OUT/tmp $OUT/mc
export TMPDIR=$OUT/tmp/ CLANG_MODULE_CACHE_PATH=$OUT/mc
go build -o $OUT/harness $ROOT/tools/harness
swiftc -O -module-cache-path $OUT/mc -o $OUT/drive $ROOT/tools/webdrive/drive.swift
PYTHONPATH=$ROOT/tools/e2e python3 $ROOT/tools/size/commits.py $OUT
echo "size-commits -> $OUT"
