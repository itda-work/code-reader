package lsp

import (
	"context"
	"errors"

	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/settings"
)

// CheckState says how far looking for errors is.
type CheckState string

const (
	CheckOff       CheckState = "off"
	CheckUntrusted CheckState = "untrusted"
	CheckMissing   CheckState = "missing" // no server, or no cargo
	CheckWaiting   CheckState = "waiting" // never finished yet
	CheckRunning   CheckState = "running" // CheckedAt > 0: the numbers are of the run before
	CheckDone      CheckState = "done"    // the tool ran to its end (errors or not)
	CheckFailed    CheckState = "failed"  // it could not: Reason
)

// Coverage says whether no problem in a file means anything.
type Coverage string

const (
	CoverChecked Coverage = "checked" // the tool looked at all of it
	CoverPartial Coverage = "partial" // something kept it from that: FileReason
	CoverNone    Coverage = "none"    // the file was not part of the check
)

// Problem is one error or warning of a tool.
type Problem struct {
	Path          string   `json:"path"`
	Start         Position `json:"start"`
	End           Position `json:"end"`
	Severity      string   `json:"severity"` // "error" or "warning"
	Code          string   `json:"code,omitempty"`
	Message       string   `json:"message"` // plain text, first paragraph, home as ~
	Unused        bool     `json:"unused,omitempty"`
	MissingModule bool     `json:"missingModule,omitempty"` // not installed here: not a fault of the code
}

// ProblemAnswer is what is known of the errors of a file or of the folder. No
// items mean "nothing wrong" only with State "done" and File "checked".
type ProblemAnswer struct {
	State      CheckState `json:"state"`
	Reason     string     `json:"reason,omitempty"`
	Tool       string     `json:"tool"`      // "cargo check", "ty", "gopls", ...
	Whole      bool       `json:"whole"`     // cargo only: exit 0 and build-finished success
	CheckedAt  int64      `json:"checkedAt"` // unix ms, 0: never
	TookMs     int64      `json:"tookMs"`
	Stale      bool       `json:"stale"`  // files changed after the check began
	Manual     bool       `json:"manual"` // not run by itself any more (off by setting, or too slow)
	File       Coverage   `json:"file"`
	FileReason string     `json:"fileReason,omitempty"`
	Hash       string     `json:"hash"` // content of the file the places are for
	Errors     int        `json:"errors"`
	Warnings   int        `json:"warnings"`
	Items      []Problem  `json:"items"`
	Truncated  bool       `json:"truncated"`
}

// ProblemsMoved tells the screen to ask again.
type ProblemsMoved struct {
	Lang Lang `json:"lang"`
}

// errNoCheck: nothing looks for errors in this language yet.
var errNoCheck = errors.New("이 언어의 오류 검사는 아직 없습니다")

// Problems gives what is known of the errors in rel.
func (m *Manager) Problems(_ context.Context, rel string) ProblemAnswer {
	if _, err := repo.CleanRel(rel); err != nil {
		return noProblems(CheckMissing, "잘못된 경로입니다.")
	}
	return m.unchecked(LangOf(rel))
}

// FolderProblems gives what is known of the errors in the files of language l.
func (m *Manager) FolderProblems(_ context.Context, l Lang) ProblemAnswer { return m.unchecked(l) }

// CheckNow looks for errors in language l again, also where that does not
// happen by itself.
func (m *Manager) CheckNow(Lang) error {
	if !m.Trusted() {
		return ErrNotTrusted
	}
	return errNoCheck
}

// SetProblems changes Options.Problems while the folder is open.
func (m *Manager) SetProblems(mode string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.o.Problems = mode
}

func (m *Manager) problemsMode() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.o.Problems == "" {
		return settings.ProblemsAuto
	}
	return m.o.Problems
}

// unchecked is the answer when nothing looks for errors in l yet: never "done",
// which would read as "no errors".
func (m *Manager) unchecked(l Lang) ProblemAnswer {
	switch {
	case l == "":
		return noProblems(CheckMissing, "오류를 찾는 도구가 없는 파일입니다.")
	case m.problemsMode() == settings.ProblemsOff:
		return noProblems(CheckOff, "")
	case !m.Trusted():
		return noProblems(CheckUntrusted, "이 폴더를 신뢰하지 않아 오류를 찾지 않았습니다.")
	}
	return noProblems(CheckMissing, errNoCheck.Error()+".")
}

func noProblems(st CheckState, why string) ProblemAnswer {
	return ProblemAnswer{State: st, Reason: why, File: CoverNone, Items: []Problem{}}
}
