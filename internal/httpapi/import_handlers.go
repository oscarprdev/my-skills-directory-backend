package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/oscarprdev/my-skills-directory-backend/internal/catalog"
	"github.com/oscarprdev/my-skills-directory-backend/internal/importer"
	"github.com/oscarprdev/my-skills-directory-backend/internal/skills"
	"github.com/oscarprdev/my-skills-directory-backend/internal/workspace"
)

// importMeta is what the user chooses while importing, whatever the source.
type importMeta struct {
	Name      string
	Category  string
	Overwrite bool
}

type importRequest struct {
	URL       string `json:"url"`
	Name      string `json:"name"`
	Category  string `json:"category"`
	Overwrite bool   `json:"overwrite"`
}

// importFromGitHub downloads the skill folder a GitHub link points to and publishes it to the directory.
// The name defaults to the SKILL.md frontmatter name, then to the folder name.
func (s *server) importFromGitHub(w http.ResponseWriter, r *http.Request) {
	var req importRequest
	if err := decodeJSON(r, &req); err != nil {
		writeMessage(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	req.URL = strings.TrimSpace(req.URL)
	if req.URL == "" {
		writeMessage(w, http.StatusBadRequest, "url is required")
		return
	}

	tmp, err := os.MkdirTemp("", "skill-import-")
	if err != nil {
		writeError(w, err)
		return
	}
	defer os.RemoveAll(tmp)

	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	source := s.PublicImporter
	if workspaceOf(r).IsOwner {
		source = s.Importer
	}
	fetched, err := source.Fetch(ctx, req.URL, tmp)
	if err != nil {
		writeError(w, err)
		return
	}
	s.publishImport(w, r, tmp, fetched.Folder, importMeta{req.Name, req.Category, req.Overwrite})
}

// importUpload publishes a skill folder picked in the browser. The form carries the files under "files"
// and, in the same order, their relative paths under "paths" (multipart file names lose their folders).
func (s *server) importUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, importer.MaxUploadBytes+(2<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, importer.ErrTooLarge)
			return
		}
		writeMessage(w, http.StatusBadRequest, "invalid upload")
		return
	}
	defer r.MultipartForm.RemoveAll()

	headers := r.MultipartForm.File["files"]
	paths := r.MultipartForm.Value["paths"]
	if len(headers) == 0 || len(headers) != len(paths) {
		writeMessage(w, http.StatusBadRequest, "no files were uploaded")
		return
	}
	files := make([]importer.UploadedFile, len(headers))
	for i, h := range headers {
		files[i] = importer.UploadedFile{
			Path: paths[i],
			Size: h.Size,
			Open: func() (io.ReadCloser, error) { return h.Open() },
		}
	}

	tmp, err := os.MkdirTemp("", "skill-import-")
	if err != nil {
		writeError(w, err)
		return
	}
	defer os.RemoveAll(tmp)

	staged, err := importer.Stage(tmp, files)
	if err != nil {
		writeError(w, err)
		return
	}
	s.publishImport(w, r, tmp, staged.Folder, importMeta{
		Name:      r.FormValue("name"),
		Category:  r.FormValue("category"),
		Overwrite: r.FormValue("overwrite") == "true",
	})
}

// publishImport names the downloaded skill, publishes it and records its catalog entry.
// The name defaults to the SKILL.md frontmatter name, then to the source folder name.
func (s *server) publishImport(w http.ResponseWriter, r *http.Request, dir, folder string, meta importMeta) {
	ws := workspaceOf(r)
	name := strings.TrimSpace(meta.Name)
	if name == "" {
		raw, _ := os.ReadFile(filepath.Join(dir, skills.SkillFile))
		fm, _, _ := skills.ParseSkillMD(raw) // a broken header just falls back to the folder name
		name = importer.DefaultName(fm.Name, folder)
	}
	if !skills.ValidNewName(name) {
		writeMessage(w, http.StatusBadRequest, "name must be kebab-case: lowercase letters, digits and single dashes, max 64 characters")
		return
	}

	out, err := s.saveImport(sessionOf(r).UserID, ws, name, dir, meta)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

// saveImport writes the skill under its name lock: an overwrite must not change a skill that
// is being checked for publishing.
func (s *server) saveImport(userID string, ws *workspace.Workspace, name, dir string, meta importMeta) (skillResponse, error) {
	defer s.names.lock(name)()
	if err := ws.Skills.Publish(name, dir, meta.Overwrite); err != nil {
		return skillResponse{}, err
	}
	if _, err := ws.Catalog.Set(name, catalog.Entry{Category: meta.Category}); err != nil {
		return skillResponse{}, err
	}
	d, err := ws.Skills.Get(name)
	if err != nil {
		return skillResponse{}, err
	}
	return s.toResponse(userID, ws, d.Skill), nil
}
