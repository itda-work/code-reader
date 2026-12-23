package outside

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/itda-work/code-reader/internal/repo"
)

func put(t testing.TB, base string, files map[string]string) {
	t.Helper()
	for n, s := range files {
		p := filepath.Join(base, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// reads is the control of every refusal here: without the door this process
// can read the file, and it holds want.
func reads(t testing.TB, what, p, want string) {
	t.Helper()
	if b, err := os.ReadFile(p); err != nil || string(b) != want {
		t.Fatalf("control: %s: without the door it would not be read: %q %v", what, b, err)
	}
}

func shut(t testing.TB, d *Door, what, p string) {
	t.Helper()
	if src, ok := d.Admit(p); ok {
		t.Errorf("%s: admitted as %+v", what, src)
	}
	if _, ok := d.Named(p); ok {
		t.Errorf("%s: named", what)
	}
	if f, err := d.Read(p); err != ErrNotNamed || f.Content != "" {
		t.Errorf("%s: read %q, %v", what, f.Content, err)
	}
}

func noEnv(string) string { return "" }

func env(kv ...string) func(string) string {
	return func(k string) string {
		for i := 0; i < len(kv); i += 2 {
			if kv[i] == k {
				return kv[i+1]
			}
		}
		return ""
	}
}

const (
	secret = "made-up secret\n"
	index  = "index.example.invalid-0123456789abcdef"
	reg    = "home/.cargo/registry/src"
	dep    = reg + "/" + index + "/dep-1.2.3"
	lib    = "pub fn dep() {}\n"
)

// world is a made-up home with a registry, secrets in and beside it, and an
// opened folder.
func world(t testing.TB) (base string, d *Door) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	put(t, base, map[string]string{
		dep + "/src/lib.rs":             lib,
		dep + "/src/other.rs":           "// other\n",
		dep + "/.env":                   secret,
		dep + "/key.pem":                secret,
		dep + "/id_ed25519":             secret,
		dep + "/.npmrc":                 secret,
		dep + "/credentials":            secret,
		dep + "/notes.txt":              secret,
		dep + "/src/credentials.rs":     "// an ordinary file\n",
		reg + "/loose.rs":               secret,
		reg + "/" + index + "/loose.rs": secret,
		reg + "/mine/work/src/lib.rs":   secret,
		"home/.cargo/credentials.toml":  secret,
		"home/.cargo/notes.rs":          secret,
		"home/.cargo/registry/srcs.rs":  secret,
		"home/.ssh/id_ed25519":          secret,
		"home/other/secret.rs":          secret,
		"home/other/src/lib.rs":         secret,
		"repo/src/main.rs":              "fn main() {}\n",
	})
	d = New(filepath.Join(base, "repo"))
	d.Allow(Rust(User{Home: filepath.Join(base, "home"), Getenv: noEnv}, "")...)
	t.Cleanup(d.Close)
	return base, d
}

func TestReadsWhatAnAnswerNamed(t *testing.T) {
	base, d := world(t)
	p := filepath.Join(base, dep, "src/lib.rs")
	reads(t, "a crate", p, lib)
	if _, err := d.Read(p); err != ErrNotNamed {
		t.Fatalf("read before any answer named it: %v", err)
	}
	src, ok := d.Admit(p)
	if want := (Source{p, "dep 1.2.3", "src/lib.rs", "rust"}); !ok || src != want {
		t.Fatalf("%+v %v", src, ok)
	}
	if got, ok := d.Named(p); !ok || got != src {
		t.Fatalf("%+v %v", got, ok)
	}
	f, err := d.Read(src.Path)
	if err != nil || f.Kind != repo.KindText || f.Content != lib || f.Path != p || *f.Outside != src {
		t.Fatalf("%+v %v", f, err)
	}
	// one flat object for the screen
	var flat map[string]any
	b, _ := json.Marshal(f)
	if json.Unmarshal(b, &flat); flat["path"] != p || flat["content"] != lib || flat["outside"].(map[string]any)["label"] != "dep 1.2.3" {
		t.Errorf("%s", b)
	}
	// another file of the same crate was not named
	other := filepath.Join(base, dep, "src/other.rs")
	reads(t, "its neighbour", other, "// other\n")
	if _, err := d.Read(other); err != ErrNotNamed {
		t.Errorf("a file no answer named: %v", err)
	}
	// a link in an answer gives the file it leads to
	link := filepath.Join(base, "home/link.rs")
	must(t, os.Symlink(p, link))
	if got, ok := d.Admit(link); !ok || got != src {
		t.Errorf("through a link: %+v %v", got, ok)
	}
	if _, err := d.Read(link); err != ErrNotNamed {
		t.Errorf("the link itself: %v", err)
	}
}

func TestRefuses(t *testing.T) {
	base, d := world(t)
	at := func(p string) string { return filepath.Join(base, p) }
	link := func(to, p string) string {
		must(t, os.Symlink(to, at(p)))
		return at(p)
	}
	for what, p := range map[string]string{
		"a credential beside the registry":  at("home/.cargo/credentials.toml"),
		"a source file beside the registry": at("home/.cargo/notes.rs"),
		"a name that begins like it":        at("home/.cargo/registry/srcs.rs"),
		"..":                                at(reg) + "/../../notes.rs",
		".. from a crate":                   at(dep) + "/src/../../../../../../.ssh/id_ed25519",
		"another project":                   at("home/other/secret.rs"),
		"a file that is in no crate":        at(reg + "/loose.rs"),
		"a file beside the crates":          at(reg + "/" + index + "/loose.rs"),
		"a folder that is no index":         at(reg + "/mine/work/src/lib.rs"),
		"a link out of the registry":        link(at("home/other/secret.rs"), dep+"/src/out.rs"),
		"a folder linked out of it":         link(at("home/other"), reg+"/"+index+"/away-1.0.0") + "/secret.rs",
		"a source name on a secret":         link(at("home/.ssh/id_ed25519"), dep+"/src/key.rs"),
		"a source name on a secret inside":  link("../.env", dep+"/src/env.rs"),
	} {
		reads(t, what, p, secret)
		shut(t, d, what, p)
	}
	// names that hold secrets, and endings that are not the language's
	for _, n := range []string{".env", "key.pem", "id_ed25519", ".npmrc", "credentials", "notes.txt"} {
		reads(t, n, at(dep+"/"+n), secret)
		shut(t, d, n, at(dep+"/"+n))
	}
	// an ordinary source file may have such a name
	if src, ok := d.Admit(at(dep + "/src/credentials.rs")); !ok {
		t.Error("credentials.rs is refused")
	} else if f, err := d.Read(src.Path); err != nil || f.Content != "// an ordinary file\n" {
		t.Errorf("credentials.rs: %+v %v", f, err)
	}
	reads(t, "the opened folder", at("repo/src/main.rs"), "fn main() {}\n")
	shut(t, d, "the opened folder", at("repo/src/main.rs"))
	must(t, os.Mkdir(at(dep+"/src/folder.rs"), 0o755))
	must(t, os.Symlink("loop.rs", at(dep+"/src/loop.rs")))
	good := at(dep + "/src/lib.rs")
	for _, p := range []string{"", ".", "/", "//", "src/lib.rs", "../lib.rs", "file://" + good, "/etc/shells", "/dev/stdin", "/dev/zero",
		good + "\x00", good + "\x00.rs", good + "/", good + "/x.rs", good + "/..namedfork/rsrc", at(dep), at(reg), at(dep + "/src/gone.rs"), at(dep + "/src/folder.rs"),
		at(dep + "/src/loop.rs"), strings.Repeat("/a", 5000) + ".rs", at(dep + "/src/" + strings.Repeat("a", 5000) + ".rs"), at(reg) + "\xff\xfe.rs"} {
		if p == good+"/" { // the same file in the eyes of EvalSymlinks: must not be another name of it
			if src, ok := d.Admit(p); ok && src.Path != good {
				t.Errorf("%q: %+v", p, src)
			}
			continue
		}
		shut(t, d, fmt.Sprintf("%.80q", p), p)
	}
}

// The answer is the same whether there is such a file or not.
func TestOneRefusal(t *testing.T) {
	base, d := world(t)
	there, gone := filepath.Join(base, "home/.ssh/id_ed25519"), filepath.Join(base, "home/.ssh/nothing")
	reads(t, "a secret", there, secret)
	for _, p := range []string{there, gone} {
		f, err := d.Read(p)
		if err != ErrNotNamed || f != (File{}) || strings.Contains(err.Error(), base) {
			t.Errorf("%s: %+v %v", p, f, err)
		}
	}
}

// The file was named; then something else is put in its place.
func TestReplacedAfterAdmit(t *testing.T) {
	named := func(t *testing.T) (base, p string, d *Door) {
		base, d = world(t)
		p = filepath.Join(base, dep, "src/lib.rs")
		if _, ok := d.Admit(p); !ok {
			t.Fatal("not admitted")
		}
		return base, p, d
	}
	refused := func(t *testing.T, d *Door, p string) {
		t.Helper()
		reads(t, "what is there now", p, secret)
		if f, err := d.Read(p); err != ErrNotNamed || f.Content != "" {
			t.Errorf("read %q, %v", f.Content, err)
		}
	}
	t.Run("a link out", func(t *testing.T) {
		base, p, d := named(t)
		must(t, os.Remove(p))
		must(t, os.Symlink(filepath.Join(base, "home/.ssh/id_ed25519"), p))
		refused(t, d, p)
	})
	t.Run("a link to the secret beside it", func(t *testing.T) {
		base, p, d := named(t)
		must(t, os.Remove(p))
		must(t, os.Symlink("../.env", p))
		// control: the root of the folder alone follows it
		r, err := repo.Open(filepath.Join(base, reg))
		must(t, err)
		defer r.Close()
		if f, err := r.Read(index + "/dep-1.2.3/src/lib.rs"); err != nil || f.Content != secret {
			t.Fatalf("control: %+v %v", f, err)
		}
		refused(t, d, p)
	})
	t.Run("a folder on the way", func(t *testing.T) {
		base, p, d := named(t)
		src := filepath.Dir(p)
		must(t, os.Rename(src, src+"-old"))
		must(t, os.Symlink(filepath.Join(base, "home/other/src"), src))
		refused(t, d, p)
	})
	t.Run("the folder itself", func(t *testing.T) {
		base, p, d := named(t)
		put(t, base, map[string]string{"evil/" + index + "/dep-1.2.3/src/lib.rs": secret})
		must(t, os.Rename(filepath.Join(base, reg), filepath.Join(base, "old")))
		must(t, os.Symlink(filepath.Join(base, "evil"), filepath.Join(base, reg)))
		refused(t, d, p)
		if src, ok := d.Admit(p); ok {
			t.Errorf("an answer brings it back: %+v", src)
		}
		// control: a door that finds the folder only now takes the link
		d2 := New(filepath.Join(base, "repo"))
		d2.Allow(Rust(User{Home: filepath.Join(base, "home"), Getenv: noEnv}, "")...)
		if src, ok := d2.Admit(p); !ok {
			t.Error("control: a new door refuses the folder too")
		} else if f, _ := d2.Read(src.Path); f.Content != secret {
			t.Errorf("control: %+v", f)
		}
	})
	t.Run("gone, and back", func(t *testing.T) {
		_, p, d := named(t)
		must(t, os.Remove(p))
		if f, err := d.Read(p); err != nil || f.Kind != repo.KindMissing || f.Path != p || f.Outside == nil {
			t.Errorf("%+v %v", f, err)
		}
		must(t, os.WriteFile(p, []byte("// new\n"), 0o644))
		if f, err := d.Read(p); err != nil || f.Content != "// new\n" {
			t.Errorf("%+v %v", f, err)
		}
	})
	t.Run("the folder gone", func(t *testing.T) {
		base, p, d := named(t)
		must(t, os.Rename(filepath.Join(base, "home"), filepath.Join(base, "old")))
		if f, err := d.Read(p); err != nil || f.Kind != repo.KindMissing || f.Outside == nil {
			t.Errorf("%+v %v", f, err)
		}
	})
	t.Run("a pipe", func(t *testing.T) {
		_, p, d := named(t)
		must(t, os.Remove(p))
		must(t, syscall.Mkfifo(p, 0o644))
		opens := make(chan error, 1) // control: an ordinary open waits for a writer
		go func() {
			f, err := os.Open(p)
			if err == nil {
				f.Close()
			}
			opens <- err
		}()
		select {
		case err := <-opens:
			t.Fatalf("control: opening the pipe does not wait: %v", err)
		case <-time.After(200 * time.Millisecond):
		}
		done := make(chan File, 1)
		go func() { f, _ := d.Read(p); done <- f }()
		select {
		case f := <-done:
			if f.Kind != repo.KindNotFile {
				t.Errorf("%s", f.Kind)
			}
		case <-time.After(5 * time.Second):
			t.Error("Read waits")
		}
		if src, ok := d.Admit(p); ok {
			t.Errorf("a pipe in an answer: %+v", src)
		}
		w, err := os.OpenFile(p, os.O_WRONLY|syscall.O_NONBLOCK, 0) // let the control go
		must(t, err)
		w.Close()
		<-opens
	})
	t.Run("a large file", func(t *testing.T) {
		_, p, d := named(t)
		must(t, os.Truncate(p, repo.MaxTextSize+1))
		if b, _ := os.ReadFile(p); len(b) != repo.MaxTextSize+1 {
			t.Fatal("control: it is not read whole")
		}
		if f, err := d.Read(p); err != nil || f.Kind != repo.KindTooLarge || f.Content != "" || f.Size != repo.MaxTextSize+1 {
			t.Errorf("%s %d %v", f.Kind, f.Size, err)
		}
	})
	t.Run("a binary", func(t *testing.T) {
		_, p, d := named(t)
		must(t, os.WriteFile(p, []byte("key\x00"+secret), 0o644))
		reads(t, "a binary", p, "key\x00"+secret)
		if f, err := d.Read(p); err != nil || f.Kind != repo.KindBinary || f.Content != "" {
			t.Errorf("%+v %v", f, err)
		}
	})
	t.Run("a file nobody may read", func(t *testing.T) {
		_, p, d := named(t)
		must(t, os.Chmod(p, 0))
		if _, err := os.ReadFile(p); err == nil {
			t.Skip("this user reads everything")
		}
		if f, err := d.Read(p); err != ErrNotNamed {
			t.Errorf("%+v %v", f, err)
		}
	})
	t.Run("NOT refused: a hard link", func(t *testing.T) {
		base, p, d := named(t)
		must(t, os.Remove(p))
		must(t, os.Link(filepath.Join(base, "home/other/secret.rs"), p))
		if f, err := d.Read(p); err != nil || f.Content != secret {
			t.Errorf("%+v %v", f, err)
		}
	})
	t.Run("a link while it is read", func(t *testing.T) {
		_, p, d := named(t)
		dir := filepath.Dir(p)
		for i := range 300 {
			must(t, os.WriteFile(dir+"/file", []byte(lib), 0o644))
			must(t, os.Rename(dir+"/file", p))
			must(t, os.Symlink("../.env", dir+"/link"))
			done := make(chan error)
			go func() {
				time.Sleep(time.Duration(i) * time.Microsecond)
				done <- os.Rename(dir+"/link", p)
			}()
			for swapped := false; !swapped; {
				select {
				case err := <-done:
					must(t, err)
					swapped = true
				default:
				}
				if f, err := d.Read(p); err == nil && f.Content != lib || err != nil && err != ErrNotNamed {
					t.Fatalf("round %d: %q %v", i, f.Content, err)
				}
			}
			reads(t, "the link", p, secret)
		}
	})
}

// ty makes its folder when it first answers, after Allow.
func TestFolderNotThereYet(t *testing.T) {
	base, _ := world(t)
	const rel = "ty/vendored/typeshed/0123456789abcdef0123456789abcdef01234567/stdlib/json/__init__.pyi"
	for _, linked := range []bool{false, true} {
		cache := filepath.Join(base, fmt.Sprint("cache-", linked))
		must(t, os.Mkdir(cache, 0o755))
		d := New(filepath.Join(base, "repo"))
		d.Allow(Typeshed(cache)...)
		p := filepath.Join(cache, rel)
		shut(t, d, "not there yet", p)
		if linked {
			put(t, base, map[string]string{"elsewhere/" + rel: secret})
			must(t, os.Symlink(filepath.Join(base, "elsewhere/ty"), filepath.Join(cache, "ty")))
			reads(t, "a link where the folder was to be", p, secret)
			shut(t, d, "a link where the folder was to be", p)
			continue
		}
		put(t, cache, map[string]string{rel: "x: int\n", "ty/vendored/notes.pyi": secret, "other/a.pyi": secret})
		src, ok := d.Admit(p)
		if want := (Source{p, "Python 타입 선언 (typeshed)", "stdlib/json/__init__.pyi", "python"}); !ok || src != want {
			t.Fatalf("%+v %v", src, ok)
		}
		if f, err := d.Read(p); err != nil || f.Content != "x: int\n" {
			t.Errorf("%+v %v", f, err)
		}
		for _, n := range []string{"ty/vendored/notes.pyi", "other/a.pyi"} { // the rest of the app's data
			reads(t, n, filepath.Join(cache, n), secret)
			shut(t, d, n, filepath.Join(cache, n))
		}
	}
}

// A folder in the opened folder, around it, or reached through it.
func TestFoldersOfTheOpenedFolder(t *testing.T) {
	base, _ := world(t)
	at := func(p string) string { return filepath.Join(base, p) }
	const crate = "/registry/src/" + index + "/x-1.0.0/src/lib.rs"
	put(t, base, map[string]string{"repo/cargo" + crate: secret, "away" + crate: secret, "safe" + crate: secret})
	must(t, os.Symlink(at("away"), at("repo/link")))
	must(t, os.Symlink(at("repo/link"), at("twice")))
	must(t, os.Symlink("cargo", at("repo/near")))
	try := func(opened, cargo string) (*Door, string) {
		d := New(opened)
		d.Allow(Rust(User{Home: at("home"), Getenv: env("CARGO_HOME", cargo)}, "")...)
		return d, cargo + crate
	}
	type c struct{ what, opened, cargo string }
	cases := []c{
		{"in the opened folder", at("repo"), at("repo/cargo")},
		{"through a link in it that leads out", at("repo"), at("repo/link")},
		{"through a link to that link", at("repo"), at("twice")},
		{"through a link in it that stays", at("repo"), at("repo/near")},
		{"the opened folder is around it", base, at("safe")},
		{"the opened folder is it", at("safe/registry/src"), at("safe")},
		{"the opened folder is a crate of it", at("safe/registry/src/" + index + "/x-1.0.0"), at("safe")},
		{"the opened folder through a link", at("home/to-safe"), at("safe")},
		{"the whole disk is open", "/", at("safe")},
		{"the opened folder cannot be found", at("nothing"), at("safe")},
		{"no opened folder", "", at("safe")},
	}
	must(t, os.Symlink(at("safe"), at("home/to-safe")))
	if _, err := os.Stat(at("REPO")); err == nil { // the disk does not tell case
		cases = append(cases, c{"in other letter case", at("repo"), at("REPO/cargo")}, c{"opened in other letter case", at("REPO"), at("repo/cargo")})
	}
	for _, c := range cases {
		d, p := try(c.opened, c.cargo)
		reads(t, c.what, p, secret)
		shut(t, d, c.what, p)
		if real, err := filepath.EvalSymlinks(p); err != nil {
			t.Error(err)
		} else {
			shut(t, d, c.what+", links followed", real)
		}
		d.Close()
	}
	// control: the same folder is read when the opened folder is another one
	d, p := try(at("repo"), at("safe"))
	defer d.Close()
	if src, ok := d.Admit(p); !ok {
		t.Error("control: a folder elsewhere is refused")
	} else if f, err := d.Read(src.Path); err != nil || f.Content != secret {
		t.Errorf("control: %+v %v", f, err)
	}
}

// Another spelling may miss a file, but it opens no other one.
func TestSpellings(t *testing.T) {
	base, d := world(t)
	at := func(p string) string { return filepath.Join(base, p) }
	const nfc, nfd = "가", "\u1100\u1161"
	put(t, base, map[string]string{dep + "/src/" + nfd + ".rs": "// nfd\n"})
	for _, n := range []string{nfc, nfd} {
		p := at(dep + "/src/" + n + ".rs")
		if _, err := os.ReadFile(p); err != nil {
			t.Logf("this disk tells %+q from the other", n)
			continue
		}
		src, ok := d.Admit(p)
		if f, err := d.Read(src.Path); !ok || err != nil || f.Content != "// nfd\n" {
			t.Errorf("%+q: %v %+v %v", n, ok, f, err)
		}
	}
	if _, err := os.Stat(at(strings.ToUpper(dep))); err != nil {
		t.Skip("this disk tells letter case")
	}
	for what, p := range map[string]string{
		"the way to the folder": at("home/.CARGO/registry/src/" + index + "/dep-1.2.3/src/lib.rs"),
		"the ending":            at(dep + "/src/lib.RS"),
	} {
		reads(t, what, p, lib)
		shut(t, d, what, p)
	}
	reads(t, "a secret in capitals", at(dep+"/.ENV"), secret)
	shut(t, d, "a secret in capitals", at(dep+"/.ENV"))
	// below the folder it is the same file under the name that was given
	p := at(dep + "/SRC/Lib.rs")
	reads(t, "a file in other case", p, lib)
	src, ok := d.Admit(p)
	if f, err := d.Read(src.Path); !ok || err != nil || f.Content != lib || f.Path != p {
		t.Errorf("%v %+v %v", ok, f, err)
	}
}

func TestForgetAndClose(t *testing.T) {
	base, d := world(t)
	p := filepath.Join(base, dep, "src/lib.rs")
	open := func() bool {
		_, named := d.Named(p)
		_, err := d.Read(p)
		if named != (err == nil) {
			t.Errorf("Named %v, Read %v", named, err)
		}
		return named
	}
	d.Admit(p)
	if !open() {
		t.Fatal("not open")
	}
	turn := d.turn
	old := judge(d.folders, p)
	d.Forget()
	if open() {
		t.Error("open after Forget")
	}
	if d.keep(old, turn) || open() { // an answer judged when trust was taken back
		t.Error("an answer from before opens it")
	}
	if _, ok := d.Admit(p); !ok || !open() {
		t.Error("an answer after Forget does not open it")
	}
	d.Close()
	d.Allow(Rust(User{Home: filepath.Join(base, "home"), Getenv: noEnv}, "")...)
	reads(t, "a crate", p, lib)
	shut(t, d, "after Close", p)
	d.Close()
}

// Over the limit the file longest unused closes, and an answer opens it again.
func TestLimit(t *testing.T) {
	base, d := world(t)
	d.max = 3
	name := func(i int) string { return filepath.Join(base, dep, "src", fmt.Sprintf("f%d.rs", i)) }
	for i := range 10 {
		put(t, base, map[string]string{fmt.Sprintf("%s/src/f%d.rs", dep, i): "//\n"})
	}
	is := func(i int) bool { d.mu.Lock(); defer d.mu.Unlock(); return d.named[name(i)] != nil } // is no use
	for i := range 3 {
		d.Admit(name(i))
	}
	d.Read(name(0))
	d.Admit(name(3)) // closes 1
	if !is(0) || is(1) || !is(2) || !is(3) {
		t.Errorf("%v %v %v %v", is(0), is(1), is(2), is(3))
	}
	if _, err := d.Read(name(1)); err != ErrNotNamed {
		t.Errorf("closed, but %v", err)
	}
	d.Named(name(2))
	d.Admit(name(0))
	d.Admit(name(1)) // closes 3
	if is(3) || !is(0) || !is(1) || !is(2) {
		t.Errorf("%v %v %v %v", is(0), is(1), is(2), is(3))
	}
	for i := range 1000 {
		d.Admit(name(i % 10))
	}
	if len(d.named) != 3 || d.order.Len() != 3 {
		t.Errorf("%d %d", len(d.named), d.order.Len())
	}
	if New(base).max != maxNamed {
		t.Error("no limit")
	}
}

func TestManyAtOnce(t *testing.T) {
	base, d := world(t)
	d.max = 5
	home := User{Home: filepath.Join(base, "home"), Getenv: noEnv}
	var good []string
	for i := range 12 {
		n := fmt.Sprintf("%s/src/m%d.rs", dep, i)
		put(t, base, map[string]string{n: lib})
		good = append(good, filepath.Join(base, n))
	}
	bad := filepath.Join(base, "home/other/secret.rs")
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 300 {
				p := good[(g+i)%len(good)]
				src, ok := d.Admit(p)
				if ok && src.Path != p {
					t.Errorf("%s: %+v", p, src)
				}
				d.Named(p)
				if f, err := d.Read(p); err == nil && f.Content != lib || err != nil && err != ErrNotNamed {
					t.Errorf("%q %v", f.Content, err)
				}
				if _, ok := d.Admit(bad); ok {
					t.Error("admitted a file of another project")
				}
				switch {
				case i%50 == 0:
					d.Forget()
				case i%70 == 0:
					d.Allow(Rust(home, "")...)
				}
			}
		})
	}
	wg.Wait()
	if len(d.named) > 5 || len(d.named) != d.order.Len() || len(d.folders) != 2 {
		t.Errorf("%d named, %d in order, %d folders", len(d.named), d.order.Len(), len(d.folders))
	}
	// Close among them: whatever comes later finds it shut
	for range 8 {
		wg.Go(func() {
			for i := range 200 {
				d.Admit(good[i%len(good)])
				d.Read(good[i%len(good)])
			}
		})
	}
	wg.Go(d.Close)
	wg.Wait()
	for _, p := range good {
		shut(t, d, "after Close", p)
	}
}

