package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/oscarprdev/my-skills-directory-backend/internal/catalog"
	"github.com/oscarprdev/my-skills-directory-backend/internal/fsutil"
	"github.com/oscarprdev/my-skills-directory-backend/internal/install"
	"github.com/oscarprdev/my-skills-directory-backend/internal/published"
	"github.com/oscarprdev/my-skills-directory-backend/internal/safety"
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
	Publication      *publication     `json:"publication"` // nil when the caller has not published it
}

type publication struct {
	PublishedAt  time.Time `json:"publishedAt"`
	WarningCount int       `json:"warningCount"`
}

type skillDetailResponse struct {
	skillResponse
	Body                  string        `json:"body"`
	Files                 []fsutil.File `json:"files"`
	HasUnpublishedChanges bool          `json:"hasUnpublishedChanges"`
}

func (s *server) toResponse(userID string, ws *workspace.Workspace, sk skills.Skill) skillResponse {
	meta := ws.Catalog.Get(sk.Name)
	expires := ws.Installer.Expires() // read first, so it is never later than the links' own
	out := skillResponse{
		Name:             sk.Name,
		Description:      sk.Description,
		Category:         meta.Category,
		FileCount:        sk.FileCount,
		UpdatedAt:        sk.UpdatedAt,
		Install:          ws.Installer.Commands(sk.Name),
		ArchiveURL:       ws.Installer.ArchiveURL(sk.Name),
		InstallExpiresAt: expires,
	}
	if pub, err := s.Published.Get(userID, sk.Name); err == nil {
		out.Publication = &publication{PublishedAt: pub.PublishedAt, WarningCount: len(pub.Warnings)}
	}
	return out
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
		out = append(out, s.toResponse(sessionOf(r).UserID, ws, sk))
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
	userID := sessionOf(r).UserID
	changed, err := s.hasUnpublishedChanges(userID, ws, d.Name)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, skillDetailResponse{
		skillResponse:         s.toResponse(userID, ws, d.Skill),
		Body:                  d.Body,
		Files:                 d.Files,
		HasUnpublishedChanges: changed,
	})
}

// hasUnpublishedChanges compares a private skill with the caller's published copy.
func (s *server) hasUnpublishedChanges(userID string, ws *workspace.Workspace, name string) (bool, error) {
	pub, err := s.Published.Get(userID, name)
	if err != nil {
		return false, nil // not published
	}
	dir, err := ws.Skills.Dir(name)
	if err != nil {
		return false, err
	}
	pkg, found, err := safety.Load(dir, name)
	if err != nil {
		return false, err
	}
	// A file the loader refused is a change too: it is not in the published copy.
	return len(found) > 0 || published.Revision(ws.Catalog.Get(name).Category, pkg.Files) != pub.Revision, nil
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

	out, err := s.changeSkill(sessionOf(r).UserID, ws, name, req)
	switch {
	case errors.Is(err, errPublished):
		writeCoded(w, http.StatusConflict, "published", err.Error())
	case err != nil:
		writeError(w, err)
	default:
		writeJSON(w, http.StatusOK, out)
	}
}

var errPublished = errors.New("unpublish this skill before renaming it")

// changeSkill renames and recategorizes a skill under the lock of both names.
func (s *server) changeSkill(userID string, ws *workspace.Workspace, name string, req metaRequest) (skillResponse, error) {
	next := name
	if req.Name != nil {
		if trimmed := strings.TrimSpace(*req.Name); trimmed != "" {
			next = trimmed
		}
	}
	defer s.names.lock(name, next)()
	if _, err := ws.Skills.Dir(name); err != nil {
		return skillResponse{}, err
	}

	if next != name {
		if _, err := s.Published.Get(userID, publishedName(ws, name)); err == nil {
			return skillResponse{}, errPublished
		}
		if err := ws.Skills.Rename(name, next); err != nil {
			return skillResponse{}, err
		}
		if err := ws.Catalog.Rename(name, next); err != nil {
			_ = ws.Skills.Rename(next, name) // keep folder and catalog together
			return skillResponse{}, err
		}
		name = next
	}
	if req.Category != nil {
		if _, err := ws.Catalog.Set(name, catalog.Entry{Category: *req.Category}); err != nil {
			return skillResponse{}, err
		}
	}

	d, err := ws.Skills.Get(name)
	if err != nil {
		return skillResponse{}, err
	}
	return s.toResponse(userID, ws, d.Skill), nil
}

func (s *server) deleteSkill(w http.ResponseWriter, r *http.Request) {
	if err := s.removeSkill(sessionOf(r).UserID, workspaceOf(r), chi.URLParam(r, "name")); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// removeSkill unpublishes the caller's copy first and then deletes, so a failure never leaves
// a public copy of a deleted skill. Only the caller's own copy: nobody removes another's.
func (s *server) removeSkill(userID string, ws *workspace.Workspace, name string) error {
	defer s.names.lock(name)()
	if _, err := ws.Skills.Dir(name); err != nil {
		return err
	}
	if err := s.Published.Unpublish(userID, publishedName(ws, name)); err != nil {
		return err
	}
	if err := ws.Skills.Delete(name); err != nil {
		return err
	}
	return ws.Catalog.Delete(name)
}

func (s *server) getSkillFile(w http.ResponseWriter, r *http.Request) {
	file := chi.URLParam(r, "*")
	data, err := workspaceOf(r).Skills.ReadFile(chi.URLParam(r, "name"), file)
	if err != nil {
		writeError(w, err)
		return
	}
	writeRawFile(w, file, data)
}
