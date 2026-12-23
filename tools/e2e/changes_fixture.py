"""The made-up folders of tools/e2e/changes.py: a repository with one commit,
and what "the agent" does to it in three goes."""
import os
import subprocess
from pathlib import Path

EVIL = "<img src=x onerror=window.__pwned=1>"
OLD_POT = '''//! A pot.

pub struct Pot {
    cups: u32,
}

impl Pot {
    /// Fills the pot.
    pub fn fill(&mut self, n: u32) -> bool {
        if n > 8 {
            return false;
        }
        self.cups = n;
        true
    }

    pub fn pour(&mut self) -> u32 {
        self.cups = self.cups.saturating_sub(1);
        self.cups
    }

    /// Nobody asks this any more.
    pub fn is_cold(&self) -> bool {
        self.cups == 0
    }
}

pub fn brew(minutes: u32) -> u32 {
    minutes * 60
}
'''
NEW_POT = (OLD_POT
           .replace("if n > 8 {", "if n >= MAX {")
           .replace("    /// Nobody asks this any more.\n    pub fn is_cold(&self) -> bool {\n        self.cups == 0\n    }\n", "    // SAFETY: made up\n    pub fn left(&self) -> u32 {\n        self.cups\n    }\n")
           .replace("pub struct Pot {", "const MAX: u32 = 8;\n\npub struct Pot {")
           .replace("minutes * 60", "minutes.max(1) * 60"))
OLD = {
    "src/pot.rs": OLD_POT,
    "src/unix.rs": "fn a() {}\n",
    "py/tea.py": '"""Tea."""\n\n\nclass Tea:\n    def name(self):\n        return "green"\n\n    def strong(self):\n        return False\n',
    "py/gone.py": "def nobody():\n    return 0\n",
    "docs/notes.md": "\n".join(f"line {i}" for i in range(1, 41)) + "\n",
    "run.sh": "echo tea\n",
    "Cargo.lock": "version = 3\n",
    "leaf.bin": b"\0\1\2",
    "tests/test_tea.py": "def test_tea():\n    assert True\n",
}
NEW = {
    "src/pot.rs": NEW_POT,
    "src/unix.rs": "fn a() {}\r\n",
    "py/tea.py": OLD["py/tea.py"].replace("return False", "return len(self.name()) > 3  # 진하게"),
    "docs/notes.md": OLD["docs/notes.md"].replace("line 20\n", "line twenty\n"),
    "Cargo.lock": "version = 4\n",
    "leaf.bin": b"\0\1\2\3",
    "tests/test_tea.py": "def test_tea():\n    assert 1 + 1 == 2\n",
    f"docs/{EVIL}.md": f"{EVIL}\n<script>window.__pwned = 2</script>\n\u202eright to left\n",
    "src/evil.rs": f'struct Tag<const S: &\'static str>;\n\nimpl Tag<"{EVIL}"> {{\n    fn say() -> &\'static str {{ "<b>bold</b>" }}\n}}\n',
}


def git(root: Path, *args: str, at: int | None = None) -> str:
    """at: the time a commit gets, so that a list of them has one order"""
    # gc would go on in the background after a large commit, in the way of what is timed
    env = {**os.environ, "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1"}
    if at is not None:
        env["GIT_AUTHOR_DATE"] = env["GIT_COMMITTER_DATE"] = f"{at} +0900"
    return subprocess.run(["git", "-C", str(root), "-c", "user.name=A &amp; B", "-c", "user.email=agent@example.invalid",
                           "-c", "gc.auto=0", *args],
                          env=env, check=True, capture_output=True, text=True).stdout.strip()


def put(root: Path, files: dict):
    for name, text in files.items():
        p = root / name
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_bytes(text if isinstance(text, bytes) else text.encode())


def edit(root: Path, name: str, old: str, new: str):
    p = root / name
    s = p.read_text()
    assert old in s, (name, old)
    p.write_text(s.replace(old, new, 1))


def start(root: Path, files: dict):
    root.mkdir()
    put(root, files)
    git(root, "init", "-q", "-b", "main")
    git(root, "add", "-A")
    git(root, "commit", "-qm", "Start")


def first(root: Path):
    """The folder, and what the agent changed in it before anybody looked."""
    start(root, OLD)
    os.symlink("notes.md", root / "docs/latest")
    git(root, "add", "-A")
    git(root, "commit", "-qm", f"Pour {EVIL}")
    put(root, NEW)
    os.chmod(root / "run.sh", 0o755)
    os.remove(root / "py/gone.py")
    os.remove(root / "docs/latest")
    os.symlink("../../outside.txt", root / "docs/latest")


def second(root: Path):
    """The pot is changed again, and all of it is committed."""
    edit(root, "src/pot.rs", "if n >= MAX {", "if n >= MAX || n == 0 {")
    git(root, "add", "-A")
    git(root, "commit", "-qm", "Second go")


def third(root: Path):
    """One change taken back, a new declaration out again, a new file."""
    edit(root, "src/pot.rs", "minutes.max(1) * 60", "minutes * 60")
    edit(root, "src/pot.rs", "    // SAFETY: made up\n    pub fn left(&self) -> u32 {\n        self.cups\n    }\n", "")
    put(root, {"src/aaa.rs": "pub fn late() -> u32 {\n    1\n}\n"})
    git(root, "add", "-A")


def many(root: Path, n: int):
    start(root, {"README.md": "# made up\n"})
    put(root, {f"src/m{i:05}.rs": f"pub fn f{i}() -> u32 {{\n    {i}\n}}\n" for i in range(n)})


DEEP = "services/payments/internal/reconciliation"


def awkward(root: Path):
    """Names that begin alike and are longer than the panel, a long function, a built file of one line."""
    def files(n: int) -> dict:
        body = "".join(f"    let a{i} = {i * n};\n" for i in range(200))
        js = "".join(f"function f{i}(a,b){{return a+b*{i + n}}};" for i in range(20000))
        deep = {f"{DEEP}/calculate_window_for_{x}_balance.rs": "mod settlement_window_calculator { impl WindowCalculator for SettlementBatchProcessor {\n"
                f"    fn calculate_the_opening_window_of_{x}() {{ {n} }}\n    fn calculate_the_closing_window_of_{x}() {{ {n} }}\n}} }}\n" for x in ("opening", "closing")}
        return {**deep, "dist/app.js": js + "\n", "src/big.rs": f"fn big() {{\n{body}}}\n\nfn two() {{ {n} }}\n"}
    start(root, files(1))
    put(root, files(2))


if __name__ == "__main__":  # changes_fixture.py <go> <folder>, called by the steps
    import sys
    {"second": second, "third": third}[sys.argv[1]](Path(sys.argv[2]))
