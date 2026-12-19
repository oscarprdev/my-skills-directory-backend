package agent

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/oscarprdev/my-skills-directory/backend/internal/fsutil"
	"github.com/oscarprdev/my-skills-directory/backend/internal/llm"
)

var (
	ErrSessionNotFound = errors.New("session not found")
	ErrBusy            = errors.New("the agent is still working on the previous message")
)

// Suggestion is the metadata the agent proposes for the draft.
type Suggestion struct {
	Name     string   `json:"name"`
	Category string   `json:"category"`
	Tags     []string `json:"tags"`
}

// Session is one creator conversation and its draft skill.
type Session struct {
	ID        string
	CreatedAt time.Time

	workspace *Workspace
	busy      atomic.Bool

	mu         sync.RWMutex
	history    []llm.Message
	transcript []Event
	suggestion *Suggestion
}

// Workspace returns the draft folder of the session.
func (s *Session) Workspace() *Workspace { return s.workspace }

// Busy reports whether the agent is currently handling a message.
func (s *Session) Busy() bool { return s.busy.Load() }

// Snapshot is the state the UI needs to render or restore a session.
type Snapshot struct {
	ID         string        `json:"id"`
	CreatedAt  time.Time     `json:"createdAt"`
	Transcript []Event       `json:"transcript"`
	Files      []fsutil.File `json:"files"`
	Suggestion *Suggestion   `json:"suggestion"`
	Busy       bool          `json:"busy"`
}

// Snapshot returns a copy of the session state.
func (s *Session) Snapshot() (Snapshot, error) {
	files, err := s.workspace.Files()
	if err != nil {
		return Snapshot{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return Snapshot{
		ID:         s.ID,
		CreatedAt:  s.CreatedAt,
		Transcript: append([]Event{}, s.transcript...),
		Files:      files,
		Suggestion: s.suggestion,
		Busy:       s.busy.Load(),
	}, nil
}

// Suggestion returns the latest metadata proposed by the agent, if any.
func (s *Session) Suggestion() *Suggestion {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.suggestion
}

func (s *Session) record(e Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.Type != EventFiles && e.Type != EventDone {
		s.transcript = append(s.transcript, e)
	}
	if e.Suggestion != nil {
		s.suggestion = e.Suggestion
	}
}

// appendUser adds user content, merging into a trailing user message (for example tool
// results left by an interrupted run) so roles keep alternating.
func (s *Session) appendUser(blocks ...llm.Block) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := len(s.history); n > 0 && s.history[n-1].Role == llm.RoleUser {
		s.history[n-1].Content = append(s.history[n-1].Content, blocks...)
		return
	}
	s.history = append(s.history, llm.Message{Role: llm.RoleUser, Content: blocks})
}

func (s *Session) appendAssistant(blocks []llm.Block) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history = append(s.history, llm.Message{Role: llm.RoleAssistant, Content: blocks})
}

func (s *Session) messages() []llm.Message {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]llm.Message{}, s.history...)
}

// Sessions keeps creator sessions in memory, with drafts on disk under dir.
type Sessions struct {
	dir   string
	mu    sync.Mutex
	items map[string]*Session
}

// NewSessions returns a session store whose drafts live under dir.
func NewSessions(dir string) *Sessions {
	return &Sessions{dir: dir, items: map[string]*Session{}}
}

var sessionID = regexp.MustCompile(`^[a-f0-9]{24}$`)

// Create starts a new session with an empty draft.
func (m *Sessions) Create() (*Session, error) {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	id := hex.EncodeToString(buf)
	ws, err := NewWorkspace(filepath.Join(m.dir, id))
	if err != nil {
		return nil, err
	}
	s := &Session{ID: id, CreatedAt: time.Now().UTC(), workspace: ws}
	m.mu.Lock()
	m.items[id] = s
	m.mu.Unlock()
	return s, nil
}

// Get returns a session by id.
func (m *Sessions) Get(id string) (*Session, error) {
	if !sessionID.MatchString(id) {
		return nil, ErrSessionNotFound
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.items[id]
	if !ok {
		return nil, ErrSessionNotFound
	}
	return s, nil
}

// Delete forgets a session and removes its draft.
func (m *Sessions) Delete(id string) error {
	s, err := m.Get(id)
	if err != nil {
		return err
	}
	if s.busy.Load() {
		return ErrBusy
	}
	m.mu.Lock()
	delete(m.items, id)
	m.mu.Unlock()
	if err := os.RemoveAll(s.workspace.Root()); err != nil {
		return fmt.Errorf("remove draft: %w", err)
	}
	return nil
}
