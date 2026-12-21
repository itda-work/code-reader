package lsp

// Made-up samples for the module picture (4 a, second slice). The line
// numbers in the comments are what the tests expect as places.

func modShapesRust() map[string]string {
	return map[string]string{
		"Cargo.toml": "[package]\nname = \"shapes\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[features]\nnever = []\n",
		"Cargo.lock": "version = 4\n\n[[package]]\nname = \"shapes\"\nversion = \"0.1.0\"\n",
		"src/lib.rs": `pub mod a;
pub mod b;
pub mod c;
pub mod d;
pub mod e;
pub mod relay;
macro_rules! make_mod { ($n:ident) => { pub mod $n { pub fn g() -> u32 { crate::e::fe() } } }; }
make_mod!(made);

pub fn top() -> u32 {
    0
}
pub mod f;
`,
		// a module brought in by use and then named in code: the place is the use
		"src/f.rs": "use crate::a::sib;\n\npub fn ff() -> u32 {\n    sib::fs() + crate::a::sib::fs()\n}\n",
		// mod.rs
		"src/a/mod.rs": `pub mod inner;
pub mod sib;

pub fn fa() -> u32 {
    1
}
`,
		// relative paths: super, self, crate
		"src/a/inner.rs": `use super::fa;
use super::sib::fs;
use self::deep::fdeep;

mod deep {
    pub fn fdeep() -> u32 {
        0
    }
}

pub fn fi() -> u32 {
    fa() + fs() + fdeep() + crate::top()
}
`,
		"src/a/sib.rs": "pub fn fs() -> u32 {\n    2\n}\n",
		// one line, many lines, inside a function, a path without use, std
		"src/b.rs": `use crate::a::fa;
use crate::{
    c::{fc, fc2},
    d::fd,
};
use std::collections::HashMap;

pub fn fb() -> u32 {
    use crate::e::fe;
    let _m: HashMap<u32, u32> = HashMap::new();
    fa() + fc() + fc2() + fd() + fe() + crate::a::inner::fi()
}
`,
		// a re-export used: c imports relay, not d
		"src/c.rs": `pub fn fc() -> u32 {
    crate::relay::passed()
}

pub fn fc2() -> u32 {
    3
}
`,
		// an import under a cfg that is off
		"src/d.rs": `#[cfg(feature = "never")]
use crate::e::fe;

pub fn fd() -> u32 {
    4
}
`,
		// the module a macro made
		"src/e.rs": `pub fn fe() -> u32 {
    5
}

pub fn via_made() -> u32 {
    crate::made::g()
}
`,
		"src/relay.rs": "pub use crate::d::fd as passed;\n",
	}
}

func modShapesPython() map[string]string {
	return map[string]string{
		"pyproject.toml":  "[project]\nname = \"shapes\"\nversion = \"0.1.0\"\n",
		"pkg/__init__.py": "from pkg.m5 import f5 as passed\n",
		"pkg/m1.py": `import os
import pkg.m2
from pkg.m3 import (
    f3,
    g3,
)
from . import m4
from .sub import deep
from pkg import passed


def f1() -> int:
    from pkg.m6 import f6
    return pkg.m2.f2() + f3() + g3() + m4.f4() + deep.fd() + f6() + passed() + len(os.sep)
`,
		"pkg/m2.py": "def f2() -> int:\n    return 2\n",
		"pkg/m3.py": "def f3() -> int:\n    return 3\n\n\ndef g3() -> int:\n    return 3\n",
		"pkg/m4.py": "def f4() -> int:\n    return 4\n",
		"pkg/m5.py": "def f5() -> int:\n    return 5\n",
		"pkg/m6.py": "def f6() -> int:\n    return 6\n",
		// try, dynamic import, a name imported from the package itself
		"pkg/m8.py": `try:
    import pkg.m9
except ImportError:
    pass
import importlib

mod = importlib.import_module("pkg.m10")
`,
		// from a package: only modules (the modules), a module and a function
		// (the module and the package's __init__, where the function comes
		// from), only modules of the top package
		"pkg/m11.py":          "from pkg.sub import deep\nfrom pkg.sub import deep, helper\nfrom pkg import m2, m3\n",
		"pkg/m9.py":           "",
		"pkg/m10.py":          "",
		"pkg/sub/__init__.py": "def helper() -> int:\n    return 0\n",
		"pkg/sub/deep.py":     "from ..m2 import f2\n\n\ndef fd() -> int:\n    return f2()\n",
		"pkg/sub/other.py":    "from . import helper\nfrom .deep import fd\n",
	}
}
