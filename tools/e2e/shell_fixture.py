"""The made-up folder of tools/e2e/shell.py."""
import struct
import subprocess
import zlib
from pathlib import Path

GIT = ["env", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "git", "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid"]


def png(w: int, h: int, rgb=(80, 250, 123)) -> bytes:
    def chunk(kind: bytes, data: bytes) -> bytes:
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))
    row = b"\0" + bytes(rgb) * w
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0)) + chunk(b"IDAT", zlib.compress(row * h)) + chunk(b"IEND", b"")


def functions(name: str, n: int) -> str:
    """Six lines each: the i-th begins on line 6i + 1."""
    return "".join(f"/// Number {i} of the {name}s.\npub fn {name}_{i:03}(cups: u32) -> u32 {{\n    let hot = cups + {i};\n    hot * 2\n}}\n\n" for i in range(n))


def make(repo: Path):
    files = {
        "src/pot.rs": functions("boil", 80),
        "src/cup.rs": functions("fill", 80),
        "src/lid.py": "".join(f"def cover_{i:03}(size: int) -> int:\n    return size + {i}\n\n\n" for i in range(80)),
        "docs/notes.md": "# Notes\n\n" + "Tea is made of leaves and water. " * 20 + "\n",
        # exactly 695 lines
        "core.go": "package core\n\n" + "\n".join(f"var cup{i:03} = {i}" for i in range(3, 696)),
        "web/app.ts": "export const cups = 3;\n",
        "web/panel.svelte": "<script lang=\"ts\">\n  let cups = 3;\n</script>\n<p>{cups}</p>\n",
        "one/mod.rs": "pub fn one() {}\n",
        "two/mod.rs": "pub fn two() {}\n",
        "secret/.env": "KEY=made-up\n",
        **{f"many/f{i:02}.rs": f"pub fn many_{i:02}() {{}}\n" + "// tea\n" * 100 for i in range(1, 15)},
    }
    for p, text in files.items():
        (repo / p).parent.mkdir(parents=True, exist_ok=True)
        (repo / p).write_text(text)
    (repo / "pics").mkdir()
    (repo / "pics/cup.png").write_bytes(png(300, 200))
    (repo / "pics/named.png").write_text("not a picture\n\0\1\2")
    (repo / "pics/drawing.svg").write_text('<svg xmlns="http://www.w3.org/2000/svg" width="9" height="9"><rect width="9" height="9"/></svg>\n')
    git(repo, "init", "-q", "-b", "main")
    git(repo, "add", "-A")
    git(repo, "commit", "-qm", "fixture")


def git(repo: Path, *args: str):
    subprocess.run([*GIT, "-C", str(repo), *args], check=True, capture_output=True)
