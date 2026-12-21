"""Write a large made-up repository: 20 000 files and one 10 000-line file.

Usage: fixture.py <dir>
"""
import sys
from pathlib import Path

root = Path(sys.argv[1])
n = 0
for a in range(40):
    for b in range(25):
        d = root / f"crates/pkg_{a:02d}/src/mod_{b:02d}"
        d.mkdir(parents=True, exist_ok=True)
        for c in range(20):
            (d / f"item_{c:02d}.rs").write_text(f"pub fn f_{a}_{b}_{c}() -> u32 {{ {c} }}\n")
            n += 1
big = ["//! 지어낸 큰 파일 (크기 시험용).", ""]
i = 0
while len(big) < 9999:
    i += 1
    big += [f"/// 함수 {i}.", f"pub fn big_{i}(x: u32) -> u32 {{", f"    let y = x * {i}; // 곱한다", "    y + 1", "}", ""]
big = big[:9999]
(root / "big.rs").write_text("\n".join(big) + "\n")
# one 3.9 MB line, like a minified bundle (text search on very long lines)
unit = "function a(b){return b+1};"
(root / "web/bundle.min.js").parent.mkdir(parents=True, exist_ok=True)
(root / "web/bundle.min.js").write_text(unit * (3_900_000 // len(unit)) + "\n")
print(n + 2, "files")
