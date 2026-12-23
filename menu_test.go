package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every item of the 보기 menu sends a command the screen knows, every command has
// an item, and no two items have one key.
func TestViewMenu(t *testing.T) {
	src, err := os.ReadFile("frontend/src/lib/bridge/types.ts")
	if err != nil {
		t.Fatal(err)
	}
	union := regexp.MustCompile(`(?s)export type MenuCommand =(.*?);`).FindSubmatch(src)
	if union == nil {
		t.Fatal("MenuCommand is not in types.ts")
	}
	var known []string
	for _, m := range regexp.MustCompile(`"(\w+)"`).FindAllSubmatch(union[1], -1) {
		known = append(known, string(m[1]))
	}

	var sent, used []string
	for _, it := range viewMenu(func(c string) { sent = append(sent, c) }).Items {
		if it.Click == nil {
			continue
		}
		it.Click(nil)
		var mods []string
		for _, m := range it.Accelerator.Modifiers {
			mods = append(mods, string(m))
		}
		slices.Sort(mods)
		key := strings.Join(append(mods, it.Accelerator.Key), " ")
		if slices.Contains(used, key) {
			t.Errorf("%s: %q is taken", it.Label, key)
		}
		used = append(used, key)
	}
	slices.Sort(sent)
	slices.Sort(known)
	if len(known) == 0 || !slices.Equal(sent, known) {
		t.Errorf("the menu sends\n%q\nthe screen knows\n%q", sent, known)
	}
}
