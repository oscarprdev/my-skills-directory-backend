package httpapi

import (
	"bytes"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/oscarprdev/my-skills-directory-backend/internal/install"
)

func (s *server) installScript(w http.ResponseWriter, r *http.Request) {
	ws := workspaceOf(r)
	name := chi.URLParam(r, "name")
	if _, err := ws.Skills.Dir(name); err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Write([]byte(ws.Installer.Script(name)))
}

func (s *server) archive(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	dir, err := workspaceOf(r).Skills.Dir(name)
	if err != nil {
		writeError(w, err)
		return
	}
	// Build in memory first so a failure can still return a proper error status.
	var buf bytes.Buffer
	if err := install.WriteArchive(&buf, name, dir); err != nil {
		writeError(w, err)
		return
	}
	writeArchive(w, name, buf.Bytes())
}

// writeArchive serves a tar.gz built for a skill whose name is already validated.
func writeArchive(w http.ResponseWriter, name string, data []byte) {
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.tar.gz"`, name))
	w.Write(data)
}
