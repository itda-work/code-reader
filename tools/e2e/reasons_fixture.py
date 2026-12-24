"""The made-up folders of tools/e2e/reasons.py."""
import re
from pathlib import Path

from changes_fixture import edit, git, put, start

T = 1750000000
MARK = "gave 130 degrees twice"  # of a commit's body: it must not leave the machine
KETTLE = "package kettle\n\n" + "".join(f"func step{i}() int {{\n\treturn {i}\n}}\n\n" + "".join(f"// {i}.{j}\n\n" for j in range(8)) for i in range(25))
POT = '''pub struct Pot {
    cups: u32,
}

pub fn boil(limit: u32) -> u32 {
    limit
}

pub fn pour(cups: u32) -> u32 {
    cups - 1
}

pub fn drain(cups: u32) -> u32 {
    // to the last drop
    let left = cups;
    left - cups
}

pub fn other() -> u32 {
    3
}
'''


def commit(root: Path, minute: int, *message: str):
    git(root, "add", "-A")
    git(root, "commit", "-q", *(x for m in message for x in ("-m", m)), at=T + 60 * minute)


def many(root: Path):
    """One file that is one row, with 25 changes, a very long line and a very long comment."""
    start(root, {"src/kettle.go": KETTLE, "src/other.go": "package kettle\n"})
    s = KETTLE
    for i in range(25):
        s = s.replace(f"\treturn {i}\n", f"\t// why {i}\n\treturn {i} + 1\n")
    put(root, {"src/kettle.go": s.replace("\treturn 6 + 1\n", "\treturn 6 // " + "long " * 80 + "\n"), "src/other.go": "package kettle\n\nvar a = 1\n"})


def back(root: Path):
    """many, with all but the first two changes taken back"""
    p = root / "src/kettle.go"
    s = p.read_text()
    for i in range(2, 25):
        s = re.sub(rf"\t// why {i}\n\treturn {i}\b[^\n]*\n", f"\treturn {i}\n", s)
    p.write_text(s)


def job(root: Path):
    """The base, two commits after it, and work that is not committed."""
    start(root, {"src/pot.rs": POT, "src/moved.rs": "pub fn a() -> u32 {\n    // an old reason\n    let from_long_ago = 41;\n    let more = from_long_ago + 1;\n    let most = more * 2;\n    most - from_long_ago\n}\n\npub fn b() -> u32 {\n    7\n}\n"})
    edit(root, "src/pot.rs", "    limit\n", "    limit.min(100)\n")
    put(root, {"tests/pot_test.rs": "#[test]\nfn never_over_100() {\n    assert_eq!(boil(130), 100);\n}\n"})
    commit(root, 1, "Stop at 100 degrees", f"The sensor {MARK}.\nIt adds up two readings.")
    edit(root, "src/pot.rs", "    cups - 1\n", "    cups.saturating_sub(1)\n")
    commit(root, 2, "Do not pour below zero")


def work(root: Path):
    edit(root, "src/pot.rs", "    3\n", "    // four is what the lid holds\n    4\n")
    edit(root, "src/pot.rs", "    // to the last drop\n    let left = cups;\n    left - cups\n", "    0\n")
    # a body goes to another function, and nobody commits it
    put(root, {"src/moved.rs": "pub fn a() -> u32 {\n    0\n}\n\npub fn b() -> u32 {\n    // an old reason\n    let from_long_ago = 41;\n    let more = from_long_ago + 1;\n    let most = more * 2;\n    most - from_long_ago\n}\n"})


def files(root: Path, n: int):
    start(root, {f"src/m{i:03}.rs": f"pub fn f{i}() -> u32 {{\n    {i}\n}}\n" for i in range(n)})
    base = git(root, "rev-parse", "HEAD")
    put(root, {f"src/m{i:03}.rs": f"pub fn f{i}() -> u32 {{\n    // one more\n    {i} + 1\n}}\n\n#[test]\nfn t{i}() {{\n    f{i}();\n}}\n" for i in range(n)})
    commit(root, 1, "One more", "Each of them.")
    return base
