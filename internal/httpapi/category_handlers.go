package httpapi

import (
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/oscarprdev/my-skills-directory-backend/internal/install"
	"github.com/oscarprdev/my-skills-directory-backend/internal/skills"
	"github.com/oscarprdev/my-skills-directory-backend/internal/workspace"
)

type categoryResponse struct {
	Name             string           `json:"name"`
	Count            int              `json:"count"`
	Skills           []string         `json:"skills"`
	Install          install.Commands `json:"install"`
	InstallExpiresAt *time.Time       `json:"installExpiresAt"`
}

// skillsByCategory maps each category to the names of its skills, in name order.
// Skills without a category are left out: there is no group to install for them.
func skillsByCategory(ws *workspace.Workspace) (map[string][]string, error) {
	list, err := ws.Skills.List()
	if err != nil {
		return nil, err
	}
	groups := map[string][]string{}
	for _, sk := range list {
		if category := ws.Catalog.Get(sk.Name).Category; category != "" {
			groups[category] = append(groups[category], sk.Name)
		}
	}
	return groups, nil
}

func (s *server) listCategories(w http.ResponseWriter, r *http.Request) {
	ws := workspaceOf(r)
	groups, err := skillsByCategory(ws)
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]categoryResponse, 0, len(groups))
	expires := ws.Installer.Expires()
	for name, names := range groups {
		out = append(out, categoryResponse{
			Name:    name,
			Count:   len(names),
			Skills:  names,
			Install: ws.Installer.CategoryCommands(name),

			InstallExpiresAt: expires,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	writeJSON(w, http.StatusOK, out)
}

func (s *server) categoryInstallScript(w http.ResponseWriter, r *http.Request) {
	ws := workspaceOf(r)
	category := chi.URLParam(r, "name")
	if strings.Contains(category, "%") { // names with a slash arrive still escaped
		if decoded, err := url.PathUnescape(category); err == nil {
			category = decoded
		}
	}
	groups, err := skillsByCategory(ws)
	if err != nil {
		writeError(w, err)
		return
	}
	names := groups[category]
	if len(names) == 0 {
		writeError(w, skills.ErrNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Write([]byte(ws.Installer.CategoryScript(category, names)))
}
