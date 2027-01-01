// Package workspace decides which skills a caller sees. A workspace is one skills
// folder with its own catalog and install commands. The owner works in the folder the
// service ships with; every other signed-in user gets an empty folder of their own, so
// nobody sees someone else's skills.
package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/oscarprdev/my-skills-directory-backend/internal/auth"
	"github.com/oscarprdev/my-skills-directory-backend/internal/catalog"
	"github.com/oscarprdev/my-skills-directory-backend/internal/install"
	"github.com/oscarprdev/my-skills-directory-backend/internal/links"
	"github.com/oscarprdev/my-skills-directory-backend/internal/skills"
)

// ErrNotFound means there is no workspace for that user.
var ErrNotFound = errors.New("workspace not found")

// Workspace is everything one set of skills needs.
type Workspace struct {
	Skills    *skills.Repository
	Catalog   *catalog.Store
	Installer *install.Installer
	// IsOwner marks the shipped workspace: only its users may import with the server's GitHub access.
	IsOwner bool
}

// Open builds a workspace over a skills folder. The install commands point at publicURL and
// carry links signed by signer.
func Open(skillsDir, catalogPath, publicURL string, signer *links.Signer) (*Workspace, error) {
	return open(skillsDir, catalogPath, install.NewSignedLinks(publicURL, "", signer))
}

func open(skillsDir, catalogPath string, linker install.Linker) (*Workspace, error) {
	store, err := catalog.Open(catalogPath)
	if err != nil {
		return nil, err
	}
	return &Workspace{
		Skills:    skills.NewRepository(skillsDir),
		Catalog:   store,
		Installer: install.New(linker),
	}, nil
}

// Resolver is the strategy that maps a caller to a workspace: Single gives everyone the
// same one (local development), PerUser isolates users from each other.
type Resolver interface {
	// For is the workspace a signed-in caller works in.
	For(s *auth.Session) (*Workspace, error)
	// Owner is the workspace behind the public install links that name no user.
	Owner() *Workspace
	// ByUserID is the workspace of one user, behind that user's public install links.
	// It is ErrNotFound when the user has none yet.
	ByUserID(id string) (*Workspace, error)
}

// Single serves one workspace to everyone.
type Single struct{ ws *Workspace }

// NewSingle returns a Resolver that always answers with ws.
func NewSingle(ws *Workspace) *Single {
	ws.IsOwner = true
	return &Single{ws: ws}
}

// For returns the shared workspace.
func (r *Single) For(*auth.Session) (*Workspace, error) { return r.ws, nil }

// Owner returns the shared workspace.
func (r *Single) Owner() *Workspace { return r.ws }

// ByUserID finds nothing: there are no per-user workspaces.
func (r *Single) ByUserID(string) (*Workspace, error) { return nil, ErrNotFound }

// userID is what a user id may look like: it becomes a folder name, so nothing else gets in.
var userID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// ValidUserID reports whether id is safe to use as a folder name.
func ValidUserID(id string) bool { return userID.MatchString(id) }

// PerUser gives the owner the shipped workspace and every other user a private one under
// usersDir, created the first time they sign in.
type PerUser struct {
	owner     *Workspace
	owners    map[string]bool
	usersDir  string
	publicURL string
	signer    *links.Signer

	mu    sync.Mutex
	known map[string]*Workspace
}

// NewPerUser returns a Resolver where the users whose email is in ownerEmails share owner
// and everyone else is on their own. Their install links live under publicURL/u/<id>.
func NewPerUser(owner *Workspace, ownerEmails []string, usersDir, publicURL string, signer *links.Signer) *PerUser {
	owners := map[string]bool{}
	for _, e := range ownerEmails {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			owners[e] = true
		}
	}
	owner.IsOwner = true
	return &PerUser{
		owner:     owner,
		owners:    owners,
		usersDir:  usersDir,
		publicURL: strings.TrimRight(publicURL, "/"),
		signer:    signer,
		known:     map[string]*Workspace{},
	}
}

// For returns the owner's workspace for an owner and a private one for anybody else.
func (r *PerUser) For(s *auth.Session) (*Workspace, error) {
	if r.owners[strings.ToLower(s.Email)] {
		return r.owner, nil
	}
	return r.open(s.UserID, true)
}

// Owner returns the shipped workspace.
func (r *PerUser) Owner() *Workspace { return r.owner }

// ByUserID returns an existing user's workspace.
func (r *PerUser) ByUserID(id string) (*Workspace, error) { return r.open(id, false) }

func (r *PerUser) open(id string, create bool) (*Workspace, error) {
	if !ValidUserID(id) {
		return nil, ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if ws, ok := r.known[id]; ok {
		return ws, nil
	}
	root := filepath.Join(r.usersDir, id, "skills")
	if create {
		if err := os.MkdirAll(root, 0o755); err != nil {
			return nil, fmt.Errorf("create workspace: %w", err)
		}
	} else if _, err := os.Stat(root); err != nil {
		return nil, ErrNotFound
	}
	ws, err := open(root, filepath.Join(root, ".catalog.json"), install.NewSignedLinks(r.publicURL, "/u/"+id, r.signer))
	if err != nil {
		return nil, err
	}
	r.known[id] = ws
	return ws, nil
}
