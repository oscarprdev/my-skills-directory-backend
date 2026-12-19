package importer

import (
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/oscarprdev/my-skills-directory/backend/internal/fsutil"
)

// ErrInvalidUpload means the files do not look like one folder picked in the browser.
var ErrInvalidUpload = errors.New("the upload must be a single folder picked from your computer")

// MaxUploadBytes is the most data one upload may carry.
const MaxUploadBytes = maxTotalBytes

// UploadedFile is one file of a browser folder upload. Path is the browser's relative path,
// which starts with the picked folder's name (for example "review/references/rules.md").
type UploadedFile struct {
	Path string
	Size int64
	Open func() (io.ReadCloser, error)
}

// Stage writes an uploaded skill folder into dest, dropping the picked folder's own name from the paths.
// Like the GitHub source, it skips junk folders, enforces size limits and requires a SKILL.md at the top.
func Stage(dest string, files []UploadedFile) (Result, error) {
	type staged struct {
		rel  string
		file UploadedFile
	}
	var (
		items    []staged
		root     string
		hasSkill bool
		total    int64
	)
	for _, f := range files {
		parts := splitPath(f.Path)
		if len(parts) < 2 {
			return Result{}, ErrInvalidUpload
		}
		if root == "" {
			root = parts[0]
		} else if parts[0] != root {
			return Result{}, ErrInvalidUpload
		}
		inner := parts[1:]
		if skippedPath(inner) {
			continue
		}
		for _, p := range inner {
			if p == ".." || p == "." {
				return Result{}, ErrInvalidUpload
			}
		}

		if len(items)+1 > maxFiles || f.Size > maxFileBytes {
			return Result{}, ErrTooLarge
		}
		total += f.Size
		if total > maxTotalBytes {
			return Result{}, ErrTooLarge
		}
		rel := path.Join(inner...)
		if rel == skillFile {
			hasSkill = true
		}
		items = append(items, staged{rel: rel, file: f})
	}
	if root == "" {
		return Result{}, ErrInvalidUpload
	}
	if !hasSkill {
		return Result{}, ErrNoSkillFile
	}

	for _, it := range items {
		target, err := fsutil.SafeJoin(dest, it.rel)
		if err != nil {
			return Result{}, err
		}
		if err := writeUpload(target, it.rel, it.file); err != nil {
			return Result{}, err
		}
	}
	return Result{Folder: root}, nil
}

func writeUpload(target, rel string, f UploadedFile) error {
	src, err := f.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	data, err := io.ReadAll(io.LimitReader(src, maxFileBytes+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > maxFileBytes {
		return ErrTooLarge
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return os.WriteFile(target, data, fileMode(rel))
}

func splitPath(p string) []string {
	var parts []string
	for _, s := range strings.Split(strings.ReplaceAll(p, "\\", "/"), "/") {
		if s != "" {
			parts = append(parts, s)
		}
	}
	return parts
}

func skippedPath(parts []string) bool {
	for _, p := range parts {
		if p == ".git" || p == "node_modules" || p == ".DS_Store" {
			return true
		}
	}
	return false
}
