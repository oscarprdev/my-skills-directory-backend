package webfetch

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestHTMLToMarkdown(t *testing.T) {
	base, _ := url.Parse("https://docs.example.com/guide/intro")
	tests := []struct {
		name      string
		html      string
		wantTitle string
		contains  []string
		excludes  []string
	}{
		{
			name:      "prefers main content and drops chrome",
			html:      `<html><head><title> Intro | Docs </title><script>var x=1</script></head><body><nav>Menu</nav><main><h1>Getting started</h1><p>Install the <code>cli</code> first.</p></main><footer>Copyright</footer></body></html>`,
			wantTitle: "Intro | Docs",
			contains:  []string{"# Getting started", "Install the `cli` first."},
			excludes:  []string{"Menu", "Copyright", "var x"},
		},
		{
			name:     "keeps code blocks with language",
			html:     `<body><pre><code class="language-go">func main() {\n}</code></pre></body>`,
			contains: []string{"```go\nfunc main() {\\n}\n```"},
		},
		{
			name:     "resolves relative links",
			html:     `<body><p>See <a href="../api">the API</a> and <a href="#top">top</a>.</p></body>`,
			contains: []string{"[the API](https://docs.example.com/api)", "[top](#top)"},
		},
		{
			name:     "renders lists and tables",
			html:     `<body><ul><li>one</li><li>two</li></ul><table><tr><th>Flag</th><th>Use</th></tr><tr><td>-g</td><td>global</td></tr></table></body>`,
			contains: []string{"- one\n- two", "| Flag | Use |", "| -g | global |"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			title, md := HTMLToMarkdown([]byte(tt.html), base)
			if tt.wantTitle != "" && title != tt.wantTitle {
				t.Errorf("title = %q, want %q", title, tt.wantTitle)
			}
			for _, want := range tt.contains {
				if !strings.Contains(md, want) {
					t.Errorf("markdown missing %q\n--- got ---\n%s", want, md)
				}
			}
			for _, unwanted := range tt.excludes {
				if strings.Contains(md, unwanted) {
					t.Errorf("markdown should not contain %q\n--- got ---\n%s", unwanted, md)
				}
			}
		})
	}
}

func TestHTTPFetcher(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, `<html><head><title>Docs</title></head><body><h2>Usage</h2><p>Run it.</p></body></html>`)
		case "/readme.md":
			w.Header().Set("Content-Type", "text/markdown")
			io.WriteString(w, "# Readme\n")
		case "/long":
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, strings.Repeat("a", 100))
		case "/image.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte{0x89, 'P', 'N', 'G'})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	f := NewHTTPFetcher()
	f.maxChars = 50

	t.Run("html becomes markdown", func(t *testing.T) {
		page, err := f.Fetch(context.Background(), srv.URL+"/page")
		if err != nil {
			t.Fatal(err)
		}
		if page.Title != "Docs" || page.Text != "## Usage\n\nRun it." {
			t.Fatalf("page = %+v", page)
		}
	})
	t.Run("markdown passes through", func(t *testing.T) {
		page, err := f.Fetch(context.Background(), srv.URL+"/readme.md")
		if err != nil || page.Text != "# Readme\n" {
			t.Fatalf("page = %+v, err = %v", page, err)
		}
	})
	t.Run("long pages are truncated", func(t *testing.T) {
		page, err := f.Fetch(context.Background(), srv.URL+"/long")
		if err != nil || !page.Truncated || len(page.Text) != 50 {
			t.Fatalf("page = %+v, err = %v", page, err)
		}
	})
	t.Run("binary content is rejected", func(t *testing.T) {
		if _, err := f.Fetch(context.Background(), srv.URL+"/image.png"); !errors.Is(err, ErrUnsupportedContent) {
			t.Fatalf("err = %v, want ErrUnsupportedContent", err)
		}
	})
	t.Run("http errors surface", func(t *testing.T) {
		if _, err := f.Fetch(context.Background(), srv.URL+"/missing"); err == nil || !strings.Contains(err.Error(), "404") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("non http schemes are refused", func(t *testing.T) {
		if _, err := f.Fetch(context.Background(), "file:///etc/passwd"); err == nil {
			t.Fatal("expected an error")
		}
	})
}
