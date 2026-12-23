package lsp

import (
	"context"

	"github.com/itda-work/code-reader/internal/repo"
)

// HoverAnswer is what the server says about the name at a place.
type HoverAnswer struct {
	State  AnswerState `json:"state"` // final only from a ready server
	Reason string      `json:"reason,omitempty"`
	Server Status      `json:"server"`
	// Text is markdown. Links to files are rewritten to "place:N", an index
	// into Places; no absolute path is left in a link. "" : nothing to say.
	Text      string     `json:"text"`
	Lang      string     `json:"lang"` // language of code blocks without a name
	Truncated bool       `json:"truncated"`
	Places    []Location `json:"places"` // through repo.Locate, as every answer
	Start     Position   `json:"start"`
	End       Position   `json:"end"`
}

// Highlight is one place in the file with the same name.
type Highlight struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
	Kind  string   `json:"kind"` // "read", "write" or "text" (not said)
}

// HighlightAnswer is the result of Highlights.
type HighlightAnswer struct {
	State     AnswerState `json:"state"`
	Reason    string      `json:"reason,omitempty"`
	Server    Status      `json:"server"`
	Hash      string      `json:"hash"`  // content the places are for
	Items     []Highlight `json:"items"` // sorted; at most 5000
	Truncated bool        `json:"truncated"`
}

// Hover asks what the name at rel:at is.
func (m *Manager) Hover(_ context.Context, rel string, at Position) HoverAnswer {
	st, why := m.notYet(rel, "설명")
	return HoverAnswer{State: AnswerUnavailable, Reason: why, Server: st, Lang: string(LangOf(rel)), Places: []Location{}, Start: at, End: at}
}

// Highlights asks where in rel the name at rel:at is.
func (m *Manager) Highlights(_ context.Context, rel string, _ Position) HighlightAnswer {
	st, why := m.notYet(rel, "같은 이름 찾기")
	return HighlightAnswer{State: AnswerUnavailable, Reason: why, Server: st, Items: []Highlight{}}
}

// notYet says why a question about rel has no answer when none of the servers
// is asked it yet. It starts nothing.
func (m *Manager) notYet(rel, what string) (Status, string) {
	if _, err := repo.CleanRel(rel); err != nil {
		st := Status{State: StateMissing, Message: "잘못된 경로입니다."}
		return st, unavailable(st)
	}
	l := LangOf(rel)
	if l == "" {
		st := Status{State: StateMissing, Message: "언어 서버가 없는 파일입니다."}
		return st, unavailable(st)
	}
	if !m.Trusted() {
		st := Status{Lang: l, State: StateUntrusted}
		return st, unavailable(st)
	}
	return m.Status(l), "이 언어의 " + what + "은(는) 아직 없습니다."
}
