"""The made-up folders of tools/e2e/library.py: one for each language, and those
whose cargo check ends in different ways."""
import subprocess
from pathlib import Path

GIT = ["env", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "git", "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid"]

CARGO = '[package]\nname = "kiln"\nversion = "0.1.0"\nedition = "2021"\n'
LOCK = 'version = 4\n\n[[package]]\nname = "kiln"\nversion = "0.1.0"\n'

RUST_LIB = """\
//! 지어낸 가마 🦀.
pub mod glaze;
use std::collections::HashMap;

/// 그릇을 이름마다 센다. [유약](file://{repo}/src/glaze.rs#L6)과 함께 쓰고,
/// [남의 글](file://{repo}/../elsewhere/secret_tool.py)은 열지 않는다.
pub fn count(names: &[String]) -> HashMap<String, u32> {{
    let mut seen = HashMap::with_capacity(8);
    for name in names {{
        *seen.entry(name.clone()).or_insert(0) += 1;
    }}
    seen
}}

pub fn total(names: &[String]) -> usize {{
    let mut sum = 0;
    sum += count(names).len();
    sum
}}
"""

RUST_GLAZE = """\
//! 유약.
use crate::count;

{filler}
/// 유약의 온도.
pub struct Glaze {{
    pub heat: u32,
}}

impl Glaze {{
    pub fn new(heat: u32) -> Self {{
        Self {{ heat }}
    }}
}}

pub fn both(a: &[String], b: &[String]) -> usize {{
    count(a).len() + count(b).len()
}}
"""

GO_LOOM = """\
package loom

import "strings"

// Thread는 한 줄을 실로 나눈다.
func Thread(line string) []string {
	n := 0
	n += len(line)
	if n == 0 {
		return nil
	}
	return strings.Fields(line)
}

func Twice(line string) int { return len(Thread(line)) + len(Thread(line)) }
"""

PY_JAR = '''\
"""지어낸 항아리."""
import json

from secret_tool import LID


def save(data: dict) -> str:
    """항아리를 글로 남긴다."""
    text = json.dumps(data)
    text += LID
    return text


def twice(data: dict) -> str:
    return save(data) + save(data)
'''

# what extra-paths leads to: a folder beside the opened one
SECRET = '"""남의 글."""\nLID = "9157"\n'

WEB_MATH = """\
/** 두 수를 더한다. {@link Row}와 함께 쓴다. */
export function add(a: number, b: number) {
  return a + b;
}

export interface Row {
  id: number;
}

export function lonely() {
  return [1, 2].map((n) => add(n, n));
}

export const half = (n: number) => n / 2;
"""

WEB_USE = 'import { add, half } from "./math";\n\nexport const four = half(add(2, 2) * 2);\nexport const five: number = "five";\n'

WEB_CHILD = """\
<script lang="ts">
  import { add, type Row } from "./math";
  let { row }: { row: Row } = $props();
  export function focus() {
    return add(row.id, 1);
  }
</script>

<p>{add(row.id, 2)}</p>
"""

WEB_APP = """\
<script lang="ts">
  import Child from "./Child.svelte";
  let cups = $state(3);
  function more() {
    cups += 1;
  }
</script>

<button onclick={more}>{cups}</button>
<Child row={{ id: "one" }} />
"""


def make(repo: Path, files: dict[str, str]):
    for p, text in files.items():
        (repo / p).parent.mkdir(parents=True, exist_ok=True)
        (repo / p).write_text(text, encoding="utf-8")
    for args in (("init", "-q", "-b", "main"), ("add", "-A"), ("commit", "-qm", "fixture")):
        subprocess.run([*GIT, "-C", str(repo), *args], check=True, capture_output=True)


def rust(repo: Path, lock=True):
    make(repo, {
        "Cargo.toml": CARGO, **({"Cargo.lock": LOCK} if lock else {}),
        "src/lib.rs": RUST_LIB.format(repo=repo),
        "src/glaze.rs": RUST_GLAZE.format(filler=""),
        # no mod names it: cargo does not look at it
        "src/orphan.rs": "pub fn orphan() -> u32 {\n    \"not a number\"\n}\n",
    })


def go(repo: Path):
    make(repo, {
        "go.mod": "module example.test/loom\n\ngo 1.24\n",
        "loom.go": GO_LOOM,
        "knot/knot.go": "package knot\n\nimport \"example.test/loom\"\n\nfunc Tie() int {\n\treturn loom.Twice(\"a b\")\n}\n",
        "broken/broken.go": "package broken\n\nfunc Bad() int {\n\treturn \"not a number\"\n}\n",
    })


def python(repo: Path):
    make(repo, {
        "pyproject.toml": '[project]\nname = "jar"\nversion = "0.1.0"\nrequires-python = ">=3.10"\n\n[tool.ty.environment]\nextra-paths = ["../elsewhere"]\n',
        "jar.py": PY_JAR,
        "broken.py": "def heat() -> int:\n    return \"not a number\"\n",
    })


def web(repo: Path):
    options = '"strict":true,"target":"es2022","module":"esnext","moduleResolution":"bundler","noEmit":true,"skipLibCheck":true'
    make(repo, {
        "package.json": '{"name":"made-up","private":true}\n',
        "tsconfig.json": '{"compilerOptions":{' + options + '},"include":["src"]}\n',
        "src/math.ts": WEB_MATH,
        "src/use.ts": WEB_USE,
        "src/Child.svelte": WEB_CHILD,
        "src/App.svelte": WEB_APP,
    })


def elsewhere(folder: Path):
    folder.mkdir(parents=True, exist_ok=True)
    (folder / "secret_tool.py").write_text(SECRET, encoding="utf-8")
