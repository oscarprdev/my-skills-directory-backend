package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/go-chi/chi/v5"

	"github.com/oscarprdev/my-skills-directory/backend/internal/agent"
	"github.com/oscarprdev/my-skills-directory/backend/internal/catalog"
	"github.com/oscarprdev/my-skills-directory/backend/internal/skills"
)

type creatorStatus struct {
	Enabled  bool   `json:"enabled"`
	Provider string `json:"provider"`
}

func (s *server) creatorStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, creatorStatus{Enabled: s.CreatorEnabled, Provider: s.CreatorProvider})
}

func (s *server) createSession(w http.ResponseWriter, _ *http.Request) {
	sess, err := s.Sessions.Create()
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeSnapshot(w, http.StatusCreated, sess)
}

func (s *server) getSession(w http.ResponseWriter, r *http.Request) {
	sess, err := s.Sessions.Get(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeSnapshot(w, http.StatusOK, sess)
}

func (s *server) deleteSession(w http.ResponseWriter, r *http.Request) {
	if err := s.Sessions.Delete(chi.URLParam(r, "id")); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) getDraftFile(w http.ResponseWriter, r *http.Request) {
	sess, err := s.Sessions.Get(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, err)
		return
	}
	content, err := sess.Workspace().Read(chi.URLParam(r, "*"))
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte(content))
}

func (s *server) writeSnapshot(w http.ResponseWriter, status int, sess *agent.Session) {
	snap, err := sess.Snapshot()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, status, snap)
}

type messageRequest struct {
	Message string `json:"message"`
}

// postMessage runs the agent on one user message and streams its events as Server-Sent Events.
// Closing the connection cancels the run.
func (s *server) postMessage(w http.ResponseWriter, r *http.Request) {
	sess, err := s.Sessions.Get(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, err)
		return
	}
	var req messageRequest
	if err := decodeJSON(r, &req); err != nil || strings.TrimSpace(req.Message) == "" {
		writeMessage(w, http.StatusBadRequest, "message is required")
		return
	}
	if sess.Busy() {
		writeError(w, agent.ErrBusy)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeMessage(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	var mu sync.Mutex
	emit := func(e agent.Event) {
		mu.Lock()
		defer mu.Unlock()
		data, err := json.Marshal(e)
		if err != nil {
			return
		}
		fmt.Fprintf(w, "data: %s\n\n", data)
		flusher.Flush()
	}

	if err := s.Creator.Run(r.Context(), sess, strings.TrimSpace(req.Message), emit); err != nil {
		if errors.Is(err, agent.ErrBusy) {
			emit(agent.Event{Type: agent.EventError, Text: err.Error()})
		}
		// Other errors were already streamed as error events by the agent.
		emit(agent.Event{Type: agent.EventDone})
	}
}

type saveRequest struct {
	Name      string   `json:"name"`
	Category  string   `json:"category"`
	Tags      []string `json:"tags"`
	Overwrite bool     `json:"overwrite"`
}

// saveDraft publishes the draft into the skills directory and records its metadata.
// The session stays open so the user can keep iterating and save again with overwrite.
func (s *server) saveDraft(w http.ResponseWriter, r *http.Request) {
	sess, err := s.Sessions.Get(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, err)
		return
	}
	if sess.Busy() {
		writeError(w, agent.ErrBusy)
		return
	}
	var req saveRequest
	if err := decodeJSON(r, &req); err != nil {
		writeMessage(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if !skills.ValidNewName(req.Name) {
		writeMessage(w, http.StatusBadRequest, "name must be kebab-case: lowercase letters, digits and single dashes, max 64 characters")
		return
	}
	if err := s.Skills.Publish(req.Name, sess.Workspace().Root(), req.Overwrite); err != nil {
		writeError(w, err)
		return
	}
	if _, err := s.Catalog.Set(req.Name, catalog.Entry{Category: req.Category, Tags: req.Tags}); err != nil {
		writeError(w, err)
		return
	}
	d, err := s.Skills.Get(req.Name)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.toResponse(d.Skill))
}