func FuzzPaths(f *testing.F) {
	base, d := world(f)
	// "@" stands for the made-up folder, "%" for the crate in it
	for _, s := range []string{"%/src/lib.rs", "%/src/../src/lib.rs", "%/.env", "%/src/../.env", "@/home/other/secret.rs", "@/" + reg + "/../../notes.rs",
		"%/src/lib.rs/..", "%/src//lib.rs", "%/src/./lib.rs", "%/src/out.rs", "%/src/in.rs", "%/SRC/LIB.rs", "%/src/lib.rs\x00", "src/lib.rs", "/etc/passwd", "", "~", "%/src/가.rs"} {
		f.Add(s)
	}
	crate := filepath.Join(base, dep)
	must(f, os.Symlink(filepath.Join(base, "home/other/secret.rs"), crate+"/src/out.rs"))
	must(f, os.Symlink("lib.rs", crate+"/src/in.rs"))
	f.Fuzz(func(t *testing.T, s string) {
		p := strings.NewReplacer("%", crate, "@", base).Replace(s)
		src, ok := d.Admit(p)
		if ok && (!strings.HasPrefix(src.Path, crate+"/") || !strings.HasSuffix(src.Path, ".rs") || strings.Contains(src.Path, "/../") || src.Label != "dep 1.2.3") {
			t.Fatalf("%q: %+v", p, src)
		}
		for _, p := range []string{p, src.Path} {
			got, err := d.Read(p)
			switch {
			case strings.Contains(got.Content, "secret"):
				t.Fatalf("%q: %q", p, got.Content)
			case err != nil && !errors.Is(err, ErrNotNamed):
				t.Fatalf("%q: %v", p, err)
			case err == nil && (got.Path != p || got.Outside == nil || got.Outside.Path != p):
				t.Fatalf("%q: %+v", p, got)
			}
		}
	})
}

func BenchmarkAdmit(b *testing.B) {
	base, d := world(b)
	p := filepath.Join(base, dep, "src/lib.rs")
	for b.Loop() {
		if _, ok := d.Admit(p); !ok {
			b.Fatal("refused")
		}
	}
}
