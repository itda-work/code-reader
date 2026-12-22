#!/bin/zsh
# The built app carries the release policy (internal/webpolicy) and nothing of
# the one for `wails dev`. Reads the texts in the program file; the control is
# the same program built with the dev tag, in which the dev policy is found.
#   zsh tools/e2e/release_policy.sh <program> [run-name]
# Output: .scratch/release-policy/<run>/ (never deleted).
set -eu
ROOT=${0:A:h:h:h}
APP=${1:A}
OUT=$ROOT/.scratch/release-policy/${2:-run-$(date +%Y%m%d-%H%M%S)}
mkdir -p $OUT/tmp
export TMPDIR=$OUT/tmp/
# the framework is what the Wails CLI adds to its own builds
(cd $ROOT && CGO_LDFLAGS="-framework UniformTypeIdentifiers" go build -tags dev -o $OUT/dev-build .)
count() { LC_ALL=C grep -a -c -F -- "$1" "$2" || true }
DEV="ws://wails.localhost:*"
BASE="default-src 'none'; style-src 'self'; style-src-elem"
echo "dev policy in: app $(count $DEV $APP), dev build (control) $(count $DEV $OUT/dev-build)"
echo "policy in:     app $(count $BASE $APP), dev build $(count $BASE $OUT/dev-build)"
if [[ $(count $DEV $APP) == 0 && $(count $DEV $OUT/dev-build) != 0 && $(count $BASE $APP) != 0 ]]; then
  echo "release-policy: PASS"
else
  echo "release-policy: FAIL"; exit 1
fi
