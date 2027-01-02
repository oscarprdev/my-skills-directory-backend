package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oscarprdev/my-skills-directory-backend/internal/auth"
	"github.com/oscarprdev/my-skills-directory-backend/internal/links"
	"github.com/oscarprdev/my-skills-directory-backend/internal/published"
	"github.com/oscarprdev/my-skills-directory-backend/internal/safety"
	"github.com/oscarprdev/my-skills-directory-backend/internal/workspace"
)

func seedSkills(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"alpha/SKILL.md":           "---\nname: alpha\ndescription: First.\n---\n# Alpha",
		"alpha/references/deep.md": "deep",
		"beta/SKILL.md":            "---\nname: beta\ndescription: Second.\n---\n# Beta",
	}
	for rel, content := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func testDeps(t *testing.T, root string) Deps {
	t.Helper()
	signer, err := links.NewSigner("", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	store, err := published.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return Deps{
		Published:     store,
		Checker:       safety.NewChecker(safety.DefaultRules()...),
		Workspaces:    workspace.NewSingle(testWorkspace(t, root, "http://skills.test", signer)),
		Auth:          auth.Open{},
		Links:         signer,
		AllowedOrigin: "http://localhost:3000",
	}
}

func testWorkspace(t *testing.T, root, publicURL string, signer *links.Signer) *workspace.Workspace {
	t.Helper()
	ws, err := workspace.Open(root, filepath.Join(root, ".catalog.json"), publicURL, signer)
	if err != nil {
		t.Fatal(err)
	}
	return ws
}

func newTestRouter(t *testing.T, root string) http.Handler {
	t.Helper()
	return NewRouter(testDeps(t, root))
}

func do(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	return doBody(t, h, method, target, "")
}

func doBody(t *testing.T, h http.Handler, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	return rec
}

func TestListSkillsEndpoint(t *testing.T) {
	h := newTestRouter(t, seedSkills(t))

	rec := do(t, h, http.MethodGet, "/api/skills")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var got []skillResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "alpha" || got[0].FileCount != 2 || got[1].Description != "Second." {
		t.Fatalf("unexpected list: %+v", got)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Fatal("missing CORS header")
	}
}

func TestSkillEndpointsStatusCodes(t *testing.T) {
	h := newTestRouter(t, seedSkills(t))
	tests := []struct {
		name   string
		method string
		target string
		want   int
	}{
		{name: "detail", method: http.MethodGet, target: "/api/skills/alpha", want: http.StatusOK},
		{name: "unknown skill", method: http.MethodGet, target: "/api/skills/nope", want: http.StatusNotFound},
		{name: "invalid name", method: http.MethodGet, target: "/api/skills/.hidden", want: http.StatusBadRequest},
		{name: "nested file", method: http.MethodGet, target: "/api/skills/alpha/files/references/deep.md", want: http.StatusOK},
		{name: "missing file", method: http.MethodGet, target: "/api/skills/alpha/files/nope.md", want: http.StatusNotFound},
		{name: "preflight", method: http.MethodOptions, target: "/api/skills", want: http.StatusNoContent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if rec := do(t, h, tt.method, tt.target); rec.Code != tt.want {
				t.Fatalf("%s %s = %d, want %d (body %s)", tt.method, tt.target, rec.Code, tt.want, rec.Body)
			}
		})
	}
}

func TestSkillDetailIncludesBodyAndFiles(t *testing.T) {
	h := newTestRouter(t, seedSkills(t))

	rec := do(t, h, http.MethodGet, "/api/skills/alpha")
	var got skillDetailResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Body != "# Alpha" || len(got.Files) != 2 || got.Files[1].Path != "references/deep.md" {
		t.Fatalf("unexpected detail: %+v", got)
	}
}
