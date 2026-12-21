"""Write a small made-up repository for the end-to-end test.

Usage: fixture.py <dir>
"""
import sys
from pathlib import Path

root = Path(sys.argv[1])
lib = ["//! 지어낸 라이브러리 (끝에서 끝 시험용).", ""]
for i in range(1, 61):
    lib += [f"/// 값 {i}을 돌려준다.", f"pub fn value_{i}() -> u32 {{", f"    {i}", "}", ""]
files = {
    "src/lib.rs": "\n".join(lib) + "\n",
    "src/main.rs": "fn main() {\n    // 시작\n    println!(\"{}\", demo::value_1());\n}\n",
    "py/app.py": '"""앱 모듈."""\n\n\ndef run():\n    """실행한다."""\n    return 1\n',
    "한글 폴더/설명.md": "# 설명\n\n지어낸 문서.\n",
    "README.md": "# demo\n",
    ".gitignore": "target/\n",
    "target/ignored.txt": "ignored\n",
}
for rel, text in files.items():
    p = root / rel
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(text, encoding="utf-8")
(root / "assets").mkdir(exist_ok=True)
(root / "assets/blob.bin").write_bytes(bytes(range(256)) * 4)
(root / "latin1.txt").write_bytes("caf\xe9\n".encode("latin-1"))
