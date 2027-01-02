package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/oscarprdev/my-skills-directory-backend/internal/fsutil"
)

const (
	skillFile     = "SKILL.md"
	maxFiles      = 200
	maxFileBytes  = 2 << 20
	maxTotalBytes = 20 << 20
	maxDepth      = 6
	// maxRefSegments bounds how many path segments are tried as a branch name (branches can contain slashes).
	maxRefSegments = 4
)

// GitHubSource imports skill folders from github.com through the contents API.
type GitHubSource struct {
	client  *http.Client
	apiBase string
	token   string
	// publicOnly refuses private repositories, so the token only raises the rate limit.
	publicOnly bool
}

// NewGitHubSource returns a source. The token is optional: it raises the rate limit and unlocks private repositories.
func NewGitHubSource(token string) *GitHubSource {
	return &GitHubSource{
		client:  &http.Client{Timeout: 20 * time.Second},
		apiBase: "https://api.github.com",
		token:   strings.TrimSpace(token),
	}
}

// NewPublicGitHubSource returns a source for people who must not see what the token can see:
// it imports from public repositories only.
func NewPublicGitHubSource(token string) *GitHubSource {
	g := NewGitHubSource(token)
	g.publicOnly = true
	return g
}

// location is a parsed GitHub URL: a repository plus the ways its path can split into branch and folder.
type location struct {
	owner, repo string
	candidates  []candidate
}

type candidate struct {
	ref string // empty means the repository's default branch
	dir string // folder holding the skill, empty for the repository root
}

func parseGitHubURL(raw string) (location, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || (u.Host != "github.com" && u.Host != "www.github.com") {
		return location{}, ErrInvalidURL
	}
	var parts []string
	for _, p := range strings.Split(u.Path, "/") {
		// A dot segment could walk the API path from this repository to another one.
		if p == "." || p == ".." {
			return location{}, ErrInvalidURL
		}
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) < 2 {
		return location{}, ErrInvalidURL
	}
	loc := location{owner: parts[0], repo: strings.TrimSuffix(parts[1], ".git")}

	if len(parts) == 2 {
		loc.candidates = []candidate{{}}
		return loc, nil
	}
	kind, rest := parts[2], parts[3:]
	if (kind != "blob" && kind != "tree") || len(rest) == 0 {
		return location{}, ErrInvalidURL
	}

	// The branch and the path share one slash-separated string, so try each split, shortest branch first.
	for i := 1; i <= len(rest) && i <= maxRefSegments; i++ {
		dirParts := rest[i:]
		if kind == "blob" {
			if len(dirParts) == 0 {
				continue
			}
			dirParts = dirParts[:len(dirParts)-1] // a file link means the folder that contains it
		}
		loc.candidates = append(loc.candidates, candidate{ref: strings.Join(rest[:i], "/"), dir: strings.Join(dirParts, "/")})
	}
	if len(loc.candidates) == 0 {
		return location{}, ErrInvalidURL
	}
	return loc, nil
}

type entry struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Type        string `json:"type"`
	Size        int64  `json:"size"`
	DownloadURL string `json:"download_url"`
}

// budget tracks how much has been downloaded so a huge folder cannot fill the disk.
type budget struct {
	files int
	bytes int64
}

// Fetch downloads the skill folder at rawURL into dest.
func (g *GitHubSource) Fetch(ctx context.Context, rawURL, dest string) (Result, error) {
	loc, err := parseGitHubURL(rawURL)
	if err != nil {
		return Result{}, err
	}

	if g.publicOnly {
		if err := g.requirePublic(ctx, loc); err != nil {
			return Result{}, err
		}
	}

	var (
		entries []entry
		chosen  candidate
		found   bool
		lastErr = ErrRemoteNotFound
	)
	for _, c := range loc.candidates {
		entries, err = g.list(ctx, loc, c.ref, c.dir)
		if errors.Is(err, ErrRemoteNotFound) {
			continue // probably the wrong branch/path split
		}
		if err != nil {
			return Result{}, err
		}
		chosen, found = c, true
		break
	}
	if !found {
		return Result{}, lastErr
	}

	hasSkillFile := false
	for _, e := range entries {
		if e.Type == "file" && e.Name == skillFile {
			hasSkillFile = true
		}
	}
	if !hasSkillFile {
		return Result{}, ErrNoSkillFile
	}

	var spent budget
	if err := g.copyEntries(ctx, loc, chosen.ref, entries, dest, "", 0, &spent); err != nil {
		return Result{}, err
	}

	folder := loc.repo
	if chosen.dir != "" {
		folder = path.Base(chosen.dir)
	}
	return Result{Folder: folder}, nil
}

