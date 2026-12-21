"""Write a made-up crate for the relation picture size test
(tools/size/relations.sh): `target` is called from 300 modules, and each
caller `c_i` is called by its own `d_i`, so unfolding callers grows the
picture past 500 nodes.

Usage: relations_fixture.py <dir>
"""
import sys
from pathlib import Path

root = Path(sys.argv[1])
n = 300
lib = ["pub fn target() -> u32 {", "    1", "}"]
files = {
    "Cargo.toml": '[package]\nname = "many"\nversion = "0.1.0"\nedition = "2021"\n',
    "Cargo.lock": 'version = 4\n\n[[package]]\nname = "many"\nversion = "0.1.0"\n',
}
for i in range(n):
    lib.append(f"pub mod m{i};")
    files[f"src/m{i}.rs"] = (
        f"pub fn c_{i}() -> u32 {{\n    crate::target() + {i}\n}}\n\n"
        f"pub fn d_{i}() -> u32 {{\n    c_{i}()\n}}\n"
    )
files["src/lib.rs"] = "\n".join(lib) + "\n"
for rel, body in files.items():
    p = root / rel
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(body)
