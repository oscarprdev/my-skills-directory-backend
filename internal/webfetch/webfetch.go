// Package webfetch downloads documentation pages and turns them into compact Markdown for the agent.
package webfetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Page is a fetched document reduced to text.
type Page struct {
	URL       string
	Title     string
	Text      string
	Truncated bool
}

// Fetcher retrieves a URL as text. The agent depends on this interface so tests can fake it.
type Fetcher interface {
	Fetch(ctx context.Context, rawURL string) (*Page, error)
}

// ErrUnsupportedContent is returned for binary or unknown content types.
var ErrUnsupportedContent = errors.New("unsupported content type")

// HTTPFetcher fetches pages over HTTP(S).
type HTTPFetcher struct {
	client   *http.Client
	maxBytes int64
	maxChars int
}

// NewHTTPFetcher returns a fetcher with sane limits for documentation pages.
func NewHTTPFetcher() *HTTPFetcher {
	return &HTTPFetcher{
		client:   &http.Client{Timeout: 20 * time.Second},
		maxBytes: 3 << 20,
		maxChars: 60_000,
	}
}

// Fetch downloads rawURL and converts HTML to Markdown. Plain text, Markdown and JSON pass through.
func (f *HTTPFetcher) Fetch(ctx context.Context, rawURL string) (*Page, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("only absolute http(s) URLs are supported: %q", rawURL)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "my-skills-directory/1.0 (+skill creator)")
	req.Header.Set("Accept", "text/html, text/markdown, text/plain;q=0.9, */*;q=0.5")

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", u, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("fetch %s: HTTP %d", u, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, f.maxBytes))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", u, err)
	}

	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	page := &Page{URL: resp.Request.URL.String()}
	switch {
	case mediaType == "text/html" || mediaType == "application/xhtml+xml" || (mediaType == "" && looksLikeHTML(body)):
		page.Title, page.Text = HTMLToMarkdown(body, resp.Request.URL)
	case strings.HasPrefix(mediaType, "text/") || mediaType == "application/json" || strings.HasSuffix(mediaType, "+json"):
		page.Text = string(body)
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedContent, mediaType)
	}

	if len(page.Text) > f.maxChars {
		page.Text = page.Text[:f.maxChars]
		page.Truncated = true
	}
	return page, nil
}

func looksLikeHTML(body []byte) bool {
	head := strings.ToLower(string(body[:min(len(body), 512)]))
	return strings.Contains(head, "<html") || strings.Contains(head, "<!doctype html")
}
