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
	if err := s.SetView(View{Wrap: false, Minimap: true, DocTypeset: false, Problems: ProblemsAuto}); err != nil {
		t.Fatal(err)
	}
	st, _ = NewStore(dir).Load()
	if st.View.Wrap || !st.View.Minimap || st.View.DocTypeset {
		t.Fatalf("saved: %+v", st.View)
	}
}

// What this version added keeps its default in a file that does not name it.
func TestNewKeysDefaultAndKept(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	put := func(body string) Settings {
		t.Helper()
		if err := os.WriteFile(s.Path(), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		st, err := s.Load()
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	def := View{Wrap: true, Minimap: true, DocTypeset: true, Hover: true, SameName: true, Problems: ProblemsAuto}
	if st, _ := s.Load(); st.View != def || st.CodeSize != 0 || !st.Reopens() {
		t.Errorf("first run: %+v", st)
	}
	if st := put(`{"version":1,"view":{"wrap":true,"minimap":true,"docTypeset":true}}`); st.View != def || st.CodeSize != 0 || !st.Reopens() {
		t.Errorf("an old file: %+v", st)
	}
	st := put(`{"version":1,"view":{"hover":false,"problems":"off"},"codeSize":20,"reopen":false}`)
	want := def
	want.Hover, want.Problems = false, ProblemsOff
	if st.View != want || st.CodeSize != 20 || st.Reopens() {
		t.Errorf("named: %+v", st)
	}
	// written by hand, but not possible
	for _, n := range []string{"9", "33", "-1", "4000"} {
		if st := put(`{"view":{"problems":"always"},"codeSize":` + n + `}`); st.View != def || st.CodeSize != 0 {
			t.Errorf("%s: %+v", n, st)
		}
	}

	put(`{"version":1,"typography":{"fontSize":13,"lineHeight":19}}`)
	for _, px := range []int{MinCodeSize, 21, MaxCodeSize, 0} {
		if err := s.SetCodeSize(px); err != nil {
			t.Errorf("%d: %v", px, err)
		}
		if st, _ := s.Load(); st.CodeSize != px || st.Typography.FontSize != 13 || st.Typography.LineHeight != 19 {
			t.Errorf("%d: %+v", px, st)
		}
	}
	for _, px := range []int{-1, 1, MinCodeSize - 1, MaxCodeSize + 1, 1 << 40} {
		if err := s.SetCodeSize(px); err == nil {
			t.Errorf("%d is saved", px)
		}
	}
	for _, on := range []bool{false, true} {
		if err := s.SetReopen(on); err != nil {
			t.Error(err)
		}
		if st, _ := s.Load(); st.Reopens() != on {
			t.Errorf("reopen %v is not kept", on)
		}
	}
	for _, p := range []string{"", "always"} {
		v := def
		v.Problems = p
		if err := s.SetView(v); err == nil {
			t.Errorf("problems %q is saved", p)
		}
	}
	os.WriteFile(s.Path(), []byte(`{not json`), 0o600)
	if s.SetCodeSize(20) == nil || s.SetReopen(false) == nil {
		t.Error("a broken file was written over")
	}
	if b, _ := os.ReadFile(s.Path()); string(b) != `{not json` {
		t.Errorf("%q", b)
	}
}

// Who had seen the notice of the conversation before the reader's tools came is
// shown the new one, once. The rest of the panel stays as it was left.
func TestNoticeIsNew(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(`{"version":1,"chatPanel":{"open":true,"width":500,"noticed":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewStore(dir)
	st, err := s.Load()
	if got := ChatPanel(st.ChatPanel); err != nil || got != (ChatPanel{Open: true, Width: 500}) {
		t.Errorf("%+v %v", got, err)
	}
	if _, err := s.SetChatPanel(ChatPanel{Open: true, Width: 500, Noticed: true}); err != nil {
		t.Fatal(err)
	}
	if st, _ = NewStore(dir).Load(); !st.ChatPanel.Noticed {
		t.Error("not kept")
	}
}

// Having seen where questions go is not having seen what goes out for a reason.
func TestReasonsNoticeIsItsOwn(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	if _, err := s.SetChatPanel(ChatPanel{Noticed: true}); err != nil {
		t.Fatal(err)
	}
	if st, _ := NewStore(dir).Load(); st.ChatPanel.ReasonsNoticed || !st.ChatPanel.Noticed {
		t.Errorf("%+v", st.ChatPanel)
	}
	if _, err := s.SetChatPanel(ChatPanel{ReasonsNoticed: true}); err != nil {
		t.Fatal(err)
	}
	if st, _ := NewStore(dir).Load(); !st.ChatPanel.ReasonsNoticed || st.ChatPanel.Noticed {
		t.Errorf("control: %+v", st.ChatPanel)
	}
}
