package agent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/oscarprdev/my-skills-directory/backend/internal/fsutil"
)

const (
	maxDraftFileSize  = 256 << 10
	maxDraftFileCount = 60
)

var (
	ErrDraftFileTooLarge = errors.New("file exceeds 256 KB")
	ErrTooManyFiles      = errors.New("draft already has the maximum number of files")
	ErrDraftFileNotFound = errors.New("file not found in draft")
)

// Workspace is the folder where a draft skill is assembled before it is saved.
// Every path is relative to its root and cannot escape it.
type Workspace struct {
	root string
}

// NewWorkspace creates (if needed) and returns a workspace at root.
func NewWorkspace(root string) (*Workspace, error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("create workspace: %w", err)
	}
	return &Workspace{root: root}, nil
}

// Root is the workspace folder on disk.
func (w *Workspace) Root() string { return w.root }

// Files lists the draft files.
func (w *Workspace) Files() ([]fsutil.File, error) {
	files, _, err := fsutil.ListFiles(w.root)
	if files == nil {
		files = []fsutil.File{}
	}
	return files, err
}

// Write creates or replaces a file, creating parent folders.
func (w *Workspace) Write(rel, content string) error {
	if len(content) > maxDraftFileSize {
		return ErrDraftFileTooLarge
	}
	path, err := fsutil.SafeJoin(w.root, rel)
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		files, err := w.Files()
		if err != nil {
			return err
		}
		if len(files) >= maxDraftFileCount {
			return ErrTooManyFiles
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if filepath.Dir(filepath.ToSlash(rel)) == "scripts" || filepath.Ext(rel) == ".sh" {
		mode = 0o755
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}

// Read returns a draft file's contents.
func (w *Workspace) Read(rel string) (string, error) {
	path, err := fsutil.SafeJoin(w.root, rel)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", ErrDraftFileNotFound
	}
	data, err := os.ReadFile(path)
	return string(data), err
}

// Delete removes a file and any folders it leaves empty.
func (w *Workspace) Delete(rel string) error {
	path, err := fsutil.SafeJoin(w.root, rel)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrDraftFileNotFound
		}
		return err
	}
	for dir := filepath.Dir(path); dir != w.root; dir = filepath.Dir(dir) {
		if os.Remove(dir) != nil {
			break
		}
	}
	return nil
}
