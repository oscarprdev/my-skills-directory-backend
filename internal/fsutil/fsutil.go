// Package fsutil holds the safe path and directory walking helpers shared by skills and drafts.
package fsutil

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ErrUnsafePath is returned when a relative path would escape its root.
var ErrUnsafePath = errors.New("path escapes its root")

// File describes one file inside a skill folder.
type File struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// SafeJoin joins a slash-separated relative path onto root and refuses anything outside it.
func SafeJoin(root, rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, "\\") || filepath.IsAbs(rel) {
		return "", ErrUnsafePath
	}
	cleaned := filepath.Clean(filepath.FromSlash(rel))
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", ErrUnsafePath
	}
	full := filepath.Join(root, cleaned)
	back, err := filepath.Rel(root, full)
	if err != nil || strings.HasPrefix(back, "..") {
		return "", ErrUnsafePath
	}
	return full, nil
}

// skipped names are never listed, archived or served.
var skipped = map[string]bool{".git": true, "node_modules": true, ".DS_Store": true}

// ListFiles walks root (following a symlinked root) and returns its files sorted by path,
// along with the newest modification time found.
func ListFiles(root string) ([]File, time.Time, error) {
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, time.Time{}, err
	}

	var files []File
	var newest time.Time
	err = filepath.WalkDir(resolved, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path != resolved && skipped[d.Name()] {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(resolved, path)
		if err != nil {
			return err
		}
		files = append(files, File{Path: filepath.ToSlash(rel), Size: info.Size()})
		if info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		return nil
	})
	if err != nil {
		return nil, time.Time{}, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, newest, nil
}

// IsDir reports whether path exists and is a directory, following symlinks.
func IsDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
