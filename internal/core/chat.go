package core

import (
	"github.com/itda-work/code-reader/internal/chat"
	"github.com/itda-work/code-reader/internal/lsp"
	"github.com/itda-work/code-reader/internal/repo"
	"github.com/itda-work/code-reader/internal/settings"
)

// EventChat carries a chat.Event: how the answer to a question comes along.
const EventChat = "chat"

// newChat makes the conversation about r. m is the manager of the same folder:
// the conversation never asks the one that is current (see facts).
func (c *Core) newChat(r *repo.Repo, m *lsp.Manager) *chat.Chat {
	return chat.New(chat.Options{
		Repo: r, DataDir: c.dataDir, Finder: c.opts.Finder,
		// read again for every start, so an edit of the file counts at once
		Settings: func() settings.Chat { st, _ := c.store.Load(); return st.Chat },
		Facts:    facts(m),
		Emit: func(e chat.Event) {
			if c.emit != nil {
				c.emit.Emit(EventChat, e)
			}
		},
	})
}

func (c *Core) conversation() (*chat.Chat, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.chat == nil {
		return nil, ErrNoRepo
	}
	return c.chat, nil
}

// ChatState returns what the conversation about the open folder is at.
func (c *Core) ChatState() (chat.State, error) {
	ch, err := c.conversation()
	if err != nil {
		return chat.State{}, err
	}
	return ch.State(), nil
}

// ChatAsk sends a question to the user's Claude Code; the answer comes as
// EventChat. The first question starts it.
func (c *Core) ChatAsk(q chat.Question) (chat.Asked, error) {
	ch, err := c.conversation()
	if err != nil {
		return chat.Asked{}, err
	}
	return ch.Ask(q)
}

// ChatAttach tells what would go along with a question, without sending it.
func (c *Core) ChatAttach(q chat.Question) (chat.Attached, error) {
	ch, err := c.conversation()
	if err != nil {
		return chat.Attached{}, err
	}
	return ch.Attach(q)
}

// ChatStop ends the answer being given. The conversation goes on.
func (c *Core) ChatStop() {
	if ch, err := c.conversation(); err == nil {
		ch.Stop()
	}
}

// ChatNew ends the conversation; the next question starts a new one.
func (c *Core) ChatNew() (chat.State, error) {
	ch, err := c.conversation()
	if err != nil {
		return chat.State{}, err
	}
	return ch.Renew(), nil
}

// ChatResume goes on with the folder's last conversation.
func (c *Core) ChatResume() (chat.State, error) {
	ch, err := c.conversation()
	if err != nil {
		return chat.State{}, err
	}
	return ch.Resume()
}

// CheckPlaces looks up places an answer names, in the open folder.
func (c *Core) CheckPlaces(places []chat.Place) ([]chat.Checked, error) {
	ch, err := c.conversation()
	if err != nil {
		return nil, err
	}
	return ch.Check(places), nil
}

// ChatPanel returns how the panel was left.
func (c *Core) ChatPanel() settings.ChatPanel {
	st, _ := c.store.Load()
	return settings.ChatPanel(st.ChatPanel)
}

// SetChatPanel saves how the panel is left.
func (c *Core) SetChatPanel(p settings.ChatPanel) (settings.ChatPanel, error) {
	return c.store.SetChatPanel(p)
}
