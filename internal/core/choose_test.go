package core

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/itda-work/code-reader/internal/fonts"
	"github.com/itda-work/code-reader/internal/settings"
)

// pickAndOpen opens dir the way a user does: picked in the dialog, then opened.
func pickAndOpen(t *testing.T, c *Core, dir string) (RepoInfo, error) {
	t.Helper()
	c.opts.PickFolder = func() (string, error) { return dir, nil }
	p, err := c.PickRepo()
	if err != nil {
		t.Fatal(err)
	}
	return c.OpenRepo(p)
}

// Every way to a folder, chosen and not. The chosen ones are the control.
func TestOpensOnlyChosenFolders(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := func(name string) string { return filepath.Join(base, name) }
	for _, n := range []string{"named", "recent", "picked", "other", "named/inside", "moved"} {
		write(t, at(n), map[string]string{"secret.txt": n}, 0o644)
	}
	home := at("home")
	write(t, filepath.Join(home, "mine"), map[string]string{"secret.txt": "mine"}, 0o644)
	t.Setenv("HOME", home)
	for link, to := range map[string]string{"to-named": "named", "to-other": "other"} {
		if err := os.Symlink(at(to), at(link)); err != nil {
			t.Fatal(err)
		}
	}
	data := at("data")
	store := settings.NewStore(data)
	for _, n := range []string{"gone", "moved", "recent"} {
		if _, err := store.AddRecent(at(n)); err != nil {
			t.Fatal(err)
		}
	}
	pick := ""
	c := New(Options{Name: "reader", DataDir: data, Args: []string{at("to-named"), at("other")}, FontCandidates: []fonts.Candidate{},
		PickFolder: func() (string, error) { return pick, nil }})
	t.Cleanup(c.Close)
	// a folder of the recent list gives way to a link to another one
	if err := os.Rename(at("moved"), at("moved-away")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(at("other"), at("moved")); err != nil {
		t.Fatal(err)
	}

	open := func(path, want string) {
		t.Helper()
		info, err := c.OpenRepo(path)
		if err != nil || info.Path != want {
			t.Errorf("%s: %+v %v, want %s", path, info, err, want)
		}
	}
	refuse := func(path string) {
		t.Helper()
		before, _ := os.ReadFile(filepath.Join(data, settings.FileName))
		cur := c.CurrentRepo()
		if _, err := c.OpenRepo(path); !errors.Is(err, ErrNotChosen) {
			t.Errorf("%s: %v, want ErrNotChosen", path, err)
		}
		after, _ := os.ReadFile(filepath.Join(data, settings.FileName))
		if string(before) != string(after) {
			t.Errorf("%s: the refusal changed the settings: %s", path, after)
		}
		if now := c.CurrentRepo(); (now == nil) != (cur == nil) || now != nil && *now != *cur {
			t.Errorf("%s: the refusal changed the open folder", path)
		}
	}

	refuse(at("other")) // the second argument is not opened either
	refuse(at("picked"))
	refuse(at("to-other"))
	refuse(at("moved"))
	refuse(at("nowhere"))
	refuse("~/mine")
	refuse("")
	refuse("/")
	if c.CurrentRepo() != nil {
		t.Fatal("something is open")
	}

	open(at("to-named"), at("named")) // as written on the command line
	open(at("named"), at("named"))    // and by its real path
	refuse(at("named/inside"))
	refuse(at("named") + "/../other")
	refuse(at("named") + "/..")
	open(at("recent"), at("recent"))
	if _, err := c.OpenRepo(at("gone")); err == nil || errors.Is(err, ErrNotChosen) {
		t.Errorf("a recent folder that is gone: %v, want the reason", err)
	}

	if p, err := c.PickRepo(); p != "" || err != nil {
		t.Errorf("cancelled: %q %v", p, err)
	}
	refuse(at("picked"))
	pick = "~/mine"
	c.PickRepo()
	open("~/mine", filepath.Join(home, "mine"))
	pick = at("picked")
	if p, err := c.PickRepo(); p != at("picked") || err != nil {
		t.Errorf("picked: %q %v", p, err)
	}
	refuse(at("other"))
	open(at("picked"), at("picked"))

	// the next run: picked folders are recent ones now, refused ones are not
	next := New(Options{Name: "reader", DataDir: data, FontCandidates: []fonts.Candidate{}})
	t.Cleanup(next.Close)
	if p, err := next.PickRepo(); p != "" || err != nil {
		t.Errorf("a shell without a dialog: %q %v", p, err)
	}
	if _, err := next.OpenRepo(at("picked")); err != nil {
		t.Errorf("picked in the run before: %v", err)
	}
	if _, err := next.OpenRepo(at("other")); !errors.Is(err, ErrNotChosen) {
		t.Errorf("never chosen: %v", err)
	}
	if slices.Contains(next.RecentRepos(), at("other")) {
		t.Errorf("recent %v", next.RecentRepos())
	}
}
