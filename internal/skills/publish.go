package skills

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/oscarprdev/my-skills-directory/backend/internal/fsutil"
)

var (
	ErrExists           = errors.New("a skill with this name already exists")
	ErrMissingSkillFile = errors.New("the draft has no SKILL.md")
)

// Publish copies a draft folder into the directory as skill name. The copy is staged next to the
// destination and swapped in with a rename, so a failure never leaves a half-written skill.
// The SKILL.md frontmatter name is set to name so folder and metadata always agree.
func (r *Repository) Publish(name, src string, overwrite bool) error {
	if !ValidNewName(name) {
		return ErrInvalidName
	}
	if _, err := os.Stat(filepath.Join(src, SkillFile)); err != nil {
		return ErrMissingSkillFile
	}
	dest := filepath.Join(r.root, name)
	if _, err := os.Lstat(dest); err == nil && !overwrite {
		return ErrExists
	}

	if err := os.MkdirAll(r.root, 0o755); err != nil {
		return fmt.Errorf("create skills dir: %w", err)
	}
	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	staging := filepath.Join(r.root, ".staging-"+name+"-"+hex.EncodeToString(suffix))
	defer os.RemoveAll(staging)

	if err := copyTree(src, staging); err != nil {
		return fmt.Errorf("stage skill: %w", err)
	}
	if err := setSkillName(filepath.Join(staging, SkillFile), name); err != nil {
		return err
	}
	if err := os.RemoveAll(dest); err != nil {
		return fmt.Errorf("replace existing skill: %w", err)
	}
	if err := os.Rename(staging, dest); err != nil {
		return fmt.Errorf("publish skill: %w", err)
	}
	return nil
}

func copyTree(src, dest string) error {
	files, _, err := fsutil.ListFiles(src)
	if err != nil {
		return err
	}
	for _, f := range files {
		from := filepath.Join(src, filepath.FromSlash(f.Path))
		to := filepath.Join(dest, filepath.FromSlash(f.Path))
		if err := copyFile(from, to); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(from, to string) error {
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

var nameLine = regexp.MustCompile(`(?m)^name:.*$`)

func setSkillName(path, name string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	updated := SetFrontmatterName(string(raw), name)
	return os.WriteFile(path, []byte(updated), 0o644)
}

// SetFrontmatterName returns content with its frontmatter name set to name, adding
// frontmatter when the file has none.
func SetFrontmatterName(content, name string) string {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	if !strings.HasPrefix(normalized, "---\n") {
		return "---\nname: " + name + "\n---\n" + content
	}
	rest := normalized[len("---\n"):]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return "---\nname: " + name + "\n---\n" + content
	}
	header, body := rest[:end], rest[end:]
	if nameLine.MatchString(header) {
		header = nameLine.ReplaceAllLiteralString(header, "name: "+name)
	} else {
		header = "name: " + name + "\n" + header
	}
	return "---\n" + header + body
}
