package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSafeJoin(t *testing.T) {
	root := t.TempDir()
	tests := []struct {
		name    string
		rel     string
		want    string
		wantErr bool
	}{
		{name: "file at root", rel: "SKILL.md", want: filepath.Join(root, "SKILL.md")},
		{name: "nested file", rel: "references/api.md", want: filepath.Join(root, "references", "api.md")},
		{name: "inner dot segments stay inside", rel: "a/../b.md", want: filepath.Join(root, "b.md")},
		{name: "parent traversal", rel: "../secret", wantErr: true},
		{name: "hidden traversal", rel: "references/../../secret", wantErr: true},
		{name: "absolute path", rel: "/etc/passwd", wantErr: true},
		{name: "empty path", rel: "", wantErr: true},
		{name: "root itself", rel: ".", wantErr: true},
		{name: "backslash path", rel: `..\secret`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := SafeJoin(root, tt.rel)
			if tt.wantErr {
				if !errors.Is(err, ErrUnsafePath) {
					t.Fatalf("SafeJoin(%q) error = %v, want ErrUnsafePath", tt.rel, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("SafeJoin(%q) unexpected error: %v", tt.rel, err)
			}
			if got != tt.want {
				t.Fatalf("SafeJoin(%q) = %q, want %q", tt.rel, got, tt.want)
			}
		})
	}
}

func TestListFilesSkipsNoiseAndFollowsSymlinkedRoot(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	write(t, filepath.Join(real, "SKILL.md"), "hi")
	write(t, filepath.Join(real, "scripts", "run.sh"), "echo")
	write(t, filepath.Join(real, ".DS_Store"), "x")
	write(t, filepath.Join(real, "node_modules", "pkg", "index.js"), "x")

	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}

	files, newest, err := ListFiles(link)
	if err != nil {
		t.Fatalf("ListFiles: %v", err)
	}
	want := []File{{Path: "SKILL.md", Size: 2}, {Path: "scripts/run.sh", Size: 4}}
	if len(files) != len(want) {
		t.Fatalf("files = %+v, want %+v", files, want)
	}
	for i := range want {
		if files[i] != want[i] {
			t.Fatalf("files[%d] = %+v, want %+v", i, files[i], want[i])
		}
	}
	if newest.IsZero() {
		t.Fatal("newest modification time should be set")
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
