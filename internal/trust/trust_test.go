package trust

import (
	"os"
	"path/filepath"
	"testing"
)

func setup(t *testing.T) (*Store, string, string) {
	t.Helper()
	base := t.TempDir()
	data := filepath.Join(base, "data")
	folder := filepath.Join(base, "repo")
	if err := os.MkdirAll(filepath.Join(folder, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	return NewStore(data), data, folder
}

func TestSetAndTakeBack(t *testing.T) {
	s, _, folder := setup(t)
	if s.Trusted(folder) {
		t.Fatal("trusted before anything was set")
	}
	if err := s.Set(folder, true); err != nil {
		t.Fatal(err)
	}
	if !s.Trusted(folder) {
		t.Fatal("not trusted after Set(true)")
	}
	// a fresh store reads it back from the file
	if !NewStore(filepath.Dir(s.path)).Trusted(folder) {
		t.Fatal("not remembered in the file")
	}
	if err := s.Set(folder, false); err != nil {
		t.Fatal(err)
	}
	if s.Trusted(folder) || NewStore(filepath.Dir(s.path)).Trusted(folder) {
		t.Fatal("still trusted after taking it back")
	}
}

func TestBrokenFileTrustsNothing(t *testing.T) {
	s, data, folder := setup(t)
	if err := s.Set(folder, true); err != nil {
		t.Fatal(err)
	}
	// positive control: the file names the folder and it is trusted
	if !s.Trusted(folder) {
		t.Fatal("control: not trusted")
	}
	k, _ := key(folder)
	broken := `{"version":1,"folders":{"` + k + `":{"grantedAt":"2026-01-01T00:00:00Z"}}` // cut short
	if err := os.WriteFile(filepath.Join(data, FileName), []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	if s.Trusted(folder) {
		t.Fatal("a broken file still trusts the folder it names")
	}
	// the next change replaces it with a good file
	if err := s.Set(folder, true); err != nil || !s.Trusted(folder) {
		t.Fatalf("after Set on a broken file: %v %v", err, s.Trusted(folder))
	}
}

func TestUnreadableFileTrustsNothing(t *testing.T) {
	s, data, folder := setup(t)
	if err := s.Set(folder, true); err != nil {
		t.Fatal(err)
	}
	if !s.Trusted(folder) {
		t.Fatal("control: not trusted")
	}
	p := filepath.Join(data, FileName)
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(p, 0o600) })
	if _, err := os.ReadFile(p); err == nil {
		t.Skip("the file is still readable (running as root?)")
	}
	if s.Trusted(folder) {
		t.Fatal("an unreadable file still trusts the folder")
	}
}

func TestLinkAndRealPathAreOneFolder(t *testing.T) {
	s, _, folder := setup(t)
	link := filepath.Join(filepath.Dir(folder), "link-to-repo")
	if err := os.Symlink(folder, link); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(link, true); err != nil {
		t.Fatal(err)
	}
	if !s.Trusted(folder) {
		t.Error("trusted through a link, but the real path is not trusted")
	}
	if !s.Trusted(link + "/.") {
		t.Error("the link itself is not trusted")
	}
	if err := s.Set(folder, false); err != nil {
		t.Fatal(err)
	}
	if s.Trusted(link) {
		t.Error("taking back by the real path left the link trusted")
	}
}

func TestParentAndChildAreSeparate(t *testing.T) {
	s, _, folder := setup(t)
	sub := filepath.Join(folder, "sub")
	if err := s.Set(folder, true); err != nil {
		t.Fatal(err)
	}
	if s.Trusted(sub) {
		t.Error("trusting a folder trusted the folder inside it")
	}
	if err := s.Set(folder, false); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(sub, true); err != nil {
		t.Fatal(err)
	}
	if s.Trusted(folder) {
		t.Error("trusting a folder inside trusted its parent")
	}
	if !s.Trusted(sub) {
		t.Error("control: the inner folder is not trusted")
	}
}

func TestMissingFolderIsNotTrusted(t *testing.T) {
	s, _, folder := setup(t)
	if s.Trusted(filepath.Join(folder, "nope")) {
		t.Error("a folder that does not exist is trusted")
	}
}
