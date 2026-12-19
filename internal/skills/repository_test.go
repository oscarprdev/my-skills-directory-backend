package skills

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/oscarprdev/my-skills-directory-backend/internal/fsutil"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newTestRepo(t *testing.T) *Repository {
	t.Helper()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "beta", "SKILL.md"), "---\nname: beta\ndescription: Second skill.\n---\n# Beta\n")
	writeFile(t, filepath.Join(root, "beta", "references", "api.md"), "# API")
	writeFile(t, filepath.Join(root, "alpha", "SKILL.md"), "---\nname: alpha\ndescription: First skill.\n---\nBody")
	writeFile(t, filepath.Join(root, "broken", "SKILL.md"), "---\nname: broken\nno end")
	writeFile(t, filepath.Join(root, "not-a-skill", "notes.md"), "no SKILL.md here")
	writeFile(t, filepath.Join(root, ".catalog.json"), "{}")
	return NewRepository(root)
}

func TestListReturnsSkillsSortedAndIgnoresNonSkills(t *testing.T) {
	repo := newTestRepo(t)

	list, err := repo.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	var names []string
	for _, s := range list {
		names = append(names, s.Name)
	}
	want := []string{"alpha", "beta", "broken"}
	if len(names) != len(want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("names = %v, want %v", names, want)
		}
	}
	if list[1].Description != "Second skill." || list[1].FileCount != 2 {
		t.Fatalf("beta summary = %+v", list[1])
	}
}

func TestListOnMissingRootIsEmpty(t *testing.T) {
	list, err := NewRepository(filepath.Join(t.TempDir(), "missing")).List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("expected no skills, got %v", list)
	}
}

func TestGet(t *testing.T) {
	repo := newTestRepo(t)

	t.Run("returns body and files", func(t *testing.T) {
		d, err := repo.Get("beta")
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if d.Body != "# Beta\n" {
			t.Fatalf("body = %q", d.Body)
		}
		want := []fsutil.File{{Path: "SKILL.md", Size: 53}, {Path: "references/api.md", Size: 5}}
		if len(d.Files) != 2 || d.Files[0] != want[0] || d.Files[1] != want[1] {
			t.Fatalf("files = %+v, want %+v", d.Files, want)
		}
	})

	t.Run("broken frontmatter falls back to raw body", func(t *testing.T) {
		d, err := repo.Get("broken")
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if d.Body != "---\nname: broken\nno end" || d.Description != "" {
			t.Fatalf("detail = %+v", d)
		}
	})

	errorCases := []struct {
		name    string
		skill   string
		wantErr error
	}{
		{name: "unknown skill", skill: "missing", wantErr: ErrNotFound},
		{name: "folder without SKILL.md", skill: "not-a-skill", wantErr: ErrNotFound},
		{name: "traversal name", skill: "../etc", wantErr: ErrInvalidName},
		{name: "hidden name", skill: ".catalog.json", wantErr: ErrInvalidName},
	}
	for _, tt := range errorCases {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := repo.Get(tt.skill); !errors.Is(err, tt.wantErr) {
				t.Fatalf("Get(%q) error = %v, want %v", tt.skill, err, tt.wantErr)
			}
		})
	}
}

func TestReadFile(t *testing.T) {
	repo := newTestRepo(t)
	tests := []struct {
		name    string
		rel     string
		want    string
		wantErr error
	}{
		{name: "nested file", rel: "references/api.md", want: "# API"},
		{name: "missing file", rel: "nope.md", wantErr: ErrFileNotFound},
		{name: "directory is not a file", rel: "references", wantErr: ErrFileNotFound},
		{name: "escape attempt", rel: "../alpha/SKILL.md", wantErr: fsutil.ErrUnsafePath},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := repo.ReadFile("beta", tt.rel)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if string(got) != tt.want {
				t.Fatalf("content = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestValidNewName(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{name: "kebab case", in: "go-error-handling", want: true},
		{name: "digits", in: "v2-api", want: true},
		{name: "uppercase", in: "GoSkill", want: false},
		{name: "underscore", in: "go_skill", want: false},
		{name: "leading dash", in: "-skill", want: false},
		{name: "double dash", in: "a--b", want: false},
		{name: "too long", in: string(make([]byte, 65)), want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidNewName(tt.in); got != tt.want {
				t.Fatalf("ValidNewName(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}
