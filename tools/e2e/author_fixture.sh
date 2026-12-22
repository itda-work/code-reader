#!/bin/zsh
# Write a small made-up Rust repository with three authors for the
# last-author end-to-end test (tools/e2e/author.sh).
#   author_fixture.sh <dir>
set -eu
D=$1
mkdir -p $D/src
as() { # as <name> <mail> <unix time> <message>: commit everything
  env GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_AUTHOR_NAME="$1" GIT_AUTHOR_EMAIL="$2" GIT_COMMITTER_NAME="$1" GIT_COMMITTER_EMAIL="$2" \
    GIT_AUTHOR_DATE="$3 +0000" GIT_COMMITTER_DATE="$3 +0000" git -C $D commit -qam "$4"
}
G=(env GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 git -C $D)
$G init -q -b main
printf '[package]\nname = "demo"\nversion = "0.1.0"\nedition = "2021"\n' > $D/Cargo.toml
printf 'version = 4\n\n[[package]]\nname = "demo"\nversion = "0.1.0"\n' > $D/Cargo.lock
lib() { # lib <helper body> <bump body>
  cat > $D/src/lib.rs <<RS
pub mod other;

pub fn helper() -> u32 {
    $1
}

pub struct Counter {
    pub n: u32,
}

impl Counter {
    pub fn bump(&mut self) -> u32 {
        let step = $2;
        self.n += step;
        self.n
    }
}

pub fn first() -> u32 {
    let total = helper();
    total + helper()
}

pub fn unused() {}
RS
}
printf 'pub fn far() -> u32 {\n    crate::helper()\n}\n' > $D/src/other.rs
printf 'class Box:\n    def size(self):\n        n = 1\n        return n\n\n\ndef after():\n    return 2\n' > $D/box.py
lib 1 1
$G add -A
as '김하나' hana@example.com 1700000000 '처음 만듦'
lib 1 2
as 'Bora Lim' bora@example.com 1710000000 'bump by two'
printf '\npub fn odd() {}\n' >> $D/src/lib.rs
# git itself takes "<" and ">" out of names, so the name is one that would turn
# into a tag if it were ever read as HTML twice, or lose its entities if once
as '&lt;img src=x onerror=window.__pwned=1&gt;' odd@example.com 1720000000 '<b>odd</b>'
