"""Write a small made-up Rust + Python repository for the reading-aids
end-to-end test (tools/e2e/reading.sh): doc comments to typeset, code links,
things to peek at, prose files to wrap.

Usage: reading_fixture.py <dir> <outside-dir> <port>

<port> is where the test's request counter listens: the doc comments name it
in pictures, frames and links that must never be requested.
<outside-dir> gets a Rust file that only a link inside the repository points to.
"""
import os
import sys
from pathlib import Path

root = Path(sys.argv[1])
outside = Path(sys.argv[2])
port = sys.argv[3]
u = f"http://127.0.0.1:{port}"
# a word with no space and an address, each wider than the window: these
# still wrap (anywhere), while Korean words with spaces wrap only at spaces
LONG_WORD = "띄어쓰기없이이어지는아주긴한글낱말" * 12
LONG_URL = "https://example.invalid/" + "segment-0123456789/" * 24

files = {
    "Cargo.toml": '[package]\nname = "demo"\nversion = "0.1.0"\nedition = "2021"\n',
    "Cargo.lock": 'version = 4\n\n[[package]]\nname = "demo"\nversion = "0.1.0"\n',
    "src/lib.rs": (
        "//! 지어낸 크레이트 (읽기 도움 시험용). **굵게**와 `코드`.\n"
        "//!\n"
        f'//! <img src="{u}/a"> ![그림 설명]({u}/b) <script>window.__pwned = 1</script>\n'
        f'//! <iframe src="{u}/d"></iframe> [밖 링크]({u}/c)\n'
        "//!\n"
        "//! [`Thing`]을 보라. 표준의 [Vec]도. [만들기](Thing::make)\n"
        "pub mod ext;\n"
        "pub mod shapes;\n"
        "\n"
        "/// 물건 하나.\n"
        "///\n"
        "/// # 예\n"
        "///\n"
        "/// ```\n"
        "/// # use demo::Thing;\n"
        "/// let t = Thing::make(3);\n"
        "/// ```\n"
        "pub struct Thing {\n"
        "    pub n: u32,\n"
        "}\n"
        "\n"
        "impl Thing {\n"
        "    /// 새로 만든다. 크기는 `n`.\n"
        "    pub fn make(n: u32) -> Thing {\n"
        "        Thing { n }\n"
        "    }\n"
        "}\n"
        "\n"
        "pub fn first() -> u32 {\n"
        "    let a = Thing::make(1);\n"
        "    let b = Thing::make(2);\n"
        "    let v: Vec<u32> = Vec::new();\n"
        "    a.n + b.n + v.len() as u32 + ext::far()\n"
        "}\n"
        "\n"
        "pub fn second() -> u32 {\n"
        "    Thing::make(5).n + shapes::area(2)\n"
        "}\n"
        # room to scroll: the reading-line steps put a line below the blocks at the top
        + "".join(f"\npub fn filler{i}() -> u32 {{\n    {i}\n}}\n" for i in range(30))
        # a use far down the file: a peek opened on the screen's last line
        + "\npub fn far_use() -> u32 {\n    Thing::make(9).n\n}\n"
        # the last block: a paragraph long enough to wrap, a word with no
        # space wider than the window, and a long address
        + "\n/// " + "긴 설명이 이어지는 문단입니다. " * 30 + "\n"
        "///\n"
        f"/// {LONG_WORD}\n"
        "///\n"
        f"/// {LONG_URL}\n"
        "pub fn last_one() -> u32 {\n    0\n}\n"
    ),
    "src/shapes.rs": (
        "/// 넓이.\n"
        "pub fn area(w: u32) -> u32 {\n"
        "    w * 2\n"
        "}\n"
    ),
    "m.py": (
        '"""모듈 설명.\n'
        "\n"
        "둘째 문단은\n"
        "두 줄로 이어진다.\n"
        '"""\n'
        "\n"
        "\n"
        "class Box:\n"
        '    """상자. ``Box`` 와 `Box` 를 말한다."""\n'
        "\n"
        "    def __init__(self, size: int) -> None:\n"
        "        self.size = size\n"
        "\n"
        "\n"
        "def area(w, h):\n"
        '    """넓이를 돌려준다. Box 를 쓰지 않는다.\n'
        "\n"
        "    Args:\n"
        "        w: 너비, ``int``.\n"
        "        h: 높이.\n"
        "\n"
        "    Returns:\n"
        "        `w * h`\n"
        '    """\n'
        "    return w * h\n"
        "\n"
        "\n"
        "BIG = Box(3)\n"
        "\n"
        "\n"
        "def long_doc():\n"
        '    """' + "긴 설명이 이어지는 문단입니다. " * 30 + "\n"
        "\n"
        f"    {LONG_WORD}\n"
        "\n"
        f"    {LONG_URL}\n"
        '    """\n'
        "    return 0\n"
    ),
    "pyproject.toml": '[project]\nname = "demo"\nversion = "0.1.0"\n',
    "README.md": (
        "# 지어낸 안내\n"
        "\n"
        + "긴 문단입니다. " * 60 + "\n"
        "\n"
        "- 목록 항목, " + "이어지는 글 " * 50 + "\n"
        "> 인용, " + "인용하는 글 " * 50 + "\n"
        "\n"
        "끝 줄\n"
        f"{LONG_WORD}\n"
        f"주소 {LONG_URL}\n"
    ),
    "LICENSE": "지어낸 허가서. " * 80 + "\n",
}
for rel, body in files.items():
    p = root / rel
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(body)

outside.mkdir(parents=True, exist_ok=True)
(outside / "ext.rs").write_text("pub fn far() -> u32 {\n    7 // 저장소 밖의 줄\n}\n")
os.symlink(outside / "ext.rs", root / "src" / "ext.rs")
