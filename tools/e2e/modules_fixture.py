"""Write a small made-up Rust crate and Python package for the module picture
end-to-end test (tools/e2e/modules.sh): files in folders that import each
other, an import on two lines (an edge with two places), an import out of the
folder (the standard library), and relations inside one folder (left out when
grouped by folder).

Usage: modules_fixture.py <dir>
"""
import sys
from pathlib import Path

root = Path(sys.argv[1])
files = {
    "Cargo.toml": '[package]\nname = "modrel"\nversion = "0.1.0"\nedition = "2021"\n',
    "Cargo.lock": 'version = 4\n\n[[package]]\nname = "modrel"\nversion = "0.1.0"\n',
    "src/lib.rs": "//! 모듈 관계 시험용 크레이트.\npub mod app;\npub mod core;\npub mod net;\n",
    "src/core/mod.rs": "pub mod types;\npub mod util;\n",
    "src/core/types.rs": "use super::util;\n\npub fn t() -> u32 {\n    util::u() + 1\n}\n",
    "src/core/util.rs": "// 가장 아래의 도우미\npub fn u() -> u32 {\n    1\n}\n\npub fn twice() -> u32 {\n    u() + u()\n}\n",
    "src/net/mod.rs": "pub mod client;\n",
    "src/net/client.rs": (
        "use crate::core::types;\n"
        "use crate::core::util;\n"
        "use std::collections::HashMap;\n"
        "\n"
        "pub fn c() -> u32 {\n"
        "    let m: HashMap<u32, u32> = HashMap::new();\n"
        "    use crate::core::util::twice;\n"
        "    types::t() + util::u() + twice() + m.len() as u32\n"
        "}\n"
    ),
    "src/app.rs": (
        "use crate::net::client;\n"
        "\n"
        "pub fn run() -> u32 {\n"
        "    use crate::core::util;\n"
        "    client::c() + util::u()\n"
        "}\n"
    ),
    "pkg/__init__.py": "",
    "pkg/base/__init__.py": "",
    "pkg/base/util.py": "def u() -> int:\n    return 1\n",
    "pkg/base/types.py": "from pkg.base import util\n\n\ndef t() -> int:\n    return util.u() + 1\n",
    "pkg/net/__init__.py": "",
    "pkg/net/client.py": (
        "import os\n"
        "from pkg.base import types\n"
        "from pkg.base import util\n"
        "\n"
        "\n"
        "def c() -> int:\n"
        "    from pkg.base.util import u\n"
        "    return types.t() + util.u() + u() + len(os.sep)\n"
    ),
    "pkg/app.py": "from pkg.net import client\n\n\ndef run() -> int:\n    return client.c()\n",
}
for rel, body in files.items():
    p = root / rel
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(body, encoding="utf-8")
