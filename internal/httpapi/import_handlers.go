package httpapi

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/oscarprdev/my-skills-directory/backend/internal/catalog"
	"github.com/oscarprdev/my-skills-directory/backend/internal/importer"
	"github.com/oscarprdev/my-skills-directory/backend/internal/skills"
)

type importRequest struct {
	URL       string   `json:"url"`
	Name      string   `json:"name"`
	Category  string   `json:"category"`
	Tags      []string `json:"tags"`
	Overwrite bool     `json:"overwrite"`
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
	fetched, err := s.Importer.Fetch(ctx, req.URL, tmp)
	if err != nil {
		writeError(w, err)
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		raw, _ := os.ReadFile(filepath.Join(tmp, skills.SkillFile))
		fm, _, _ := skills.ParseSkillMD(raw) // a broken header just falls back to the folder name
		name = importer.DefaultName(fm.Name, fetched.Folder)
	}
	if !skills.ValidNewName(name) {
		writeMessage(w, http.StatusBadRequest, "name must be kebab-case: lowercase letters, digits and single dashes, max 64 characters")
		return
	}

	if err := s.Skills.Publish(name, tmp, req.Overwrite); err != nil {
		writeError(w, err)
		return
	}
	if _, err := s.Catalog.Set(name, catalog.Entry{Category: req.Category, Tags: req.Tags}); err != nil {
		writeError(w, err)
		return
	}
	d, err := s.Skills.Get(name)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.toResponse(d.Skill))
}
