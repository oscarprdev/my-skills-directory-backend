package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/oscarprdev/my-skills-directory-backend/internal/catalog"
	"github.com/oscarprdev/my-skills-directory-backend/internal/fsutil"
	"github.com/oscarprdev/my-skills-directory-backend/internal/install"
	"github.com/oscarprdev/my-skills-directory-backend/internal/skills"
	"github.com/oscarprdev/my-skills-directory-backend/internal/workspace"
)

type skillResponse struct {
	Name             string           `json:"name"`
	Description      string           `json:"description"`
	Category         string           `json:"category"`
	FileCount        int              `json:"fileCount"`
	UpdatedAt        time.Time        `json:"updatedAt"`
	Install          install.Commands `json:"install"`
	ArchiveURL       string           `json:"archiveUrl"`
	InstallExpiresAt *time.Time       `json:"installExpiresAt"`
}

type skillDetailResponse struct {
	skillResponse
	Body  string        `json:"body"`
	Files []fsutil.File `json:"files"`
}

func toResponse(ws *workspace.Workspace, sk skills.Skill) skillResponse {
	meta := ws.Catalog.Get(sk.Name)
	expires := ws.Installer.Expires() // read first, so it is never later than the links' own
	return skillResponse{
		InstallExpiresAt: expires,

		Name:        sk.Name,
		Description: sk.Description,
		Category:    meta.Category,
		FileCount:   sk.FileCount,
		UpdatedAt:   sk.UpdatedAt,
		Install:     ws.Installer.Commands(sk.Name),
		ArchiveURL:  ws.Installer.ArchiveURL(sk.Name),
	}
}

func (s *server) listSkills(w http.ResponseWriter, r *http.Request) {
	ws := workspaceOf(r)
	list, err := ws.Skills.List()
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]skillResponse, 0, len(list))
	for _, sk := range list {
		out = append(out, toResponse(ws, sk))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) getSkill(w http.ResponseWriter, r *http.Request) {
	ws := workspaceOf(r)
	d, err := ws.Skills.Get(chi.URLParam(r, "name"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, skillDetailResponse{
		skillResponse: toResponse(ws, d.Skill),
		Body:          d.Body,
		Files:         d.Files,
	})
}

// metaRequest changes a skill. Every field is optional: what is missing stays as it is.
type metaRequest struct {
	Name     *string `json:"name"`
	Category *string `json:"category"`
}

func (s *server) updateSkillMeta(w http.ResponseWriter, r *http.Request) {
	ws := workspaceOf(r)
	name := chi.URLParam(r, "name")
	if _, err := ws.Skills.Dir(name); err != nil {
		writeError(w, err)
		return
	}
	var req metaRequest
	if err := decodeJSON(r, &req); err != nil {
		writeMessage(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if req.Name != nil {
		if next := strings.TrimSpace(*req.Name); next != "" && next != name {
			if err := ws.Skills.Rename(name, next); err != nil {
				writeError(w, err)
				return
			}
			if err := ws.Catalog.Rename(name, next); err != nil {
				_ = ws.Skills.Rename(next, name) // keep folder and catalog together
				writeError(w, err)
				return
			}
			name = next
		}
	}
	if req.Category != nil {
		if _, err := ws.Catalog.Set(name, catalog.Entry{Category: *req.Category}); err != nil {
			writeError(w, err)
			return
		}
	}

	d, err := ws.Skills.Get(name)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toResponse(ws, d.Skill))
}

func (s *server) deleteSkill(w http.ResponseWriter, r *http.Request) {
	ws := workspaceOf(r)
	name := chi.URLParam(r, "name")
	if err := ws.Skills.Delete(name); err != nil {
		writeError(w, err)
		return
	}
	if err := ws.Catalog.Delete(name); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) getSkillFile(w http.ResponseWriter, r *http.Request) {
	data, err := workspaceOf(r).Skills.ReadFile(chi.URLParam(r, "name"), chi.URLParam(r, "*"))
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write(data)
}
