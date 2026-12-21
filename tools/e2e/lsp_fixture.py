"""Write a small made-up Rust + Python repository for the language-server
end-to-end test (tools/e2e/lsp.sh).

Usage: lsp_fixture.py <dir>
"""
import sys
from pathlib import Path

root = Path(sys.argv[1])
files = {
    "Cargo.toml": '[package]\nname = "demo"\nversion = "0.1.0"\nedition = "2021"\n',
    "Cargo.lock": 'version = 4\n\n[[package]]\nname = "demo"\nversion = "0.1.0"\n',
    "src/lib.rs": (
        "//! 지어낸 크레이트 🦀 (끝에서 끝 시험용).\n"
        "pub mod shapes;\n"
        "\n"
        "pub fn helper() -> u32 {\n"
        "    1\n"
        "}\n"
        "\n"
        'pub fn first() -> u32 { let _s = "한글🦀"; helper() }\n'
        "\n"
        "pub fn second() -> u32 {\n"
        "    helper() + 1\n"
        "}\n"
        "pub mod spare;\n"
    ),
    # never opened in the screen: the disk-change steps add calls here
    "src/spare.rs": "pub fn spare() -> u32 {\n    0\n}\n",
    "pkg/spare.py": "from pkg.core import helper\n\n\ndef spare() -> int:\n    return 0\n",
    "src/shapes.rs": (
        "/// 도형\n"
        "pub trait Shape {\n"
        "    fn area(&self) -> u32;\n"
        "}\n"
        "\n"
        "pub struct Square;\n"
        "\n"
        "impl Shape for Square {\n"
        "    fn area(&self) -> u32 { crate::helper() }\n"
        "}\n"
    ),
    "pkg/__init__.py": "",
    "pkg/core.py": '"""모듈 🐍."""\n\n\ndef helper() -> int:\n    return 1\n',
    "pkg/use.py": 'from pkg.core import helper\n\n\ndef run() -> int:\n    s = "한글🐍"; return helper() + len(s)\n',
    ".gitignore": "target/\n",
}
for rel, text in files.items():
    p = root / rel
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(text, encoding="utf-8")
