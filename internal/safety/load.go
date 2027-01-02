package safety

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// Publishing limits.
const (
	maxFiles      = 100
	maxFileBytes  = 512 << 10
	maxTotalBytes = 2 << 20
	maxDepth      = 6
	maxEntries    = 1000 // files and folders walked before giving up
)

// Load reads the skill folder dir. It does its own walk without following links, so that
// nothing in the folder goes unreported. The bytes returned are the ones to check and to
// publish: they are never read from disk again.
func Load(dir, name string) (*Package, []Finding, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve skill folder: %w", err)
	}
	var (
		found          collector
		pkg            = &Package{Name: name}
		entries, total int
	)
	err = filepath.WalkDir(root, func(full string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if full == root {
			return nil
		}
		rel, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		info, err := d.Info() // does not follow links
		if err != nil {
			return err
		}
		if entries++; entries > maxEntries {
			found.block("limits", "", 0, "The skill has too many files and folders.", "")
			return fs.SkipAll
		}
		if strings.Count(rel, "/") >= maxDepth {
			found.block("limits", rel, 0, fmt.Sprintf("Nested more than %d levels deep.", maxDepth), "")
			if info.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		switch {
		case info.IsDir():
			return nil
		case !info.Mode().IsRegular():
			found.block("symlink", rel, 0, "Links, devices, sockets and pipes cannot be published.", "")
			return nil
		case d.Name() == ".DS_Store":
			return nil
		}
		if len(pkg.Files) >= maxFiles {
			found.block("limits", "", 0, fmt.Sprintf("More than %d files.", maxFiles), "")
			return fs.SkipAll
		}
		data, err := readLimited(full)
		if errors.Is(err, errTooBig) {
			found.block("limits", rel, 0, "The file is larger than 512 KiB.", "")
			return nil
		}
		if err != nil {
			return err
		}
		if total += len(data); total > maxTotalBytes {
			found.block("limits", "", 0, "The skill is larger than 2 MiB.", "")
			return fs.SkipAll
		}
		pkg.Files = append(pkg.Files, File{Path: rel, Data: data})
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("read skill folder: %w", err)
	}
	slices.SortFunc(pkg.Files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return pkg, found.list, nil
}

var errTooBig = errors.New("file too big")

// readLimited reads one regular file, refusing a link swapped in after it was listed.
func readLimited(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxFileBytes {
		return nil, errTooBig
	}
	return data, nil
}
