package webfetch

import (
	"bytes"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// skippedTags never carry documentation content.
var skippedTags = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Noscript: true, atom.Svg: true, atom.Nav: true,
	atom.Footer: true, atom.Aside: true, atom.Form: true, atom.Button: true, atom.Iframe: true,
	atom.Template: true, atom.Head: true,
}

var blockTags = map[atom.Atom]bool{
	atom.P: true, atom.Div: true, atom.Section: true, atom.Article: true, atom.Main: true,
	atom.Ul: true, atom.Ol: true, atom.Table: true, atom.Blockquote: true, atom.Dl: true,
	atom.Dt: true, atom.Dd: true, atom.Header: true, atom.Figure: true, atom.Details: true,
}

var (
	spaceRun   = regexp.MustCompile(`[ \t\r\n\f]+`)
	blankLines = regexp.MustCompile(`\n[ \t]*\n(?:[ \t]*\n)+`)
	trailingWS = regexp.MustCompile(`[ \t]+\n`)
)

// HTMLToMarkdown extracts the main content of a page as Markdown, resolving links against base.
func HTMLToMarkdown(src []byte, base *url.URL) (title, markdown string) {
	doc, err := html.Parse(bytes.NewReader(src))
	if err != nil {
		return "", string(src)
	}
	if t := find(doc, atom.Title); t != nil {
		title = strings.TrimSpace(spaceRun.ReplaceAllString(textContent(t), " "))
	}

	root := find(doc, atom.Main)
	if root == nil {
		root = find(doc, atom.Article)
	}
	if root == nil {
		root = find(doc, atom.Body)
	}
	if root == nil {
		root = doc
	}

	c := &converter{base: base}
	c.walk(root)
	out := trailingWS.ReplaceAllString(c.b.String(), "\n")
	out = blankLines.ReplaceAllString(out, "\n\n")
	return title, strings.TrimSpace(out)
}

type converter struct {
	b         strings.Builder
	base      *url.URL
	listDepth int
}

func (c *converter) block() {
	s := c.b.String()
	if s == "" || strings.HasSuffix(s, "\n\n") {
		return
	}
	if strings.HasSuffix(s, "\n") {
		c.b.WriteString("\n")
		return
	}
	c.b.WriteString("\n\n")
}

func (c *converter) newline() {
	if s := c.b.String(); s != "" && !strings.HasSuffix(s, "\n") {
		c.b.WriteString("\n")
	}
}

func (c *converter) walk(n *html.Node) {
	switch n.Type {
	case html.TextNode:
		text := spaceRun.ReplaceAllString(n.Data, " ")
		if strings.HasSuffix(c.b.String(), "\n") || c.b.Len() == 0 {
			text = strings.TrimLeft(text, " ")
		}
		c.b.WriteString(text)
		return
	case html.ElementNode:
		if skippedTags[n.DataAtom] {
			return
		}
	case html.CommentNode:
		return
	}

	switch n.DataAtom {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		level := int(n.Data[1] - '0')
		c.block()
		c.b.WriteString(strings.Repeat("#", level) + " " + strings.TrimSpace(spaceRun.ReplaceAllString(textContent(n), " ")))
		c.block()
		return
	case atom.Pre:
		c.block()
		lang := codeLanguage(n)
		c.b.WriteString("```" + lang + "\n" + strings.TrimRight(textContent(n), "\n") + "\n```")
		c.block()
		return
	case atom.Code:
		c.b.WriteString("`" + textContent(n) + "`")
		return
	case atom.A:
		text := strings.TrimSpace(spaceRun.ReplaceAllString(textContent(n), " "))
		href := c.resolve(attr(n, "href"))
		if text == "" {
			return
		}
		if href == "" || strings.HasPrefix(href, "javascript:") {
			c.b.WriteString(text)
			return
		}
		c.b.WriteString("[" + text + "](" + href + ")")
		return
	case atom.Br:
		c.b.WriteString("\n")
		return
	case atom.Hr:
		c.block()
		c.b.WriteString("---")
		c.block()
		return
	case atom.Img:
		if alt := strings.TrimSpace(attr(n, "alt")); alt != "" {
			c.b.WriteString("[image: " + alt + "]")
		}
		return
	case atom.Strong, atom.B:
		c.b.WriteString("**")
		c.children(n)
		c.b.WriteString("**")
		return
	case atom.Em, atom.I:
		c.b.WriteString("_")
		c.children(n)
		c.b.WriteString("_")
		return
	case atom.Li:
		c.newline()
		c.b.WriteString(strings.Repeat("  ", max(c.listDepth-1, 0)) + "- ")
		c.children(n)
		c.newline()
		return
	case atom.Ul, atom.Ol:
		c.listDepth++
		c.block()
		c.children(n)
		c.listDepth--
		c.block()
		return
	case atom.Tr:
		c.newline()
		c.b.WriteString("|")
		c.children(n)
		c.newline()
		return
	case atom.Td, atom.Th:
		c.b.WriteString(" " + strings.TrimSpace(spaceRun.ReplaceAllString(textContent(n), " ")) + " |")
		return
	}

	if blockTags[n.DataAtom] {
		c.block()
		c.children(n)
		c.block()
		return
	}
	c.children(n)
}

func (c *converter) children(n *html.Node) {
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		c.walk(child)
	}
}

func (c *converter) resolve(href string) string {
	href = strings.TrimSpace(href)
	if href == "" || strings.HasPrefix(href, "#") || c.base == nil {
		return href
	}
	u, err := c.base.Parse(href)
	if err != nil {
		return href
	}
	return u.String()
}

func find(n *html.Node, a atom.Atom) *html.Node {
	if n.Type == html.ElementNode && n.DataAtom == a {
		return n
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if found := find(child, a); found != nil {
			return found
		}
	}
	return nil
}

func textContent(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var b strings.Builder
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.ElementNode && (child.DataAtom == atom.Script || child.DataAtom == atom.Style) {
			continue
		}
		b.WriteString(textContent(child))
	}
	return b.String()
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// codeLanguage reads a "language-xxx" class from a <pre> or its <code> child.
func codeLanguage(pre *html.Node) string {
	nodes := []*html.Node{pre}
	if code := find(pre, atom.Code); code != nil {
		nodes = append(nodes, code)
	}
	for _, n := range nodes {
		for _, class := range strings.Fields(attr(n, "class")) {
			if lang, ok := strings.CutPrefix(class, "language-"); ok {
				return lang
			}
		}
	}
	return ""
}