func (g *GitHubSource) copyEntries(ctx context.Context, loc location, ref string, entries []entry, dest, rel string, depth int, spent *budget) error {
	for _, e := range entries {
		if e.Name == ".git" || e.Name == "node_modules" || e.Name == ".DS_Store" {
			continue
		}
		entryRel := path.Join(rel, e.Name)
		switch e.Type {
		case "dir":
			if depth >= maxDepth {
				return ErrTooLarge
			}
			children, err := g.list(ctx, loc, ref, e.Path)
			if err != nil {
				return err
			}
			if err := g.copyEntries(ctx, loc, ref, children, dest, entryRel, depth+1, spent); err != nil {
				return err
			}
		case "file":
			if e.DownloadURL == "" {
				continue
			}
			spent.files++
			spent.bytes += e.Size
			if e.Size > maxFileBytes || spent.files > maxFiles || spent.bytes > maxTotalBytes {
				return ErrTooLarge
			}
			data, err := g.download(ctx, e.DownloadURL)
			if err != nil {
				return err
			}
			target, err := fsutil.SafeJoin(dest, entryRel)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(target, data, fileMode(entryRel)); err != nil {
				return err
			}
		}
		// Symlinks and submodules are skipped: they do not hold content of their own.
	}
	return nil
}

// fileMode makes shell scripts runnable, since the contents API does not report file modes.
func fileMode(rel string) os.FileMode {
	if strings.HasPrefix(rel, "scripts/") || strings.HasSuffix(rel, ".sh") {
		return 0o755
	}
	return 0o644
}

// requirePublic answers ErrRemoteNotFound unless GitHub says the repository is not private.
func (g *GitHubSource) requirePublic(ctx context.Context, loc location) error {
	endpoint := g.apiBase + "/repos/" + url.PathEscape(loc.owner) + "/" + url.PathEscape(loc.repo)
	body, err := g.get(ctx, endpoint, true, 1<<20)
	if err != nil {
		return err
	}
	var repo struct {
		Private *bool `json:"private"`
	}
	if err := json.Unmarshal(body, &repo); err != nil || repo.Private == nil || *repo.Private {
		return ErrRemoteNotFound
	}
	return nil
}

// list returns the entries of a folder. It reports ErrNotFolder when dir is a file.
func (g *GitHubSource) list(ctx context.Context, loc location, ref, dir string) ([]entry, error) {
	endpoint := g.apiBase + "/repos/" + url.PathEscape(loc.owner) + "/" + url.PathEscape(loc.repo) + "/contents"
	if dir != "" {
		segments := strings.Split(dir, "/")
		for i, s := range segments {
			segments[i] = url.PathEscape(s)
		}
		endpoint += "/" + strings.Join(segments, "/")
	}
	if ref != "" {
		endpoint += "?ref=" + url.QueryEscape(ref)
	}

	body, err := g.get(ctx, endpoint, true, 4<<20)
	if err != nil {
		return nil, err
	}
	var entries []entry
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, ErrNotFolder // a single JSON object means the path is a file
	}
	return entries, nil
}

func (g *GitHubSource) download(ctx context.Context, rawURL string) ([]byte, error) {
	return g.get(ctx, rawURL, false, maxFileBytes)
}

// get fetches a URL and returns at most limit bytes, mapping GitHub failures to this package's errors.
func (g *GitHubSource) get(ctx context.Context, rawURL string, api bool, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "my-skills-directory/1.0 (+skill import)")
	if api {
		req.Header.Set("Accept", "application/vnd.github+json")
		if g.token != "" {
			req.Header.Set("Authorization", "Bearer "+g.token)
		}
	}

	resp, err := g.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("reach GitHub: %w", err)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, ErrRemoteNotFound
	case resp.StatusCode == http.StatusTooManyRequests,
		resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0":
		return nil, ErrRateLimited
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return nil, ErrRemoteNotFound
	case resp.StatusCode/100 != 2:
		return nil, fmt.Errorf("github returned HTTP %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read GitHub response: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, ErrTooLarge
	}
	return data, nil
}
