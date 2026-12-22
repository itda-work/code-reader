package chat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Saved is the last conversation of a folder. Only its id is kept: the words
// are in Claude Code's own record, which the app does not read.
type Saved struct {
	Session string    `json:"session"`
	At      time.Time `json:"at"` // the last question
}

// store keeps the sessions of all folders in one file of the app's data folder.
type store struct {
	mu   sync.Mutex
	path string
}

const storeFile = "chats.json"

func newStore(dataDir string) *store { return &store{path: filepath.Join(dataDir, storeFile)} }

func (s *store) load() map[string]Saved {
	all := map[string]Saved{}
	data, err := os.ReadFile(s.path)
	if err != nil || json.Unmarshal(data, &all) != nil {
		return map[string]Saved{}
	}
	return all
}

// get returns the saved session of the folder at root, nil if there is none.
func (s *store) get(root string) *Saved {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.load()[root]
	if !ok || !sessionID.MatchString(v.Session) {
		return nil
	}
	return &v
}

// set remembers v for root; nil forgets it.
func (s *store) set(root string, v *Saved) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := s.load()
	if v == nil {
		delete(all, root)
	} else {
		all[root] = *v
	}
	data, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), storeFile+".*.tmp")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}
