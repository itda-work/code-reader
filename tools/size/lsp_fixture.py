"""Write a made-up medium Rust crate: 200 files in 10 modules, each file with
structs, a trait impl and functions calling into other files.

Usage: lsp_fixture.py <dir>
"""
import sys
from pathlib import Path

root = Path(sys.argv[1])
MODS, PER = 10, 20


def w(rel, text):
    p = root / rel
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(text, encoding="utf-8")


w("Cargo.toml", '[package]\nname = "medium"\nversion = "0.1.0"\nedition = "2021"\n')
w("Cargo.lock", 'version = 4\n\n[[package]]\nname = "medium"\nversion = "0.1.0"\n')
w(".gitignore", "target/\n")
lib = ["//! 지어낸 중간 크기 크레이트.", "pub mod common;", "pub mod many;"]
# 500 declarations in one file, for scrolling with use counts (slice 1 c);
# each function calls the one before, so every count but the last is 1
many = ["//! 선언 500개.", ""]
for i in range(500):
    body = f"g{i - 1}(x) + 1" if i else "x"
    many += [f"pub fn g{i}(x: u64) -> u64 {{", f"    let y = {body};", "    y", "}", ""]
w("src/many.rs", "\n".join(many))
lib += [f"pub mod m{m:02};" for m in range(MODS)]
w("src/lib.rs", "\n".join(lib) + "\n")
w("src/common.rs", "pub trait Score {\n    fn score(&self) -> u64;\n}\n\npub fn shared(x: u64) -> u64 {\n    x.wrapping_mul(31) ^ 7\n}\n")
for m in range(MODS):
    w(f"src/m{m:02}/mod.rs", "\n".join(f"pub mod f{f:02};" for f in range(PER)) + "\n")
    for f in range(PER):
        nm, nf = (m + 1) % MODS, (f + 3) % PER
        out = [f"//! 모듈 {m} 파일 {f} 🦀", "use crate::common::{shared, Score};", ""]
        for k in range(12):
            out += [
                f"#[derive(Debug, Clone, Default)]",
                f"pub struct Item{k} {{ pub a: u64, pub b: Vec<u64>, pub name: String }}",
                "",
                f"impl Score for Item{k} {{",
                f"    fn score(&self) -> u64 {{ shared(self.a) + self.b.iter().sum::<u64>() + {k} }}",
                "}",
                "",
                f"pub fn work{k}(n: u64) -> u64 {{",
                f"    let item = Item{k} {{ a: n, b: vec![n, n + 1], name: \"한글\".to_string() }};",
                f"    item.score() + crate::m{nm:02}::f{nf:02}::leaf{k}(n)",
                "}",
                "",
                f"pub fn leaf{k}(n: u64) -> u64 {{",
                f"    shared(n + {k})",
                "}",
                "",
            ]
        w(f"src/m{m:02}/f{f:02}.rs", "\n".join(out))
