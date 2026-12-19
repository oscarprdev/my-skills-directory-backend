// Package catalog stores per-skill metadata (category and tags) in a JSON file next to the skills.
// Keeping it outside SKILL.md leaves the skills themselves untouched and portable.
package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

const (
	maxCategoryLen = 60
	maxTagLen      = 32
	maxTags        = 20
)

// Entry is the metadata attached to one skill.
type Entry struct {
	Category string   `json:"category"`
	Tags     []string `json:"tags"`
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
	e := s.doc.Skills[name]
	if e.Tags == nil {
		e.Tags = []string{}
	}
	return e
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

// Normalize trims the category and turns tags into a sorted, de-duplicated list of short kebab-case labels.
func Normalize(e Entry) Entry {
	category := strings.Join(strings.Fields(e.Category), " ")
	if len(category) > maxCategoryLen {
		category = strings.TrimSpace(category[:maxCategoryLen])
	}

	seen := map[string]bool{}
	tags := []string{}
	for _, raw := range e.Tags {
		tag := strings.ToLower(strings.Join(strings.Fields(raw), "-"))
		tag = strings.Trim(tag, "#-")
		if len(tag) > maxTagLen {
			tag = tag[:maxTagLen]
		}
		if tag == "" || seen[tag] {
			continue
		}
		seen[tag] = true
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	if len(tags) > maxTags {
		tags = tags[:maxTags]
	}
	return Entry{Category: category, Tags: tags}
}
