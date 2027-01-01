package install

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/oscarprdev/my-skills-directory-backend/internal/links"
)

// Files a Linker can point to for one skill.
const (
	ScriptFile  = "install.sh"
	ArchiveFile = "archive.tar.gz"
)

// Linker is the strategy that builds the URLs an install command opens: SignedLinks for
// private skills, PublicLinks for published ones.
type Linker interface {
	// SkillURL is where file (ScriptFile or ArchiveFile) of a skill is served.
	SkillURL(name, file string) string
	// Expires is when links created now stop working, nil when they do not expire.
	Expires() *time.Time
}

// CategoryLinker is a Linker that can also install a whole category.
type CategoryLinker interface {
	Linker
	CategoryURL(category string) string
}

// PublicLinks opens published skills: anyone can, and the links do not expire.
type PublicLinks struct {
	baseURL string
	userID  string
}

// NewPublicLinks returns the links to the published skills of a user.
func NewPublicLinks(baseURL, userID string) *PublicLinks {
	return &PublicLinks{baseURL: strings.TrimRight(baseURL, "/"), userID: userID}
}

// SkillURL returns the public link to a file of a published skill.
func (l *PublicLinks) SkillURL(name, file string) string {
	return fmt.Sprintf("%s/api/users/%s/skills/%s/%s", l.baseURL, l.userID, name, file)
}

// Expires is nil: public links do not expire.
func (l *PublicLinks) Expires() *time.Time { return nil }

// Notice is what the install script of a published skill tells the person running it.
func (l *PublicLinks) Notice() string {
	return "Another user published this skill. It was checked automatically, which does not prove it is safe: read it before you use it."
}

// SignedLinks opens private skills through short-lived signed URLs.
type SignedLinks struct {
	baseURL string
	prefix  string // "" for the owner, "/u/<id>" for a user
	signer  *links.Signer
}

// NewSignedLinks returns links under baseURL+prefix signed by signer.
func NewSignedLinks(baseURL, prefix string, signer *links.Signer) *SignedLinks {
	return &SignedLinks{baseURL: strings.TrimRight(baseURL, "/"), prefix: prefix, signer: signer}
}

// SkillURL returns a signed link to a file of a skill.
func (l *SignedLinks) SkillURL(name, file string) string {
	path := fmt.Sprintf("%s/api/skills/%s/%s", l.prefix, name, file)
	return l.signed(path, path)
}

// CategoryURL returns a signed link to the install script of a category.
func (l *SignedLinks) CategoryURL(category string) string {
	// The signature covers the decoded path, the URL carries the escaped one.
	return l.signed(
		l.prefix+"/api/categories/"+category+"/install.sh",
		l.prefix+"/api/categories/"+url.PathEscape(category)+"/install.sh",
	)
}

// Expires is when a link signed now stops working.
func (l *SignedLinks) Expires() *time.Time {
	at := l.signer.Expiry()
	return &at
}

func (l *SignedLinks) signed(resource, escaped string) string {
	token, _ := l.signer.Sign(resource)
	return l.baseURL + escaped + "?t=" + token
}
