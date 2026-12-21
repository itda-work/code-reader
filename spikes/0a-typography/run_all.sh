#!/bin/zsh
# 모든 변형을 1배와 2배로 찍고 잰다. 결과는 .scratch/0a/<run>/ 에 새로 쌓인다(지우지 않는다).
# 사용: zsh run_all.sh <run-name>
set -eu
HERE=${0:A:h}
ROOT=${HERE:h:h}
RUN=${1:?run name}
OUT=$ROOT/.scratch/0a/$RUN
BIN=$ROOT/.scratch/snapshot-bin-$RUN
PY=$ROOT/.scratch/venv/bin/python
mkdir -p $OUT $ROOT/.scratch/tmp-$RUN $ROOT/.scratch/swift-mc-$RUN
export TMPDIR=$ROOT/.scratch/tmp-$RUN/ CLANG_MODULE_CACHE_PATH=$ROOT/.scratch/swift-mc-$RUN
swiftc -O -module-cache-path $CLANG_MODULE_CACHE_PATH -o $BIN $HERE/snapshot.swift
$PY $HERE/sync_sample.py
queries=()
for snap in off 10 9.5; do
  for smooth in auto antialiased; do
    for lh in 1.2 19px 23px; do
      for ko in system sdneo pretendard d2; do
        queries+=("snap=$snap&smooth=$smooth&lh=$lh&ko=$ko")
      done
    done
  done
done
for scale in 2 1; do
  $BIN $HERE/index.html $OUT $scale $queries > /dev/null
done
$PY $HERE/measure_snapshots.py $OUT $OUT/measurements.json
