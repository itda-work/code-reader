"""Write a small made-up Rust crate for the relation pictures end-to-end test
(tools/e2e/relations.sh): a call chain four deep ending in `leaf`, a function
that calls one twice, a call out to the standard library, and a trait with two
implementations. A small Python package beside it (pkg/) for the same
pictures through ty: a call chain with a module-level call, and three classes
in a line.

Usage: relations_fixture.py <dir>
"""
import sys
from pathlib import Path

root = Path(sys.argv[1])
files = {
    "Cargo.toml": '[package]\nname = "rel"\nversion = "0.1.0"\nedition = "2021"\n',
    "Cargo.lock": 'version = 4\n\n[[package]]\nname = "rel"\nversion = "0.1.0"\n',
    "src/lib.rs": "//! 관계 그림 시험용 크레이트 🦀.\npub mod back;\npub mod chain;\npub mod more;\npub mod shapes;\n",
    "src/chain.rs": (
        "// 네 단계로 이어 부르는 함수\n"
        "pub fn top() -> u32 {\n"
        "    mid()\n"
        "}\n"
        "\n"
        "fn mid() -> u32 {\n"
        "    low() + low()\n"
        "}\n"
        "\n"
        "fn low() -> u32 {\n"
        "    leaf()\n"
        "}\n"
        "\n"
        "pub fn leaf() -> u32 {\n"
        "    1\n"
        "}\n"
        "\n"
        "pub fn uses_std() -> usize {\n"
        "    let v = vec![1u32];\n"
        "    let n = v.len();\n"
        "    std::mem::drop(v);\n"
        "    n\n"
        "}\n"
    ),
    # leaf used without a call: as a function pointer in a function, and in a
    # static outside any function
    "src/more.rs": (
        "pub fn spare() -> u32 {\n    2\n}\n\n"
        "pub fn pointer() -> fn() -> u32 {\n    crate::chain::leaf\n}\n\n"
        "pub static LEAF: fn() -> u32 = crate::chain::leaf;\n"
    ),
    "src/shapes.rs": (
        "pub trait Shape {\n"
        "    fn area(&self) -> u32;\n"
        "}\n"
        "\n"
        "pub struct Square;\n"
        "pub struct Circle;\n"
        "\n"
        "impl Shape for Square {\n"
        "    fn area(&self) -> u32 { crate::chain::leaf() }\n"
        "}\n"
        "\n"
        "impl Shape for Circle {\n"
        "    fn area(&self) -> u32 { 2 }\n"
        "}\n"
    ),
    # review 2: coming back to the same file keeps counts, types, marks and
    # folds. Nothing here touches chain.rs, so the pictures above do not change.
    "src/back.rs": (
        "// 되돌아오기 시험용\n"
        "pub struct Counter {\n"
        "    pub n: u32,\n"
        "}\n"
        "\n"
        "impl Counter {\n"
        "    pub fn bump(&mut self) -> u32 {\n"
        "        let mut k = self.n;\n"
        "        k += helper();\n"
        "        let v = vec![k];\n"
        "        v.len() as u32\n"
        "    }\n"
        "}\n"
        "\n"
        "pub fn helper() -> u32 {\n"
        "    1\n"
        "}\n"
        "\n"
        "pub fn caller() -> u32 {\n"
        "    let mut c = Counter { n: 0 };\n"
        "    c.bump() + helper()\n"
        "}\n"
    ),
    "pyproject.toml": '[project]\nname = "rel"\nversion = "0.1.0"\n',
    "pkg/__init__.py": "",
    "pkg/chain.py": (
        '"""네 단계로 이어 부르는 함수 🐍."""\n'
        "\n\n"
        "def top() -> int:\n"
        "    return mid()\n"
        "\n\n"
        "def mid() -> int:\n"
        "    return low() + low()\n"
        "\n\n"
        "def low() -> int:\n"
        "    return leaf()\n"
        "\n\n"
        "def leaf() -> int:\n"
        "    return 1\n"
        "\n\n"
        "app = leaf()\n"
    ),
    "pkg/back.py": (
        "class Counter:\n"
        "    def __init__(self) -> None:\n"
        "        self.n = 0\n"
        "\n"
        "    def bump(self) -> int:\n"
        "        k = self.n + helper()\n"
        "        return k\n"
        "\n"
        "\n"
        "def helper() -> int:\n"
        "    return 1\n"
        "\n"
        "\n"
        "def caller() -> int:\n"
        "    c = Counter()\n"
        "    total = c.bump() + helper()\n"
        "    return total\n"
    ),
    "pkg/shapes.py": (
        "class Base:\n    pass\n\n\n"
        "class Mid(Base):\n    pass\n\n\n"
        "class Square(Mid):\n    pass\n"
    ),
}
for rel, body in files.items():
    p = root / rel
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(body)
