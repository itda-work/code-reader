"""Write a made-up project of about 2000 files for the module picture size
test (tools/size/modules.sh): 40 folders of 50 files, each file importing the
next file in its folder and the same file in the next folder; the first file of
every folder also imports g00/f00, so g00/f00 has about 40 importers.

Usage: modules_fixture.py <dir> rust|python
"""
import sys
from pathlib import Path

root, lang = Path(sys.argv[1]), sys.argv[2]
G, F = 40, 50
files = {}
if lang == "rust":
    files["Cargo.toml"] = '[package]\nname = "big"\nversion = "0.1.0"\nedition = "2021"\n'
    files["Cargo.lock"] = 'version = 4\n\n[[package]]\nname = "big"\nversion = "0.1.0"\n'
    files["src/lib.rs"] = "".join(f"pub mod g{g:02};\n" for g in range(G))
    for g in range(G):
        files[f"src/g{g:02}/mod.rs"] = "".join(f"pub mod f{f:02};\n" for f in range(F))
        for f in range(F):
            uses = [f"use crate::g{g:02}::f{(f + 1) % F:02};", f"use crate::g{(g + 1) % G:02}::f{f:02};"]
            if f == 0 and g != 0:
                uses.append("use crate::g00::f00;")
            files[f"src/g{g:02}/f{f:02}.rs"] = "\n".join(uses) + f"\n\npub fn v{f}() -> u32 {{\n    {f}\n}}\n"
else:
    files["pyproject.toml"] = '[project]\nname = "big"\nversion = "0.1.0"\n'
    files["pkg/__init__.py"] = ""
    for g in range(G):
        files[f"pkg/g{g:02}/__init__.py"] = ""
        for f in range(F):
            uses = [f"from pkg.g{g:02} import f{(f + 1) % F:02}", f"from pkg.g{(g + 1) % G:02} import f{f:02}"]
            if f == 0 and g != 0:
                uses.append("from pkg.g00 import f00")
            files[f"pkg/g{g:02}/f{f:02}.py"] = "\n".join(uses) + f"\n\n\ndef v{f}() -> int:\n    return {f}\n"
for rel, body in files.items():
    p = root / rel
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(body, encoding="utf-8")
print(len(files), "files")
