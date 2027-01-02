// Package links signs the private install links, so a terminal can download one resource for a
// short while without ever holding the session token.
package links

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// MinSecretLength is the shortest secret NewSigner accepts.
const MinSecretLength = 32

// ErrShortSecret means the configured secret is too weak to sign links with.
var ErrShortSecret = errors.New("link secret is too short")

// Signer creates and checks tokens that open one exact path until they expire.
type Signer struct {
	key []byte
	ttl time.Duration
	now func() time.Time
}

// NewSigner returns a Signer whose tokens last ttl. An empty secret means a random key, so
// links stop working when the process restarts.
func NewSigner(secret string, ttl time.Duration) (*Signer, error) {
	key := []byte(secret)
	switch {
	case secret == "":
		key = make([]byte, MinSecretLength)
		if _, err := rand.Read(key); err != nil {
			return nil, fmt.Errorf("create link key: %w", err)
		}
	case len(secret) < MinSecretLength:
		return nil, fmt.Errorf("%w: it needs at least %d characters", ErrShortSecret, MinSecretLength)
	}
	return &Signer{key: key, ttl: ttl, now: time.Now}, nil
}

// Expiry is when a token signed now stops working.
func (s *Signer) Expiry() time.Time {
	return time.Unix(s.now().Add(s.ttl).Unix(), 0).UTC()
}

// Sign returns a token for path, the decoded resource path as the router sees it.
func (s *Signer) Sign(path string) (token string, expires time.Time) {
	expires = s.Expiry()
	stamp := strconv.FormatInt(expires.Unix(), 10)
	return stamp + "." + s.mac(path, stamp), expires
}

// Valid reports whether token was signed for exactly this path and has not expired.
func (s *Signer) Valid(path, token string) bool {
	stamp, mac, ok := strings.Cut(token, ".")
	if !ok {
		return false
	}
	expires, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil || !s.now().Before(time.Unix(expires, 0)) {
		return false
	}
	return hmac.Equal([]byte(mac), []byte(s.mac(path, stamp)))
}

// mac is unambiguous because stamp is a number and comes last.
func (s *Signer) mac(path, stamp string) string {
	h := hmac.New(sha256.New, s.key)
	h.Write([]byte("v1\n" + path + "\n" + stamp))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}
