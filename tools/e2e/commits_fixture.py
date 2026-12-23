"""The made-up folders of tools/e2e/commits.py."""
import subprocess
from pathlib import Path

from changes_fixture import EVIL, edit, git, put

T = 1750000000  # the first commit; each next one is a minute later
POT = '''//! A pot.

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
}

pub fn brew(minutes: u32) -> u32 {
    minutes * 60
}
'''
TEA = '"""Tea."""\n\n\nclass Tea:\n    def name(self):\n        return "green"\n\n    def strong(self):\n        return False\n'
SECRET = "TOKEN=made-up-"


def commit(root: Path, minute: int, subject: str):
    git(root, "add", "-A")
    git(root, "commit", "-qm", subject, at=T + 60 * minute)


def first(root: Path):
    """Seven commits, one a merge and one from a branch, and work that is not committed.

    fill goes 8, 9, 10 and back to 9: the last ends in what the first ended in,
    and is another change."""
    root.mkdir()
    git(root, "init", "-q", "-b", "main")
    put(root, {"src/pot.rs": POT, "py/tea.py": TEA, "docs/notes.md": "".join(f"line {i}\n" for i in range(1, 41)), ".env": SECRET + "1\n"})
    commit(root, 0, "Start")
    edit(root, "src/pot.rs", "n > 8", "n > 9")
    edit(root, "src/pot.rs", "minutes * 60", "minutes.max(1) * 60")
    edit(root, "py/tea.py", "return False", "return len(self.name()) > 3  # 진하게")
    put(root, {"docs/evil.md": f"{EVIL}\n<script>window.__pwned = 2</script>\n"})
    commit(root, 1, f"Raise the limit {EVIL}")
    edit(root, "src/pot.rs", "n > 9", "n > 10")
    commit(root, 2, "Raise it more")
    git(root, "switch", "-qc", "side")
    edit(root, "docs/notes.md", "line 20\n", "line twenty\n")
    commit(root, 3, "Notes from the side")
    git(root, "switch", "-q", "main")
    edit(root, "src/pot.rs", "n > 10", "n > 9")
    commit(root, 4, "Lower it again")
    git(root, "merge", "-q", "--no-ff", "-m", "Merge the side", "side", at=T + 300)
    edit(root, "src/pot.rs", "minutes.max(1) * 60", "minutes.max(2) * 60")
    commit(root, 6, "Brew longer")
    # not committed
    edit(root, "src/pot.rs", "n > 9 {", f"n > 11 {{ // {EVIL}")
    edit(root, "py/tea.py", '"green"', '"black"')
    put(root, {".env": SECRET + "2\n", "src/cup.rs": "pub fn cup() -> u32 {\n    1\n}\n"})


def second(root: Path):
    """What was read is changed once more; the secret file too."""
    edit(root, "src/pot.rs", "n > 11 {", "n > 12 {")
    put(root, {".env": SECRET + "3\n"})


def third(root: Path):
    edit(root, "src/pot.rs", "self.cups = n;", "self.cups = n.min(12);")


def fourth(root: Path):
    edit(root, "src/pot.rs", "        true\n", "        n > 0\n")


def long(root: Path):
    """104 commits, the last of them two branches side by side and their merge."""
    root.mkdir()
    git(root, "init", "-q", "-b", "main")
    text = lambda i: "pub fn count() -> u32 {\n    %d\n}\n" % i
    # one stream: a git command for each would take a second for every fifty
    data = b"".join(b"commit refs/heads/main\ncommitter A <agent@example.invalid> %d +0900\ndata %d\nstep %03d\nM 100644 inline a.rs\ndata %d\n%s\n"
                    % (T + 60 * i, len("step 000"), i, len(text(i)), text(i).encode()) for i in range(101))
    subprocess.run(["git", "-C", str(root), "fast-import", "--quiet"], input=data, check=True)
    git(root, "reset", "-q", "--hard")
    git(root, "switch", "-qc", "left")
    put(root, {"left.rs": "fn left() {}\n"})
    commit(root, 101, "On the left")
    git(root, "switch", "-qc", "right", "main")
    put(root, {"right.rs": "fn right() {}\n"})
    commit(root, 102, "On the right")
    git(root, "merge", "-q", "--no-ff", "-m", "Both", "left", at=T + 103 * 60)
    git(root, "switch", "-qC", "main")


def moves(root: Path):
    root.mkdir()
    git(root, "init", "-q", "-b", "main")
    pour, call = "def pour():\n    return 'tea'\n", "pour()\n"
    for i, (subject, text) in enumerate((("Start", f"{pour}\n{call}"), ("Call it first", f"{call}\n{pour}"), ("Call it last again", f"{pour}\n{call}"))):
        put(root, {"tea.py": text})
        commit(root, i, subject)


def shallow(root: Path, of: Path):
    subprocess.run(["git", "clone", "-q", "--depth", "2", of.as_uri(), str(root)], check=True, capture_output=True)


if __name__ == "__main__":  # commits_fixture.py <go> <folder>, called by the steps
    import sys
    {"second": second, "third": third, "fourth": fourth}[sys.argv[1]](Path(sys.argv[2]))
