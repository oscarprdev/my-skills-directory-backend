// Package httpapi exposes the skills directory over HTTP.
package httpapi

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/oscarprdev/my-skills-directory-backend/internal/auth"
	"github.com/oscarprdev/my-skills-directory-backend/internal/importer"
	"github.com/oscarprdev/my-skills-directory-backend/internal/links"
	"github.com/oscarprdev/my-skills-directory-backend/internal/published"
	"github.com/oscarprdev/my-skills-directory-backend/internal/safety"
	"github.com/oscarprdev/my-skills-directory-backend/internal/workspace"
)

// Deps are the collaborators the HTTP layer needs. They are injected so tests can swap them.
type Deps struct {
	Workspaces     workspace.Resolver
	Auth           auth.Verifier
	Importer       importer.Source // the owner's, which may read private repositories
	PublicImporter importer.Source // everybody else's
	Links          *links.Signer
	Published      *published.Store
	Checker        *safety.Checker
	PublicURL      string // base of the links to published skills
	AllowedOrigin  string
}

type server struct {
	Deps
	names nameLocks
}

// NewRouter builds the API router.
func NewRouter(d Deps) http.Handler {
	s := &server{Deps: d}

	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.RealIP, middleware.Recoverer)
	r.Use(hardenResponses)
	r.Use(cors(d.AllowedOrigin))

	r.Get("/api/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// Published skills are for everyone, signed in or not.
	r.Get("/api/published", s.listPublished)
	r.Get("/api/users", s.listUsers)
	r.Get("/api/users/{userID}", s.getUser)
	r.Get("/api/users/{userID}/skills/{name}", s.getPublished)
	r.Get("/api/users/{userID}/skills/{name}/files/*", s.getPublishedFile)
	r.Get("/api/users/{userID}/skills/{name}/install.sh", s.publishedScript)
	r.Get("/api/users/{userID}/skills/{name}/archive.tar.gz", s.publishedArchive)

	// Everything that reads or changes a private skill belongs to the signed-in caller's workspace.
	mine := r.With(s.withSession)
	mine.Get("/api/skills", s.listSkills)
	mine.Get("/api/skills/{name}", s.getSkill)
	mine.Get("/api/skills/{name}/files/*", s.getSkillFile)
	mine.Patch("/api/skills/{name}/meta", s.updateSkillMeta)
	mine.Delete("/api/skills/{name}", s.deleteSkill)
	mine.Post("/api/skills/{name}/publish/check", s.checkPublication)
	mine.Post("/api/skills/{name}/publish", s.publishSkill)
	mine.Delete("/api/skills/{name}/publish", s.unpublishSkill)
	mine.Get("/api/categories", s.listCategories)
	mine.Post("/api/imports/github", s.importFromGitHub)
	mine.Post("/api/imports/upload", s.importUpload)

	// Install links are opened by a terminal or a download, with no sign-in, so they carry a
	// signature instead. They are the owner's, or a user's under /u/<id>. The signature is
	// checked first: a bad link learns nothing about which skills or users exist.
	owner := r.With(s.signedLink, s.ownerLinks)
	owner.Get("/api/skills/{name}/install.sh", s.installScript)
	owner.Get("/api/skills/{name}/archive.tar.gz", s.archive)
	owner.Get("/api/categories/{name}/install.sh", s.categoryInstallScript)
	r.Route("/u/{userID}", func(r chi.Router) {
		r.Use(s.signedLink, s.userLinks)
		r.Get("/api/skills/{name}/install.sh", s.installScript)
		r.Get("/api/skills/{name}/archive.tar.gz", s.archive)
		r.Get("/api/categories/{name}/install.sh", s.categoryInstallScript)
	})

	return r
}

// hardenResponses stops browsers from guessing content types and from keeping answers that may
// be private or may carry signed links.
func hardenResponses(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// cors lets the web UI call the API from the browser. The configured origins are always allowed, and so is
// any localhost port: Next.js moves to :3001 when :3000 is busy, and this is a local-only app.
func cors(configured string) func(http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, o := range strings.Split(configured, ",") {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); o != "" {
			allowed[o] = true
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if origin := r.Header.Get("Origin"); origin != "" && (allowed[origin] || isLoopbackOrigin(origin)) {
				h := w.Header()
				h.Set("Access-Control-Allow-Origin", origin)
				h.Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
				h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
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

func isLoopbackOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}
