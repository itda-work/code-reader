package core

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/itda-work/code-reader/internal/changes"
	"github.com/itda-work/code-reader/internal/chat"
	"github.com/itda-work/code-reader/internal/lsp"
	"github.com/itda-work/code-reader/internal/outside"
	"github.com/itda-work/code-reader/internal/places"
	"github.com/itda-work/code-reader/internal/readmarks"
	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/settings"
)

// filled is a value of v's type with something in every field, so that none is
// left out of its JSON.
func filled(v any) any {
	var fill func(v reflect.Value)
	fill = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Struct:
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() {
					fill(v.Field(i))
				}
			}
		case reflect.Pointer:
			v.Set(reflect.New(v.Type().Elem()))
		case reflect.Slice:
			v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		case reflect.String:
			v.SetString("x")
		case reflect.Bool:
			v.SetBool(true)
		case reflect.Int, reflect.Int64:
			v.SetInt(1)
		case reflect.Uint32, reflect.Uint64:
			v.SetUint(1)
		}
	}
	p := reflect.New(reflect.TypeOf(v))
	fill(p.Elem())
	return p.Interface()
}

// The answers have the fields the screen's contract names, no more and no less.
func TestAnswersMatchTypes(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "frontend", "src", "lib", "bridge", "types.ts"))
	if err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]any{
		"CommitRow": changes.CommitRow{}, "ChangedFile": changes.File{}, "ChangeSet": changes.Set{},
		"ChangeSides": changes.Sides{}, "ReadMark": readmarks.Mark{},
		"Hunk": changes.Hunk{}, "ChangeReasons": changes.Reasons{}, "HunkReasons": changes.HunkReasons{}, "CommitReason": changes.CommitText{}, "TestReason": changes.NewTest{},
		"ReasonGroup": changes.ReasonGroup{}, "ReasonRow": ReasonRow{}, "AskedReason": chat.AskedReason{}, "AskedReasons": AskedReasons{},
		"keptTexts": changes.Kept{}, // written where it is given
		"AppInfo":   AppInfo{}, "FileData": OutsideFile{}, "OutsideSource": outside.Source{}, "RepoImage": repo.Image{},
		"LangStatus": lsp.Status{}, "Answer": lsp.Answer{}, "HoverAnswer": lsp.HoverAnswer{}, "Highlight": lsp.Highlight{}, "HighlightAnswer": lsp.HighlightAnswer{},
		"Problem": lsp.Problem{}, "ProblemAnswer": lsp.ProblemAnswer{}, "Location": lsp.Location{},
		"Inlays": settings.Inlays{}, "ViewSettings": settings.View{}, "ScreenSettings": ScreenSettings{},
		"ServerInfo": ServerInfo{}, "SettingsInfo": SettingsInfo{},
		"ToolCall": chat.ToolCall{}, "ChatPanelState": settings.ChatPanel{},
		"Places": places.Places{}, "PlaceTab": places.Tab{}, "PlaceFile": places.File{},
	} {
		_, body, ok := strings.Cut(string(src), "export interface "+name+" {\n")
		if name == "keptTexts" {
			_, body, ok = strings.Cut(string(src), "keptTexts(): Promise<{ ")
			body, _, _ = strings.Cut(body, " }>")
			body = "  " + strings.ReplaceAll(body, "; ", "\n  ") + "\n}"
		}
		if !ok {
			t.Errorf("types.ts has no %s", name)
			continue
		}
		body, _, _ = strings.Cut(body, "\n}")
		var want []string
		for _, m := range regexp.MustCompile(`(?m)^  (\w+)\??:`).FindAllStringSubmatch(body, -1) {
			want = append(want, m[1])
		}
		switch name {
		case "Location": // the text search gives the same type (internal/search)
			want = slices.DeleteFunc(want, func(s string) bool { return s == "previewCol" || s == "lineHash" })
		case "ReadMark": // the name of the kept text is not for the screen
			want = append(want, "text")
		}
		slices.Sort(want)
		b, err := json.Marshal(filled(v))
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		var got map[string]any
		json.Unmarshal(b, &got)
		if keys := slices.Sorted(maps.Keys(got)); !slices.Equal(keys, want) {
			t.Errorf("%s:\n Go    %v\n types %v", name, keys, want)
		}
	}
}

// The screen's functions, the app's methods and the test tool's branches have the
// same names. (tools/harness checks its list of methods against app.go.)
func TestBridgesCallWhatIsBound(t *testing.T) {
	bound := appMethods(t)
	for file, call := range map[string]string{
		"frontend/src/lib/bridge/wails.ts": `\bapp\.(\w+)\(`,
		"frontend/src/lib/bridge/http.ts":  `\bcall(?:<[^(]*>)?\("(\w+)"`,
		"tools/harness/main.go":            `(?:case |, )"(\w+)"`,
	} {
		src, err := os.ReadFile(filepath.Join("..", "..", file))
		if err != nil {
			t.Fatal(err)
		}
		var called []string
		for _, m := range regexp.MustCompile(call).FindAllSubmatch(src, -1) {
			called = append(called, string(m[1]))
		}
		for _, m := range bound {
			if m == "DragWindow" && strings.HasSuffix(file, "http.ts") { // no window there
				continue
			}
			if !slices.Contains(called, m) {
				t.Errorf("%s does not have %s", file, m)
			}
		}
		if strings.HasSuffix(file, ".ts") {
			for _, c := range called {
				if !slices.Contains(bound, c) {
					t.Errorf("%s calls %s, which app.go does not have", file, c)
				}
			}
		}
	}
}
