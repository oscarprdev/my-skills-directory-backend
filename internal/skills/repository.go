// Package skills reads skill folders (each holding a SKILL.md) from a root directory.
package skills

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"github.com/oscarprdev/my-skills-directory/backend/internal/fsutil"
)

// SkillFile is the entry point every skill folder must contain.
const SkillFile = "SKILL.md"

// MaxFileSize caps how much of a single file the API will serve.
const MaxFileSize = 2 << 20

var (
	ErrNotFound     = errors.New("skill not found")
	ErrInvalidName  = errors.New("invalid skill name")
	ErrFileNotFound = errors.New("file not found")
	ErrFileTooLarge = errors.New("file too large")
)

// lookupName accepts any folder name that is safe to put in a path or URL.
var lookupName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// newName is the stricter kebab-case format required for skills created here.
var newName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// ValidName reports whether name can identify an existing skill folder.
func ValidName(name string) bool { return lookupName.MatchString(name) }

// ValidNewName reports whether name is a valid kebab-case name for a new skill (max 64 chars).
func ValidNewName(name string) bool { return len(name) <= 64 && newName.MatchString(name) }

// Skill is the summary shown in listings.
type Skill struct {
	Name        string    `json:"name"`
	Description string    `json:"description"`
	FileCount   int       `json:"fileCount"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// Detail is a skill with its SKILL.md body and full file list.
type Detail struct {
	Skill
	Body  string        `json:"body"`
	Files []fsutil.File `json:"files"`
}

// Repository reads skills from a root folder where each sub-folder is a skill.
type Repository struct {
	root string
}

// NewRepository returns a repository rooted at dir.
func NewRepository(dir string) *Repository {
	return &Repository{root: dir}
}

// Root returns the folder that holds the skills.
func (r *Repository) Root() string { return r.root }

// Dir returns the folder of an existing skill.
func (r *Repository) Dir(name string) (string, error) {
	if !ValidName(name) {
		return "", ErrInvalidName
	}
	dir := filepath.Join(r.root, name)
	if !fsutil.IsDir(dir) {
		return "", ErrNotFound
	}
	if _, err := os.Stat(filepath.Join(dir, SkillFile)); err != nil {
		return "", ErrNotFound
	}
	return dir, nil
}

// List returns every skill under the root, sorted by name. Folders without a SKILL.md are ignored.
func (r *Repository) List() ([]Skill, error) {
	entries, err := os.ReadDir(r.root)
	if errors.Is(err, fs.ErrNotExist) {
		return []Skill{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read skills dir: %w", err)
	}

	list := make([]Skill, 0, len(entries))
	for _, entry := range entries {
		if !ValidName(entry.Name()) {
			continue
		}
		detail, err := r.Get(entry.Name())
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		list = append(list, detail.Skill)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list, nil
}

// Get loads one skill with its body and files.
func (r *Repository) Get(name string) (*Detail, error) {
	dir, err := r.Dir(name)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, SkillFile))
	if err != nil {
		return nil, fmt.Errorf("read %s/%s: %w", name, SkillFile, err)
	}
	fm, body, err := ParseSkillMD(raw)
	if err != nil {
		// A broken header should not hide the skill: show the raw file instead.
		body = string(raw)
	}
	files, updated, err := fsutil.ListFiles(dir)
	if err != nil {
		return nil, fmt.Errorf("list files of %s: %w", name, err)
	}
	return &Detail{
		Skill: Skill{
			Name:        name,
			Description: fm.Description,
			FileCount:   len(files),
			UpdatedAt:   updated,
		},
		Body:  body,
		Files: files,
	}, nil
}

// ReadFile returns the contents of a file inside a skill.
func (r *Repository) ReadFile(name, rel string) ([]byte, error) {
	dir, err := r.Dir(name)
	if err != nil {
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	path, err := fsutil.SafeJoin(resolved, rel)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, ErrFileNotFound
	}
	if info.Size() > MaxFileSize {
		return nil, ErrFileTooLarge
	}
	return os.ReadFile(path)
}
