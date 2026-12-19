package skills

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSetFrontmatterName(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "replaces existing name", in: "---\nname: old\ndescription: d\n---\nbody", want: "---\nname: new-skill\ndescription: d\n---\nbody"},
		{name: "adds missing name", in: "---\ndescription: d\n---\nbody", want: "---\nname: new-skill\ndescription: d\n---\nbody"},
		{name: "adds frontmatter when absent", in: "# Body", want: "---\nname: new-skill\n---\n# Body"},
		{name: "leaves body name lines alone", in: "---\nname: old\n---\nname: keep", want: "---\nname: new-skill\n---\nname: keep"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SetFrontmatterName(tt.in, "new-skill"); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPublish(t *testing.T) {
	draft := t.TempDir()
	writeFile(t, filepath.Join(draft, "SKILL.md"), "---\nname: draft\ndescription: Drafted.\n---\n# Draft")
	writeFile(t, filepath.Join(draft, "scripts", "run.sh"), "echo hi")
	if err := os.Chmod(filepath.Join(draft, "scripts", "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}

	repo := NewRepository(filepath.Join(t.TempDir(), "skills"))

	if err := repo.Publish("my-skill", draft, false); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	d, err := repo.Get("my-skill")
	if err != nil {
		t.Fatalf("Get after publish: %v", err)
	}
	if d.Description != "Drafted." || d.FileCount != 2 {
		t.Fatalf("published skill = %+v", d.Skill)
	}
	raw, _ := repo.ReadFile("my-skill", "SKILL.md")
	if fm, _, _ := ParseSkillMD(raw); fm.Name != "my-skill" {
		t.Fatalf("frontmatter name = %q, want my-skill", fm.Name)
	}
	info, _ := os.Stat(filepath.Join(repo.Root(), "my-skill", "scripts", "run.sh"))
	if info.Mode().Perm()&0o111 == 0 {
		t.Fatal("script lost its exec bit")
	}

	if err := repo.Publish("my-skill", draft, false); !errors.Is(err, ErrExists) {
		t.Fatalf("second publish err = %v, want ErrExists", err)
	}

	writeFile(t, filepath.Join(draft, "SKILL.md"), "---\nname: draft\ndescription: Updated.\n---\n")
	if err := os.RemoveAll(filepath.Join(draft, "scripts")); err != nil {
		t.Fatal(err)
	}
	if err := repo.Publish("my-skill", draft, true); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	d, _ = repo.Get("my-skill")
	if d.Description != "Updated." || d.FileCount != 1 {
		t.Fatalf("overwrite should replace the folder, got %+v", d.Skill)
	}

	entries, _ := os.ReadDir(repo.Root())
	if len(entries) != 1 {
		t.Fatalf("staging folders left behind: %v", entries)
	}
}

func TestPublishRejectsBadInput(t *testing.T) {
	repo := NewRepository(t.TempDir())
	empty := t.TempDir()
	if err := repo.Publish("ok-name", empty, false); !errors.Is(err, ErrMissingSkillFile) {
		t.Fatalf("missing SKILL.md err = %v", err)
	}
	if err := repo.Publish("Bad Name", empty, false); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("bad name err = %v", err)
	}
}
