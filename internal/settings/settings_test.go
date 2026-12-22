package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDataDirEnv(t *testing.T) {
	d := t.TempDir()
	t.Setenv(EnvDataDir, d)
	got, err := DataDir()
	if err != nil || got != d {
		t.Fatalf("%q %v", got, err)
	}
	t.Setenv(EnvDataDir, "")
	got, _ = DataDir()
	if filepath.Base(got) != BundleID {
		t.Fatalf("default data dir %q", got)
	}
}

func TestLoadSaveRecent(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "nested"))
	st, err := s.Load()
	if err != nil || st.Typography != DefaultTypography() || len(st.RecentRepos) != 0 {
		t.Fatalf("defaults: %+v %v", st, err)
	}
	for i := 0; i < MaxRecent+3; i++ {
		if _, err := s.AddRecent(filepath.Join("/repos", string(rune('a'+i)))); err != nil {
			t.Fatal(err)
		}
	}
	list, _ := s.AddRecent("/repos/c") // move to front
	if len(list) != MaxRecent || list[0] != "/repos/c" || list[1] != "/repos/m" {
		t.Fatalf("recent: %v", list)
	}
	st, err = s.Load()
	if err != nil || st.RecentRepos[0] != "/repos/c" || st.Typography.LineHeight != 23 {
		t.Fatalf("reload: %+v %v", st, err)
	}
}

func TestPartialAndBrokenFile(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	if err := os.WriteFile(s.Path(), []byte(`{"typography":{"fontPath":"/fonts/x.ttf"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := s.Load()
	if err != nil || st.Typography.FontPath != "/fonts/x.ttf" || st.Typography.FontSize != 16 || st.Typography.FontFamily == "" {
		t.Fatalf("partial: %+v %v", st, err)
	}
	if err := os.WriteFile(s.Path(), []byte(`{not json`), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err = s.Load()
	if err == nil || st.Typography != DefaultTypography() {
		t.Fatalf("broken: %+v %v", st, err)
	}
	if _, err := s.AddRecent("/r"); err == nil {
		t.Fatal("AddRecent overwrote a broken settings file")
	}
	if b, _ := os.ReadFile(s.Path()); string(b) != `{not json` {
		t.Fatalf("broken file was rewritten: %q", b)
	}
}

func TestInlaysDefaultAndKept(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	st, _ := s.Load()
	if !st.Inlays.UseCounts || !st.Inlays.InferredTypes || !st.Inlays.LastAuthor {
		t.Fatalf("all inlays are on by default: %+v", st.Inlays)
	}
	// a file from before this setting, and a file naming only one of them
	os.WriteFile(filepath.Join(dir, FileName), []byte(`{"version":1,"inlays":{"useCounts":false}}`), 0o600)
	st, err := s.Load()
	if err != nil || st.Inlays.UseCounts || !st.Inlays.InferredTypes || !st.Inlays.LastAuthor {
		t.Fatalf("one named: %+v %v", st.Inlays, err)
	}
	if err := s.SetInlays(Inlays{UseCounts: true, InferredTypes: false}); err != nil {
		t.Fatal(err)
	}
	st, _ = NewStore(dir).Load()
	if !st.Inlays.UseCounts || st.Inlays.InferredTypes || st.Inlays.LastAuthor {
		t.Fatalf("saved: %+v", st.Inlays)
	}
}

func TestViewDefaultAndKept(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	st, _ := s.Load()
	if !st.View.Wrap || !st.View.Minimap || !st.View.DocTypeset {
		t.Fatalf("all reading aids are on by default: %+v", st.View)
	}
	// a file from before this setting keeps the defaults; one naming a key keeps the others
	os.WriteFile(filepath.Join(dir, FileName), []byte(`{"version":1,"inlays":{"useCounts":false}}`), 0o600)
	if st, err := s.Load(); err != nil || !st.View.Wrap || !st.View.Minimap || !st.View.DocTypeset {
		t.Fatalf("old file: %+v %v", st.View, err)
	}
	os.WriteFile(filepath.Join(dir, FileName), []byte(`{"version":1,"view":{"minimap":false}}`), 0o600)
	if st, err := s.Load(); err != nil || !st.View.Wrap || st.View.Minimap || !st.View.DocTypeset {
		t.Fatalf("one named: %+v %v", st.View, err)
	}
	if err := s.SetView(View{Wrap: false, Minimap: true, DocTypeset: false}); err != nil {
		t.Fatal(err)
	}
	st, _ = NewStore(dir).Load()
	if st.View.Wrap || !st.View.Minimap || st.View.DocTypeset {
		t.Fatalf("saved: %+v", st.View)
	}
}
