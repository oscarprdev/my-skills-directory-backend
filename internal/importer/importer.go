// Package importer downloads a skill folder from a remote location into a local directory.
package importer

import (
	"context"
	"errors"
	"regexp"
	"strings"
)

var (
	ErrInvalidURL     = errors.New("that is not a GitHub link to a file or folder (github.com/<owner>/<repo>/blob|tree/<branch>/<path>)")
	ErrNotFolder      = errors.New("that link points to a file that is not in a skill folder")
	ErrRemoteNotFound = errors.New("nothing found at that link: check the URL, or set GITHUB_TOKEN to import from a private repository")
	ErrNoSkillFile    = errors.New("that folder has no SKILL.md")
	ErrRateLimited    = errors.New("GitHub rate limit reached: set GITHUB_TOKEN in .env to raise it")
	ErrTooLarge       = errors.New("that folder is too large to import as a skill")
)

// Result describes what a source downloaded.
type Result struct {
	// Folder is the name of the remote folder the skill lives in (the repository name for a repository root).
	Folder string
}

// Source downloads the skill folder a URL points to into dest, which must already exist.
// Implementations are swappable: GitHub today, other hosts later.
type Source interface {
	Fetch(ctx context.Context, rawURL, dest string) (Result, error)
}

// DefaultName picks a kebab-case skill name from the SKILL.md frontmatter name, falling back to
// the remote folder name.
func DefaultName(frontmatterName, folder string) string {
	for _, candidate := range []string{frontmatterName, folder} {
		if name := Slug(candidate); name != "" {
			return name
		}
	}
	return "skill"
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// Slug converts text to kebab-case, at most 64 characters. It returns "" when nothing usable is left.
func Slug(s string) string {
	slug := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(slug) > 64 {
		slug = strings.TrimRight(slug[:64], "-")
	}
	return slug
}
