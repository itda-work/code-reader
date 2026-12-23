package changes

import (
	"errors"

	"github.com/itda-work/code-reader/internal/gitlist"
	"github.com/itda-work/code-reader/internal/readmarks"
	"github.com/itda-work/code-reader/internal/repo"
)

// keepable tells whether the text of the file at path, from the work tree, may
// be kept in the app's data.
func (b *Inbox) keepable(path string) bool { return b.o.Secret != nil && !b.o.Secret(path) }

// toKeep is the text to keep of f, nil for one that is not: a secret file by
// its name, a link, and what is binary, not UTF-8 or too large.
func (b *Inbox) toKeep(path string, f *repo.File) *string {
	if f == nil || f.Kind != repo.KindText || f.InvalidUTF8 || !b.keepable(path) {
		return nil
	}
	return &f.Content
}

// ReadText is the whole text of path as it was when its declaration key was
// last marked read, nil when there is none to give. As with Text, only a file
// of the last scan has one.
func (b *Inbox) ReadText(id int, path, key string) (*string, error) {
	if !b.trusted() {
		return nil, nil
	}
	_, set, ok, err := b.file(id, path)
	if !ok || err != nil || set.Scope != Work {
		return nil, err
	}
	store, prefix, err := b.marks()
	if err != nil || !b.keepable(prefix+path) { // the list of names may have grown since
		return nil, err
	}
	text, ok := store.Text(prefix+path, key)
	if !ok || !b.trusted() {
		return nil, nil
	}
	if _, ok := b.current(id); !ok {
		return nil, nil
	}
	return &text, nil
}

// Kept is how many bytes of texts are kept.
type Kept struct {
	Here int64 `json:"here"` // for this work tree
	All  int64 `json:"all"`
}

var errNoWorkTree = errors.New("git 저장소가 아니어서 이 폴더에 따로 남긴 사본이 없습니다")

// KeptTexts counts the texts kept. As with ClearTexts trust is not needed: what
// is kept must not stay out of reach because trust was taken back.
func (b *Inbox) KeptTexts() Kept {
	k := Kept{All: readmarks.KeptAll(b.o.DataDir)}
	if root, _, err := gitlist.WorkTreeOf(b.folder()); err == nil {
		k.Here = b.storeOf(root).Kept()
	}
	return k
}

// ClearTexts deletes the texts kept for this work tree, or all. Marks stay.
func (b *Inbox) ClearTexts(all bool) error {
	if all {
		return readmarks.ClearAll(b.o.DataDir)
	}
	root, _, err := gitlist.WorkTreeOf(b.folder())
	if err != nil {
		return errNoWorkTree
	}
	return b.storeOf(root).Clear()
}
