"""Write the reading-aids size fixture: 10 000-line Rust and Python files with
3 000 lines of doc comments each, and a markdown file of one 200 KB line.

Usage: reading_fixture.py <dir>
"""
import sys
from pathlib import Path

root = Path(sys.argv[1])
(root / "src").mkdir(parents=True, exist_ok=True)
rs = []
for i in range(1000):  # 10 lines each: 3 doc, 6 code, 1 blank
    rs += [
        f"/// 함수 {i}: 값을 `x` 만큼 늘린다. [`big_{(i + 1) % 1000}`] 도 보라.",
        "///",
        f"/// - 첫째 **조건** {i}",
        f"pub fn big_{i}(x: u32) -> u32 {{",
        f"    let y = x * {i};",
        "    let z = y + 1;",
        "    let w = z - 1;",
        "    w + y",
        "}",
        "",
    ]
(root / "src/lib.rs").write_text("\n".join(rs) + "\n")
py = []
for i in range(1000):  # 10 lines each: 3 docstring, 6 code, 1 blank
    py += [
        f"def big_{i}(x):",
        f'    """함수 {i}: 값을 ``x`` 만큼 늘린다.',
        f"    둘째 줄은 `big_{i}` 를 말한다.",
        '    """',
        f"    y = x * {i}",
        "    z = y + 1",
        "    w = z - 1",
        "    v = w + y",
        "    return v",
        "",
    ]
(root / "m.py").write_text("\n".join(py) + "\n")
words = "지어낸 문장이 아주 길게 이어진다 with some English words and `code` too. "
line = (words * (200_000 // len(words.encode()) + 1))
line = line.encode()[:200_000].decode(errors="ignore")
(root / "long.md").write_text(line + "\n")
(root / "pyproject.toml").write_text('[project]\nname = "big"\nversion = "0.1.0"\n')
(root / "Cargo.toml").write_text('[package]\nname = "big"\nversion = "0.1.0"\nedition = "2021"\n')
print("fixture written")
