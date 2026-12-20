// Package catalog stores per-skill metadata (the category) in a JSON file next to the skills.
// Keeping it outside SKILL.md leaves the skills themselves untouched and portable.
package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	maxCategoryLen = 60
)

// Entry is the metadata attached to one skill. Catalog files written when skills also had tags still load:
// the old "tags" field is ignored and dropped the next time the file is saved.
type Entry struct {
	Category string `json:"category"`
}

type document struct {
	Skills map[string]Entry `json:"skills"`
}

// Store is a concurrency-safe, file-backed catalog.
type Store struct {
	mu   sync.RWMutex
	path string
	doc  document
}

// Open loads the catalog at path. A missing file is an empty catalog.
func Open(path string) (*Store, error) {
	s := &Store{path: path, doc: document{Skills: map[string]Entry{}}}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read catalog: %w", err)
	}
	if err := json.Unmarshal(raw, &s.doc); err != nil {
		return nil, fmt.Errorf("parse catalog %s: %w", path, err)
	}
	if s.doc.Skills == nil {
		s.doc.Skills = map[string]Entry{}
	}
	return s, nil
}

// Get returns the metadata for a skill, or an empty entry.
func (s *Store) Get(name string) Entry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.doc.Skills[name]
}

// Set normalizes and saves the metadata for a skill, returning what was stored.
func (s *Store) Set(name string, e Entry) (Entry, error) {
	e = Normalize(e)

	s.mu.Lock()
	defer s.mu.Unlock()
	prev, had := s.doc.Skills[name]
	s.doc.Skills[name] = e
	if err := s.persist(); err != nil {
		if had {
			s.doc.Skills[name] = prev
		} else {
			delete(s.doc.Skills, name)
		}
		return Entry{}, err
	}
	return e, nil
}

// persist writes the catalog atomically. Callers must hold the write lock.
func (s *Store) persist() error {
	raw, err := json.MarshalIndent(s.doc, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("create catalog dir: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".catalog-*.json")
	if err != nil {
		return fmt.Errorf("write catalog: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		tmp.Close()
		return fmt.Errorf("write catalog: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write catalog: %w", err)
	}
	return os.Rename(tmp.Name(), s.path)
}

// Normalize collapses whitespace in the category and caps its length.
func Normalize(e Entry) Entry {
	category := strings.Join(strings.Fields(e.Category), " ")
	if len(category) > maxCategoryLen {
		category = strings.TrimSpace(category[:maxCategoryLen])
	}
	return Entry{Category: category}
}

// Delete forgets the metadata of a skill. A skill without an entry is fine.
func (s *Store) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, had := s.doc.Skills[name]
	if !had {
		return nil
	}
	delete(s.doc.Skills, name)
	if err := s.persist(); err != nil {
		s.doc.Skills[name] = prev
		return err
	}
	return nil
}

// Rename moves the metadata of a skill to its new name. A skill without an entry is fine.
func (s *Store) Rename(oldName, newName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, had := s.doc.Skills[oldName]
	if !had {
		return nil
	}
	delete(s.doc.Skills, oldName)
	s.doc.Skills[newName] = prev
	if err := s.persist(); err != nil {
		delete(s.doc.Skills, newName)
		s.doc.Skills[oldName] = prev
		return err
	}
	return nil
}
