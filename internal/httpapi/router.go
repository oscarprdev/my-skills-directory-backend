// Package httpapi exposes the skills directory over HTTP.
package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/oscarprdev/my-skills-directory/backend/internal/agent"
	"github.com/oscarprdev/my-skills-directory/backend/internal/catalog"
	"github.com/oscarprdev/my-skills-directory/backend/internal/importer"
	"github.com/oscarprdev/my-skills-directory/backend/internal/install"
	"github.com/oscarprdev/my-skills-directory/backend/internal/skills"
)

// Deps are the collaborators the HTTP layer needs. They are injected so tests can swap them.
type Deps struct {
	Skills        *skills.Repository
	Catalog       *catalog.Store
	Installer     *install.Installer
	Importer      importer.Source
	AllowedOrigin string

	Creator         *agent.Agent
	Sessions        *agent.Sessions
	CreatorEnabled  bool
	CreatorProvider string
}

type server struct {
	Deps
}

// NewRouter builds the API router.
func NewRouter(d Deps) http.Handler {
	s := &server{Deps: d}

	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.RealIP, middleware.Recoverer)
	r.Use(cors(d.AllowedOrigin))

	r.Get("/api/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	r.Route("/api/skills", func(r chi.Router) {
		r.Get("/", s.listSkills)
		r.Route("/{name}", func(r chi.Router) {
			r.Get("/", s.getSkill)
			r.Get("/files/*", s.getSkillFile)
			r.Patch("/meta", s.updateSkillMeta)
			r.Get("/install.sh", s.installScript)
			r.Get("/archive.tar.gz", s.archive)
		})
	})

	r.Post("/api/imports/github", s.importFromGitHub)
	r.Post("/api/imports/upload", s.importUpload)

	r.Route("/api/creator", func(r chi.Router) {
		r.Get("/status", s.creatorStatus)
		r.Post("/sessions", s.createSession)
		r.Route("/sessions/{id}", func(r chi.Router) {
			r.Get("/", s.getSession)
			r.Delete("/", s.deleteSession)
			r.Get("/files/*", s.getDraftFile)
			r.Post("/messages", s.postMessage)
			r.Post("/save", s.saveDraft)
		})
	})

	return r
}

func cors(origin string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if origin != "" {
				h := w.Header()
				h.Set("Access-Control-Allow-Origin", origin)
				h.Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
				h.Set("Access-Control-Allow-Headers", "Content-Type")
				h.Add("Vary", "Origin")
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
