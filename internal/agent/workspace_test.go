package agent

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oscarprdev/my-skills-directory/backend/internal/fsutil"
)

func TestWorkspaceWriteReadDelete(t *testing.T) {
	ws, err := NewWorkspace(filepath.Join(t.TempDir(), "draft"))
	if err != nil {
		t.Fatal(err)
	}

	if err := ws.Write("references/deep/api.md", "# API"); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if got, err := ws.Read("references/deep/api.md"); err != nil || got != "# API" {
		t.Fatalf("Read = %q, %v", got, err)
	}

	if err := ws.Delete("references/deep/api.md"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws.Root(), "references")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("empty parent folders should be removed")
	}
	if _, err := os.Stat(ws.Root()); err != nil {
		t.Fatal("workspace root must survive deletes")
	}
}

func TestWorkspaceScriptsAreExecutable(t *testing.T) {
	ws, _ := NewWorkspace(t.TempDir())
	if err := ws.Write("scripts/setup.py", "print('hi')"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(ws.Root(), "scripts", "setup.py"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("mode = %v, want executable", info.Mode())
	}
}

func TestWorkspaceErrors(t *testing.T) {
	ws, _ := NewWorkspace(t.TempDir())
	tests := []struct {
		name    string
		run     func() error
		wantErr error
	}{
		{name: "write outside root", run: func() error { return ws.Write("../x.md", "x") }, wantErr: fsutil.ErrUnsafePath},
		{name: "read missing", run: func() error { _, err := ws.Read("nope.md"); return err }, wantErr: ErrDraftFileNotFound},
		{name: "delete missing", run: func() error { return ws.Delete("nope.md") }, wantErr: ErrDraftFileNotFound},
		{name: "oversized file", run: func() error { return ws.Write("big.md", strings.Repeat("a", maxDraftFileSize+1)) }, wantErr: ErrDraftFileTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.run(); !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestSessionsLifecycle(t *testing.T) {
	store := NewSessions(t.TempDir())
	s, err := store.Create()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get(s.ID); err != nil || got != s {
		t.Fatalf("Get = %v, %v", got, err)
	}
	if _, err := store.Get("../../etc"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("invalid id err = %v", err)
	}

	s.busy.Store(true)
	if err := store.Delete(s.ID); !errors.Is(err, ErrBusy) {
		t.Fatalf("deleting a busy session err = %v", err)
	}
	s.busy.Store(false)

	if err := store.Delete(s.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := os.Stat(s.Workspace().Root()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("draft folder should be removed")
	}
	if _, err := store.Get(s.ID); !errors.Is(err, ErrSessionNotFound) {
		t.Fatal("deleted session is still returned")
	}
}
