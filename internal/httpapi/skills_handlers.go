package httpapi

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/oscarprdev/my-skills-directory/backend/internal/fsutil"
	"github.com/oscarprdev/my-skills-directory/backend/internal/skills"
)

type skillResponse struct {
	Name        string    `json:"name"`
	Description string    `json:"description"`
	FileCount   int       `json:"fileCount"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type skillDetailResponse struct {
	skillResponse
	Body  string        `json:"body"`
	Files []fsutil.File `json:"files"`
}

func (s *server) toResponse(sk skills.Skill) skillResponse {
	return skillResponse{
		Name:        sk.Name,
		Description: sk.Description,
		FileCount:   sk.FileCount,
		UpdatedAt:   sk.UpdatedAt,
	}
}

func (s *server) listSkills(w http.ResponseWriter, _ *http.Request) {
	list, err := s.Skills.List()
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]skillResponse, 0, len(list))
	for _, sk := range list {
		out = append(out, s.toResponse(sk))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) getSkill(w http.ResponseWriter, r *http.Request) {
	d, err := s.Skills.Get(chi.URLParam(r, "name"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, skillDetailResponse{
		skillResponse: s.toResponse(d.Skill),
		Body:          d.Body,
		Files:         d.Files,
	})
}

func (s *server) getSkillFile(w http.ResponseWriter, r *http.Request) {
	data, err := s.Skills.ReadFile(chi.URLParam(r, "name"), chi.URLParam(r, "*"))
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write(data)
}
