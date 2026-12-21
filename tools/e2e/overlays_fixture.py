"""Write a small made-up Rust + Python repository for the overlays and text
search end-to-end test (tools/e2e/overlays.sh).

Usage: overlays_fixture.py <dir> <outside-dir>

<outside-dir> gets a file that only a link inside the repository points to.
"""
import os
import sys
from pathlib import Path

root = Path(sys.argv[1])
outside = Path(sys.argv[2])

# a long method, so scrolling into it shows the sticky scopes
filler = "".join(f"        let _a{i} = {i};\n" for i in range(60))

files = {
    "Cargo.toml": '[package]\nname = "demo"\nversion = "0.1.0"\nedition = "2021"\n',
    "Cargo.lock": 'version = 4\n\n[[package]]\nname = "demo"\nversion = "0.1.0"\n',
    "src/lib.rs": (
        "//! 지어낸 크레이트 🦀 (덧입히기 시험용).\n"
        "pub mod shapes;\n"
        "pub mod spare;\n"
        "use crate::shapes::{Shape, Square};\n"
        "\n"
        "pub fn helper() -> u32 {\n"
        "    1\n"
        "}\n"
        "\n"
        "pub fn first() -> usize {\n"
        "    let mut total = helper();\n"
        "    let v = vec![1u32, 2];\n"
        "    total += v.len() as u32;\n"
        "    total as usize\n"
        "}\n"
        "\n"
        "pub struct Counter {\n"
        "    pub n: u32,\n"
        "}\n"
        "\n"
        "impl Counter {\n"
        "    pub fn bump(&mut self) -> u32 {\n"
        "        let step = 1;\n"
        + filler +
        "        self.n += step; // 한글 주석 끝\n"
        "        self.n\n"
        "    }\n"
        "}\n"
        "\n"
        "pub fn second() -> u32 {\n"
        "    helper() + Square.area()\n"
        "}\n"
        # review 1: several types on one line get names (line 92 on)
        "\n"
        "pub fn pair() -> (i32, String) { (1, String::new()) }\n"
        "\n"
        "pub fn third(m: Option<u8>, items: &[u32]) -> usize {\n"
        "    let (a, b) = pair();\n"
        "    if let Some(x) = m { let _ = x; }\n"
        "    for (i, v) in items.iter().enumerate() { let _ = (i, v); }\n"
        "    a as usize + b.len()\n"
        "}\n"
    ),
    # one 200 KB line (a minified bundle) with a word only in its middle
    "web/bundle.min.js": "function a(b){return b+1};" * 4000 + "var 한글🦀=0;zebrafind(1);" + "function c(d){return d};" * 4000 + "\n",
    "src/shapes.rs": (
        "use crate::helper;\n"
        "\n"
        "pub trait Shape {\n"
        "    fn area(&self) -> u32;\n"
        "}\n"
        "\n"
        "pub struct Square;\n"
        "\n"
        "impl Shape for Square {\n"
        "    fn area(&self) -> u32 {\n"
        "        helper() + 1\n"
        "    }\n"
        "}\n"
    ),
    # never opened on screen: the disk-change steps add a call here
    "src/spare.rs": "pub fn spare() -> u32 {\n    0\n}\n",
    "pkg/__init__.py": "",
    "pkg/model.py": (
        "class Box:\n"
        "    def __init__(self, size: int) -> None:\n"
        "        self.size = size\n"
        "\n"
        "    def grow(self, by: int) -> int:\n"
        "        total = self.size + by\n"
        "        return total\n"
        "\n"
        "    @classmethod\n"
        "    def unit(cls) -> \"Box\":\n"
        "        return cls(1)\n"
        "\n"
        "\n"
        "def make() -> Box:\n"
        "    b = Box.unit()\n"
        "    return b\n"
    ),
    "pkg/use.py": "from pkg.model import Box\n\n\ndef run() -> int:\n    return Box(2).grow(1)\n",
    "pyproject.toml": '[project]\nname = "demo"\nversion = "0.1.0"\n',
    "notes.txt": "찾기 표본: helper 한글🦀 helper\n",
}
for rel, body in files.items():
    p = root / rel
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(body)
(root / "blob.bin").write_bytes(b"helper\x00\x01\x02helper\n")

outside.mkdir(parents=True, exist_ok=True)
(outside / "secret.txt").write_text("zebracorn only outside\n")
os.symlink(outside / "secret.txt", root / "link.txt")
