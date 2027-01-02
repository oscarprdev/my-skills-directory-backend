package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/oscarprdev/my-skills-directory-backend/internal/auth"
	"github.com/oscarprdev/my-skills-directory-backend/internal/install"
	"github.com/oscarprdev/my-skills-directory-backend/internal/published"
	"github.com/oscarprdev/my-skills-directory-backend/internal/safety"
	"github.com/oscarprdev/my-skills-directory-backend/internal/skills"
	"github.com/oscarprdev/my-skills-directory-backend/internal/workspace"
)

var (
	errUnsafe  = errors.New("this skill cannot be published, fix what is blocking it")
	errChanged = errors.New("the skill changed since it was checked, review it again")
)

// publishedResponse is a published skill as everyone sees it.
type publishedResponse struct {
	Name         string           `json:"name"`
	Description  string           `json:"description"`
	Category     string           `json:"category"`
	FileCount    int              `json:"fileCount"`
	UpdatedAt    time.Time        `json:"updatedAt"`
	PublishedAt  time.Time        `json:"publishedAt"`
	Author       published.Author `json:"author"`
	WarningCount int              `json:"warningCount"`
	Install      install.Commands `json:"install"`
	ArchiveURL   string           `json:"archiveUrl"`
}

// publicInstaller builds the never-expiring links of one user's published skills.
func (s *server) publicInstaller(userID string) *install.Installer {
	return install.New(install.NewPublicLinks(s.PublicURL, userID))
}

func (s *server) toPublished(sk published.Skill) publishedResponse {
	installer := s.publicInstaller(sk.Author.ID)
	return publishedResponse{
		Name:         sk.Name,
		Description:  sk.Description,
		Category:     sk.Category,
		FileCount:    sk.FileCount,
		UpdatedAt:    sk.PublishedAt,
		PublishedAt:  sk.PublishedAt,
		Author:       sk.Author,
		WarningCount: len(sk.Warnings),
		Install:      installer.Commands(sk.Name),
		ArchiveURL:   installer.ArchiveURL(sk.Name),
	}
}

// checkSkill loads a private skill once and checks those bytes. The draft it returns holds
// the same bytes, so what is published is what was checked.
func (s *server) checkSkill(ws *workspace.Workspace, name string) (safety.Report, published.Draft, error) {
	dir, err := ws.Skills.Dir(name)
	if err != nil {
		return safety.Report{}, published.Draft{}, err
	}
	pkg, found, err := safety.Load(dir, name)
	if err != nil {
		return safety.Report{}, published.Draft{}, err
	}
	report := s.Checker.Check(pkg, found)
	draft := published.Draft{
		Name:     name,
		Category: ws.Catalog.Get(name).Category,
		Warnings: report.Findings,
		Files:    pkg.Files,
	}
	for _, f := range pkg.Files {
		if f.Path == skills.SkillFile {
			fm, _, _ := skills.ParseSkillMD(f.Data) // a broken header is already a finding
			draft.Description = fm.Description
		}
	}
	if report.OK {
		report.Revision = published.Revision(draft.Category, draft.Files)
	}
	return report, draft, nil
}

// checkPublication is a dry run: it changes nothing.
func (s *server) checkPublication(w http.ResponseWriter, r *http.Request) {
	report, err := func() (safety.Report, error) {
		name := chi.URLParam(r, "name")
		defer s.names.lock(name)()
		report, _, err := s.checkSkill(workspaceOf(r), name)
		return report, err
	}()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// publishDraft checks and publishes under the name lock, so no delete or unpublish can slip
// in between. One that got the lock first, while this request was waiting, refuses it.
func (s *server) publishDraft(ws *workspace.Workspace, session *auth.Session, name, revision string) (published.Skill, bool, safety.Report, error) {
	removals := s.Published.Removals(session.UserID) // before waiting for the lock
	defer s.names.lock(name)()
	report, draft, err := s.checkSkill(ws, name)
	switch {
	case err != nil:
		return published.Skill{}, false, report, err
	case !report.OK:
		return published.Skill{}, false, report, errUnsafe
	case report.Revision != revision:
		return published.Skill{}, false, report, errChanged
	}
	sk, created, err := s.Published.Publish(session, draft, removals)
	if errors.Is(err, published.ErrRemoved) {
		err = errChanged // the publisher confirms again
	}
	return sk, created, report, err
}

// refusedResponse is an error that comes with the report explaining it.
type refusedResponse struct {
	errorBody
	Report safety.Report `json:"report"`
}

func (s *server) publishSkill(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Revision string `json:"revision"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeMessage(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Revision == "" {
		writeMessage(w, http.StatusBadRequest, "revision is required, run the check first")
		return
	}

	sk, created, report, err := s.publishDraft(workspaceOf(r), sessionOf(r), chi.URLParam(r, "name"), req.Revision)
	switch {
	case errors.Is(err, errUnsafe):
		writeJSON(w, http.StatusUnprocessableEntity, refusedResponse{errorBody{err.Error(), "unsafe"}, report})
	case errors.Is(err, errChanged):
		writeJSON(w, http.StatusConflict, refusedResponse{errorBody{err.Error(), "changed"}, report})
	case errors.Is(err, published.ErrLimit):
		writeCoded(w, http.StatusConflict, "limit", err.Error())
	case err != nil:
		writeError(w, err)
	case created:
		writeJSON(w, http.StatusCreated, s.toPublished(sk))
	default:
		writeJSON(w, http.StatusOK, s.toPublished(sk))
	}
}

// unpublishSkill removes the caller's own published copy. It is keyed by the caller's user
// id, so nobody can remove another user's, and it does not need the private skill to exist.
func (s *server) unpublishSkill(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if !skills.ValidName(name) {
		writeError(w, skills.ErrInvalidName)
		return
	}
	err := func() error {
		defer s.names.lock(name)()
		return s.Published.Unpublish(sessionOf(r).UserID, name)
	}()
	if err != nil {
		writeError(w, fmt.Errorf("%s: %w", name, err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// publishedName is the name a private skill would be published under. On a disk that ignores
// case, "Foo" in a URL is the folder "foo", whose copy is published as "foo".
func publishedName(ws *workspace.Workspace, name string) string {
	lower := strings.ToLower(name)
	if lower == name {
		return name
	}
	asked, errAsked := os.Stat(filepath.Join(ws.Skills.Root(), name))
	folded, errFolded := os.Stat(filepath.Join(ws.Skills.Root(), lower))
	if errAsked == nil && errFolded == nil && os.SameFile(asked, folded) {
		return lower
	}
	return name
}
