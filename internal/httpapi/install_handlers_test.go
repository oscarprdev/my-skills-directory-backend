package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oscarprdev/my-skills-directory-backend/internal/workspace"
)

func TestInstallEndpoints(t *testing.T) {
	h := newTestRouter(t, seedSkills(t))
	tests := []struct {
		name        string
		target      string
		wantStatus  int
		wantType    string
		wantContain string
	}{
		{name: "script", target: "/api/skills/alpha/install.sh", wantStatus: http.StatusOK, wantType: "text/x-shellscript; charset=utf-8", wantContain: "SKILL='alpha'"},
		{name: "archive", target: "/api/skills/alpha/archive.tar.gz", wantStatus: http.StatusOK, wantType: "application/gzip"},
		{name: "script for unknown skill", target: "/api/skills/nope/install.sh", wantStatus: http.StatusNotFound},
		{name: "archive for unknown skill", target: "/api/skills/nope/archive.tar.gz", wantStatus: http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(t, h, http.MethodGet, tt.target)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if tt.wantType != "" && rec.Header().Get("Content-Type") != tt.wantType {
				t.Fatalf("content type = %q, want %q", rec.Header().Get("Content-Type"), tt.wantType)
			}
			if tt.wantContain != "" && !strings.Contains(rec.Body.String(), tt.wantContain) {
				t.Fatalf("body does not contain %q", tt.wantContain)
			}
		})
	}
}

func TestSkillResponseIncludesInstallCommands(t *testing.T) {
	h := newTestRouter(t, seedSkills(t))
	var got skillResponse
	if err := json.Unmarshal(do(t, h, http.MethodGet, "/api/skills/alpha").Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := "curl -fsSL http://skills.test/api/skills/alpha/install.sh | sh"
	if got.Install.Project != want {
		t.Fatalf("install.project = %q, want %q", got.Install.Project, want)
	}
}

// TestInstallScriptEndToEnd runs the generated script with sh and curl against a live test server.
func TestInstallScriptEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("runs sh and curl")
	}
	for _, bin := range []string{"sh", "curl", "tar"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not available", bin)
		}
	}

	root := seedSkills(t)
	deps := testDeps(t, root)
	// The script needs the server URL, and the router needs the script, so bind the handler late.
	var router http.Handler
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		router.ServeHTTP(w, r)
	}))
	defer srv.Close()
	ws := testWorkspace(t, root, srv.URL)
	deps.Workspaces = workspace.NewSingle(ws)
	router = NewRouter(deps)

	project := t.TempDir()
	script := ws.Installer.Script("alpha")
	run := func(args ...string) (string, error) {
		cmd := exec.Command("sh", append([]string{"-s", "--"}, args...)...)
		cmd.Dir = project
		cmd.Stdin = strings.NewReader(script)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	if out, err := run(); err != nil {
		t.Fatalf("install failed: %v\n%s", err, out)
	}
	installed := filepath.Join(project, ".claude", "skills", "alpha")
	if _, err := os.Stat(filepath.Join(installed, "references", "deep.md")); err != nil {
		t.Fatalf("nested file not installed: %v", err)
	}

	if out, err := run(); err == nil || !strings.Contains(out, "already exists") {
		t.Fatalf("second install should refuse to overwrite, got err=%v out=%s", err, out)
	}
	if out, err := run("--force"); err != nil {
		t.Fatalf("forced reinstall failed: %v\n%s", err, out)
	}

	custom := filepath.Join(project, "agents")
	if out, err := run("--dir", custom); err != nil {
		t.Fatalf("--dir install failed: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(custom, "alpha", "SKILL.md")); err != nil {
		t.Fatalf("--dir did not install into custom dir: %v", err)
	}
}
