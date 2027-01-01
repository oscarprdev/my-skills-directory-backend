// Package published keeps the checked snapshots users share with everyone, and who shared
// them. A snapshot never changes until its publisher publishes again, and only its publisher
// removes it.
//
//	<dir>/<userID>/profile.json
//	<dir>/<userID>/skills/<name>/publication.json
//	<dir>/<userID>/skills/<name>/files/...
//
// Folders starting with "." under skills/ are snapshots being written or removed. They are
// never loaded.
//
// Everything is scanned once into memory, so the service must run as a single instance.
package published

import (
	"bytes"
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/oscarprdev/my-skills-directory-backend/internal/auth"
	"github.com/oscarprdev/my-skills-directory-backend/internal/fsutil"
	"github.com/oscarprdev/my-skills-directory-backend/internal/install"
	"github.com/oscarprdev/my-skills-directory-backend/internal/safety"
	"github.com/oscarprdev/my-skills-directory-backend/internal/skills"
	"github.com/oscarprdev/my-skills-directory-backend/internal/workspace"
)

const (
	// MaxPerUser is how many skills one user can have published at once.
	MaxPerUser = 50

	maxDisplayName  = 60
	publicationFile = "publication.json"
	profileFile     = "profile.json"
	filesDir        = "files"
)

// ErrRemoved means the user unpublished something while this publish was under way.
var ErrRemoved = errors.New("unpublished while publishing")

// ErrLimit means the user cannot publish any more skills.
var ErrLimit = fmt.Errorf("you already have %d published skills, unpublish one first", MaxPerUser)

// Author is the public face of a publisher. It never holds an email.
type Author struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
}

// Publication describes one snapshot, as stored in publication.json.
type Publication struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Category    string           `json:"category"`
	Revision    string           `json:"revision"`
	PublishedAt time.Time        `json:"publishedAt"`
	FileCount   int              `json:"fileCount"`
	Warnings    []safety.Finding `json:"warnings"`
}

// Skill is a published snapshot and who published it.
type Skill struct {
	Publication
	Author Author
	Files  []fsutil.File
}

// Draft is a checked skill about to be published.
type Draft struct {
	Name        string
	Description string
	Category    string
	Warnings    []safety.Finding
	Files       []safety.File // the bytes that passed the check
}

// User is a user with at least one published skill.
type User struct {
	ID              string    `json:"id"`
	DisplayName     string    `json:"displayName"`
	PublishedCount  int       `json:"publishedCount"`
	LastPublishedAt time.Time `json:"lastPublishedAt"`
}

// Filter narrows a listing. Every field that is set must match.
type Filter struct {
	Query         string
	Author        string
	ExcludeAuthor string
	Category      string
	Limit, Offset int
}

type entry struct {
	Publication
	files []fsutil.File
}

type account struct {
	displayName string
	hasProfile  bool
	skills      map[string]entry
}

// Store is the published skills on disk with an in-memory index.
type Store struct {
	dir string
	// mu guards the index and the folders: reads of files hold it too.
	mu       sync.RWMutex
	accounts map[string]*account
	removals map[string]uint64 // unpublishes per user since start
}

// Open scans dir. A broken entry is logged and skipped.
func Open(dir string) (*Store, error) {
	s := &Store{dir: dir, accounts: map[string]*account{}, removals: map[string]uint64{}}
	users, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read published skills: %w", err)
	}
	for _, u := range users {
		if u.IsDir() && workspace.ValidUserID(u.Name()) {
			s.load(u.Name())
		}
	}
	return s, nil
}

func (s *Store) load(userID string) {
	a := &account{displayName: displayName("", userID), skills: map[string]entry{}}

	var profile struct {
		DisplayName string `json:"displayName"`
	}
	if err := readJSON(filepath.Join(s.dir, userID, profileFile), &profile); err == nil {
		a.displayName, a.hasProfile = displayName(profile.DisplayName, userID), true
	} else if !errors.Is(err, fs.ErrNotExist) {
		log.Printf("published: profile of %s: %v", userID, err)
	}

	list, err := os.ReadDir(s.skillsDir(userID))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("published: skills of %s: %v", userID, err)
	}
	for _, item := range list {
		full := filepath.Join(s.skillsDir(userID), item.Name())
		if strings.HasPrefix(item.Name(), ".") {
			// Left by an interrupted publish or unpublish: never brought back.
			if err := os.RemoveAll(full); err != nil {
				log.Printf("published: remove leftover %s: %v", full, err)
			}
			continue
		}
		if !item.IsDir() || !skills.ValidNewName(item.Name()) {
			continue
		}
		e, err := readEntry(full, item.Name())
		if err != nil {
			log.Printf("published: skipping %s: %v", full, err)
			continue
		}
		a.skills[item.Name()] = e
	}
	if a.hasProfile || len(a.skills) > 0 {
		s.accounts[userID] = a
	}
}

