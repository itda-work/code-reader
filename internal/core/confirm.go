package core

import (
	"errors"
	"path/filepath"

	"github.com/itda-work/code-reader/internal/author"
)

// TrustQuestion is what the user is asked before a folder is trusted. The
// shell shows it outside the web view, so that no script on the screen can
// answer it, and gives back the title of the button pressed.
type TrustQuestion struct {
	Title   string
	Message string // the folder's path on the first line, then what trust does
	Yes, No string // button titles; No is also the answer of the Esc key
}

// ConfirmTrust asks the user and returns the title of the button pressed.
// Only the question's Yes, without an error, trusts the folder: a closed
// window, an error and an answer nobody offered all mean No.
type ConfirmTrust func(TrustQuestion) (answer string, err error)

var (
	// ErrNoConfirm: the shell gave no way to ask, so nothing can be trusted.
	ErrNoConfirm = errors.New("이 앱에 확인 창이 없어 폴더를 신뢰할 수 없습니다")
	// ErrAsking: one question at a time.
	ErrAsking = errors.New("신뢰할지 묻는 창이 이미 떠 있습니다")
)

// maxPath is longer than any path macOS opens, so a shown path is never cut.
const maxPath = 4096

func trustQuestion(path string) TrustQuestion {
	return TrustQuestion{
		Title: "이 폴더를 신뢰할까요?",
		Message: author.Clean(path, maxPath) + "\n\n" +
			"신뢰하면 이 폴더와, 폴더 밖이라도 cargo가 닿는 곳의 빌드 스크립트와 proc macro가 이 기기에서 실행됩니다. " +
			"Go 저장소의 C 코드(cgo)는 C 컴파일러로 컴파일됩니다. " +
			"언어 서버가 저장소의 설정 파일과 그것이 가리키는 폴더 밖의 파일을 읽고, 앱이 git 이력을 읽습니다.\n\n" +
			"직접 켜려던 것이 아니면 취소하세요.",
		Yes: "신뢰",
		No:  "취소",
	}
}

// askTrust asks the user whether to trust the folder at path (a real path)
// and reports a plain yes. It does not wait for a question already open.
func (c *Core) askTrust(path string) (bool, error) {
	if c.opts.ConfirmTrust == nil {
		return false, ErrNoConfirm
	}
	if !c.asking.CompareAndSwap(false, true) {
		return false, ErrAsking
	}
	defer c.asking.Store(false)
	q := trustQuestion(path)
	answer, err := c.opts.ConfirmTrust(q)
	return err == nil && answer == q.Yes, nil
}

// sameFolder reports whether path still leads to itself: trust is recorded by
// real path, so a link put in its place meanwhile would trust another folder.
func sameFolder(path string) bool {
	real, err := filepath.EvalSymlinks(path)
	return err == nil && real == path
}
