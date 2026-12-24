package core

import (
	"context"

	"github.com/itda-work/code-reader/internal/chat"
	"github.com/itda-work/code-reader/internal/lsp"
)

// facts answers the conversation's questions about the code with the language
// servers of one folder: m is the manager that was made together with the
// conversation. The one that is current could be of the next folder already,
// while the conversation about this one still ends.
//
// Only places, names and the state are passed on. Previews, details, reasons and
// messages stay here: they hold text of files outside the folder, what a server
// wrote before it died, and paths of this machine.
func facts(m *lsp.Manager) chat.FactFinder {
	return func(ctx context.Context, f chat.Fact) chat.Facts {
		ctx = lsp.RunningOnly(ctx)
		m.CheckDisk(ctx) // the text of the lines is read now; the places must be as new
		at := lsp.Position{Line: f.Line, Col: f.Col}
		var out chat.Facts
		switch f.What {
		case chat.Definition, chat.References, chat.Implementations:
			ask := map[string]func(context.Context, string, lsp.Position) lsp.Answer{
				chat.Definition: m.Definition, chat.References: m.References, chat.Implementations: m.Implementation}[f.What]
			a := ask(ctx, f.Path, at)
			out.State, out.Why = factState(a.State, a.Server)
			for _, l := range a.Items {
				out.Places = append(out.Places, factPlace(l, ""))
			}
		case chat.Callers, chat.Callees:
			side := lsp.SideIn
			if f.What == chat.Callees {
				side = lsp.SideOut
			}
			a := m.Calls(ctx, f.Path, at, "", side)
			out.State, out.Why = factState(a.State, a.Server)
			if out.State == chat.FactsComplete && (a.Short || a.Others > 0 || side == lsp.SideIn && a.Uses == nil) {
				out.State = chat.FactsPartial
			}
			if a.Root != nil {
				p := factPlace(a.Root.Location, a.Root.Name)
				out.Root, out.Others = &p, a.Others
			}
			for _, e := range a.Edges {
				if side == lsp.SideOut || len(e.Sites) == 0 {
					out.Places = append(out.Places, factPlace(e.Node.Location, e.Node.Name))
					continue
				}
				for _, s := range e.Sites {
					p := factPlace(s, e.Node.Name)
					if s.Path == "" {
						p = factPlace(e.Node.Location, e.Node.Name)
					}
					out.Places = append(out.Places, p)
				}
			}
			for _, l := range a.Elsewhere {
				out.Elsewhere = append(out.Elsewhere, factPlace(l, ""))
			}
		default:
			out.State, out.Why = chat.FactsNone, chat.WhyFailed
		}
		return out
	}
}

func factPlace(l lsp.Location, name string) chat.FactPlace {
	p := chat.FactPlace{Path: l.Path, Line: l.Start.Line, Name: name}
	if l.Path == "" {
		p.Line = 0
		if l.Source != nil {
			p.Library = l.Source.Label
		}
	}
	return p
}

func factState(s lsp.AnswerState, st lsp.Status) (chat.FactState, string) {
	switch s {
	case lsp.AnswerFinal:
		return chat.FactsComplete, ""
	case lsp.AnswerProvisional:
		return chat.FactsPartial, ""
	case lsp.AnswerCounting:
		return chat.FactsIndexing, ""
	}
	switch st.State {
	case lsp.StateStopped:
		return chat.FactsNone, chat.WhyNotRunning
	case lsp.StateUntrusted:
		return chat.FactsNone, chat.WhyNotTrusted
	case lsp.StateMissing:
		return chat.FactsNone, chat.WhyNoServer
	}
	return chat.FactsNone, chat.WhyFailed
}