func readEntry(dir, name string) (entry, error) {
	var e entry
	if err := readJSON(filepath.Join(dir, publicationFile), &e.Publication); err != nil {
		return entry{}, err
	}
	files, _, err := fsutil.ListFiles(filepath.Join(dir, filesDir))
	if err != nil {
		return entry{}, err
	}
	hasSkillFile := slices.ContainsFunc(files, func(f fsutil.File) bool { return f.Path == skills.SkillFile })
	if e.Name != name || !hasSkillFile || len(files) != e.FileCount {
		return entry{}, errors.New("the publication does not match its files")
	}
	if e.Warnings == nil {
		e.Warnings = []safety.Finding{}
	}
	e.files = files
	return e, nil
}

// Revision identifies the content of a skill: its category and every file.
func Revision(category string, files []safety.File) string {
	h := sha256.New()
	fmt.Fprintf(h, "%d:%s", len(category), category)
	for _, f := range files {
		fmt.Fprintf(h, "%d:%s%d:", len(f.Path), f.Path, len(f.Data))
		h.Write(f.Data)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Publish stores draft as the caller's snapshot, replacing an earlier one. created reports
// that there was none. removals is what Removals answered when the request started. The
// caller must have checked the draft.
func (s *Store) Publish(session *auth.Session, draft Draft, removals uint64) (Skill, bool, error) {
	userID := session.UserID
	if !workspace.ValidUserID(userID) || !skills.ValidNewName(draft.Name) {
		return Skill{}, false, skills.ErrInvalidName
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.removals[userID] != removals {
		return Skill{}, false, ErrRemoved
	}
	a := s.accounts[userID]
	if a == nil {
		a = &account{skills: map[string]entry{}}
	}
	_, replacing := a.skills[draft.Name]
	if !replacing && len(a.skills) >= MaxPerUser {
		return Skill{}, false, ErrLimit
	}

	parent := s.skillsDir(userID)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return Skill{}, false, fmt.Errorf("publish: %w", err)
	}
	name := displayName(session.Name, userID)
	if err := s.writeProfile(userID, name); err != nil {
		return Skill{}, false, err
	}
	a.displayName, a.hasProfile = name, true
	s.accounts[userID] = a

	e := entry{Publication: Publication{
		Name:        draft.Name,
		Description: draft.Description,
		Category:    draft.Category,
		Revision:    Revision(draft.Category, draft.Files),
		PublishedAt: time.Now().UTC().Truncate(time.Second),
		FileCount:   len(draft.Files),
		Warnings:    append([]safety.Finding{}, draft.Warnings...),
	}}

	staging, err := os.MkdirTemp(parent, ".staging-*")
	if err != nil {
		return Skill{}, false, fmt.Errorf("publish: %w", err)
	}
	defer os.RemoveAll(staging)
	for _, f := range draft.Files {
		target, err := fsutil.SafeJoin(filepath.Join(staging, filesDir), f.Path)
		if err != nil {
			return Skill{}, false, err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return Skill{}, false, fmt.Errorf("publish: %w", err)
		}
		if err := os.WriteFile(target, f.Data, 0o644); err != nil {
			return Skill{}, false, fmt.Errorf("publish: %w", err)
		}
		e.files = append(e.files, fsutil.File{Path: f.Path, Size: int64(len(f.Data))})
	}
	raw, err := json.Marshal(e.Publication)
	if err != nil {
		return Skill{}, false, err
	}
	if err := os.WriteFile(filepath.Join(staging, publicationFile), raw, 0o644); err != nil {
		return Skill{}, false, fmt.Errorf("publish: %w", err)
	}

	// Swap the new snapshot in, keeping the old one until that worked.
	dest := filepath.Join(parent, draft.Name)
	aside := filepath.Join(parent, ".aside-"+randomSuffix())
	hadOld := true
	if err := os.Rename(dest, aside); errors.Is(err, fs.ErrNotExist) {
		hadOld = false
	} else if err != nil {
		return Skill{}, false, fmt.Errorf("publish: %w", err)
	}
	if err := os.Rename(staging, dest); err != nil {
		if hadOld {
			if restore := os.Rename(aside, dest); restore != nil {
				delete(a.skills, draft.Name)
				log.Printf("published: restore %s: %v", dest, restore)
			}
		}
		return Skill{}, false, fmt.Errorf("publish: %w", err)
	}
	if hadOld {
		if err := os.RemoveAll(aside); err != nil {
			log.Printf("published: remove %s: %v", aside, err)
		}
	}
	a.skills[draft.Name] = e
	return a.skill(userID, e), !replacing, nil
}

// Removals counts the unpublishes of a user. A publish reads it when it starts and hands it
// to Publish, which refuses when something was removed in between.
func (s *Store) Removals(userID string) uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.removals[userID]
}

// Unpublish removes the user's snapshot of name. It is not an error when there is none.
//
// The skill leaves the index first and its folder is then moved aside in one rename, so that a
// failure while deleting never brings it back. If the rename fails, its publication.json is
// removed instead. If that fails too the error is returned, and calling again retries.
func (s *Store) Unpublish(userID, name string) error {
	if !workspace.ValidUserID(userID) || !skills.ValidNewName(name) {
		return nil // nothing can have been published under these
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removals[userID]++
	if a := s.accounts[userID]; a != nil {
		delete(a.skills, name)
	}
	parent := s.skillsDir(userID)
	dir := filepath.Join(parent, name)
	aside := filepath.Join(parent, ".aside-"+randomSuffix())
	if err := os.Rename(dir, aside); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		// A snapshot without publication.json is never loaded, so removing it alone keeps
		// the skill gone after a restart.
		if rm := os.Remove(filepath.Join(dir, publicationFile)); rm != nil && !errors.Is(rm, fs.ErrNotExist) {
			return fmt.Errorf("unpublish: %w", errors.Join(err, rm))
		}
		aside = dir
	}
	if err := os.RemoveAll(aside); err != nil {
		log.Printf("published: remove %s: %v", aside, err)
	}
	return nil
}

// Get returns one published skill.
func (s *Store) Get(userID, name string) (Skill, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.get(userID, name)
}

// Detail returns a published skill and its SKILL.md, both from the same snapshot.
func (s *Store) Detail(userID, name string) (Skill, []byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sk, err := s.get(userID, name)
	if err != nil {
		return Skill{}, nil, err
	}
	raw, err := os.ReadFile(filepath.Join(s.skillsDir(userID), name, filesDir, skills.SkillFile))
	if err != nil {
		return Skill{}, nil, fmt.Errorf("read published skill: %w", err)
	}
	return sk, raw, nil
}

// File returns one file of a published skill. Only files of the snapshot can be read.
func (s *Store) File(userID, name, rel string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sk, err := s.get(userID, name)
	if err != nil {
		return nil, err
	}
	full, err := fsutil.SafeJoin(filepath.Join(s.skillsDir(userID), name, filesDir), rel)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(sk.Files, func(f fsutil.File) bool { return f.Path == rel }) {
		return nil, skills.ErrFileNotFound
	}
	return os.ReadFile(full)
}

// Archive returns the tar.gz of a published skill.
func (s *Store) Archive(userID, name string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := s.get(userID, name); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := install.WriteArchive(&buf, name, filepath.Join(s.skillsDir(userID), name, filesDir)); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// List returns one page of published skills, newest first, and how many match in all.
func (s *Store) List(f Filter) ([]Skill, int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	query := strings.ToLower(f.Query)
	var out []Skill
	for userID, a := range s.accounts {
		if (f.Author != "" && userID != f.Author) || (f.ExcludeAuthor != "" && userID == f.ExcludeAuthor) {
			continue
		}
		for _, e := range a.skills {
			if f.Category != "" && e.Category != f.Category {
				continue
			}
			if !contains(query, e.Name, e.Description, a.displayName) {
				continue
			}
			out = append(out, a.skill(userID, e))
		}
	}
	slices.SortFunc(out, func(a, b Skill) int {
		return cmp.Or(b.PublishedAt.Compare(a.PublishedAt), cmp.Compare(a.Author.ID, b.Author.ID), cmp.Compare(a.Name, b.Name))
	})
	return page(out, f.Limit, f.Offset), len(out)
}

// Users returns one page of the users who have something published, the most first.
func (s *Store) Users(query string, limit, offset int) ([]User, int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	query = strings.ToLower(query)
	var out []User
	for userID, a := range s.accounts {
		if len(a.skills) > 0 && contains(query, a.displayName) {
			out = append(out, a.user(userID))
		}
	}
	slices.SortFunc(out, func(a, b User) int {
		return cmp.Or(cmp.Compare(b.PublishedCount, a.PublishedCount), cmp.Compare(a.DisplayName, b.DisplayName), cmp.Compare(a.ID, b.ID))
	})
	return page(out, limit, offset), len(out)
}

// User returns a user who has something published.
func (s *Store) User(userID string) (User, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a := s.accounts[userID]
	if a == nil || len(a.skills) == 0 {
		return User{}, false
	}
	return a.user(userID), true
}

// TouchProfile follows a change of name of someone who has published before.
func (s *Store) TouchProfile(session *auth.Session) {
	name := displayName(session.Name, session.UserID)
	stale := func() *account {
		if a := s.accounts[session.UserID]; a != nil && a.hasProfile && a.displayName != name {
			return a
		}
		return nil
	}

	s.mu.RLock()
	changed := stale() != nil
	s.mu.RUnlock()
	if !changed {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if a := stale(); a != nil {
		if err := s.writeProfile(session.UserID, name); err != nil {
			log.Printf("published: %v", err)
			return
		}
		a.displayName = name
	}
}

func (s *Store) get(userID, name string) (Skill, error) {
	if a := s.accounts[userID]; a != nil {
		if e, ok := a.skills[name]; ok {
			return a.skill(userID, e), nil
		}
	}
	return Skill{}, skills.ErrNotFound
}

func (s *Store) skillsDir(userID string) string { return filepath.Join(s.dir, userID, "skills") }

func (s *Store) writeProfile(userID, name string) error {
	raw, err := json.Marshal(map[string]string{"displayName": name})
	if err != nil {
		return err
	}
	dir := filepath.Join(s.dir, userID)
	tmp, err := os.CreateTemp(dir, ".profile-*.json")
	if err != nil {
		return fmt.Errorf("write profile: %w", err)
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(raw)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("write profile: %w", err)
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, profileFile))
}

func (a *account) skill(userID string, e entry) Skill {
	return Skill{Publication: e.Publication, Author: Author{ID: userID, DisplayName: a.displayName}, Files: e.files}
}

func (a *account) user(userID string) User {
	u := User{ID: userID, DisplayName: a.displayName, PublishedCount: len(a.skills)}
	for _, e := range a.skills {
		if e.PublishedAt.After(u.LastPublishedAt) {
			u.LastPublishedAt = e.PublishedAt
		}
	}
	return u
}

// displayName makes the name of a session safe to show to everyone. Auth Manager names can be
// an email address, and no email is ever shown.
func displayName(raw, userID string) string {
	name := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r), unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r):
			return -1
		}
		return r
	}, raw)
	name = strings.Join(strings.Fields(name), " ")
	email := strings.ContainsAny(name, "@\uFF20\uFE6B") // looked for before cutting
	if runes := []rune(name); len(runes) > maxDisplayName {
		name = strings.TrimSpace(string(runes[:maxDisplayName]))
	}
	if name == "" || email {
		return "User " + userID[:min(6, len(userID))]
	}
	return name
}

func contains(query string, values ...string) bool {
	if query == "" {
		return true
	}
	return slices.ContainsFunc(values, func(v string) bool { return strings.Contains(strings.ToLower(v), query) })
}

// page cuts a sorted list. It never returns nil.
func page[T any](list []T, limit, offset int) []T {
	if offset >= len(list) {
		return []T{}
	}
	list = list[offset:]
	return list[:min(limit, len(list))]
}

func randomSuffix() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func readJSON(path string, v any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}
