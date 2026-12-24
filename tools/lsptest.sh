#!/bin/zsh
# Runs the tests of internal/lsp in parts side by side: one after another they
# take longer than the ten minutes go test allows.
# usage: lsptest.sh <new output folder> [parts]
set -u
cd "$(dirname "$0")/.." || exit 1
mkdir -p "$1" || exit 1
out=$(cd "$1" && pwd)
parts=${2:-5}

go test -list '^Test' ./internal/lsp > "$out/list.txt" || { cat "$out/list.txt"; exit 1; }
total=$(grep -c '^Test' "$out/list.txt")
if [ "$total" -eq 0 ]; then
  echo "lsptest: no tests found"
  exit 1
fi

pids=()
for i in $(seq 1 "$parts"); do
  mine=$(grep '^Test' "$out/list.txt" | awk -v n="$parts" -v i="$i" 'NR % n == i % n' | paste -sd '|' -)
  [ -n "$mine" ] || continue
  mkdir -p "$out/tmp$i"
  TMPDIR="$out/tmp$i" go test -run "^($mine)\$" ./internal/lsp > "$out/part$i.log" 2>&1 &
  pids+=($!)
done

bad=0
for pid in "${pids[@]}"; do
  wait "$pid" || bad=1
done
if [ "$bad" -ne 0 ]; then
  grep -hE '^ *--- FAIL|^panic|_test\.go:[0-9]+:|^FAIL' "$out"/part*.log | head -60
  echo "lsptest: failed, see $out"
  exit 1
fi
echo "ok  	internal/lsp	$total tests in ${#pids[@]} parts"
