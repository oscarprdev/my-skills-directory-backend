package safety

import (
	"bytes"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/oscarprdev/my-skills-directory-backend/internal/skills"
)

// segment is what every part of a published path looks like. It rejects every dotfile.
var segment = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

var (
	textExtensions = set(".md", ".txt", ".json", ".yaml", ".yml", ".toml", ".csv")
	bareFiles      = set("LICENSE", "NOTICE", "README", "CHANGELOG", "AUTHORS")
	// Names an agent or a package manager picks up and acts on, in lower case.
	reservedFiles = set("settings.json", "settings.local.json", "mcp.json", "lsp.json", "hooks.json",
		"plugin.json", "marketplace.json", "monitors.json", "package.json", "pyproject.toml",
		"claude.md", "claude.local.md", "agents.md")
	// node_modules is left out of archives, so it cannot be published either.
	reservedFolders = set("hooks", "monitors", "bin", "commands", "agents", "skills", "node_modules")
)

func set(values ...string) map[string]bool {
	m := make(map[string]bool, len(values))
	for _, v := range values {
		m[v] = true
	}
	return m
}

// StructureRule checks names, file types and the shape of the content.
type StructureRule struct{}

// Check implements Rule.
func (StructureRule) Check(p *Package) []Finding {
	var found collector
	if !skills.ValidNewName(p.Name) {
		found.block("name", "", 0, "The name must be kebab-case, at most 64 characters: rename it first.", p.Name)
	}
	folded := map[string]string{} // lower-cased path prefix -> the prefix as written
	for _, f := range p.Files {
		checkPath(&found, f.Path, folded)
		checkContent(&found, f)
	}
	return found.list
}

func checkPath(found *collector, file string, folded map[string]string) {
	parts := strings.Split(file, "/")
	last := len(parts) - 1
	for i, part := range parts {
		if !segment.MatchString(part) {
			found.block("path", file, 0, "Only letters, digits, dot, dash and underscore are allowed in names, and none may start with a dot or dash.", file)
		}
		prefix := strings.Join(parts[:i+1], "/")
		lower := strings.ToLower(prefix)
		if other, ok := folded[lower]; ok && other != prefix {
			found.block("path", file, 0, "Two paths differ only in upper and lower case.", other)
		}
		folded[lower] = prefix
		if i < last && reservedFolders[strings.ToLower(part)] {
			found.block("reserved-file", file, 0, "This folder name is reserved for things an agent runs or loads.", file)
		}
	}

	base := strings.ToLower(parts[last])
	if reservedFiles[base] || (base == "skill.md" && last > 0) {
		found.block("reserved-file", file, 0, "This file name configures an agent or a package manager.", file)
	}
	ext := strings.ToLower(path.Ext(base))
	if !textExtensions[ext] && !bareFiles[parts[last]] {
		found.block("file-type", file, 0, "Only text documents can be published: .md, .txt, .json, .yaml, .yml, .toml, .csv.", file)
	}
}

var bom = []byte("\xef\xbb\xbf")

func checkContent(found *collector, f File) {
	start := bytes.TrimLeftFunc(f.Data, func(r rune) bool { return unicode.IsSpace(r) || r == '\uFEFF' })
	if bytes.HasPrefix(start, []byte("#!")) {
		found.block("script", f.Path, 1, "The file is a script.", string(firstLine(start)))
	}
	if !utf8.Valid(f.Data) {
		found.block("binary", f.Path, 0, "The file is not UTF-8 text.", "")
		return
	}
	line := 1
	for _, r := range string(bytes.TrimPrefix(f.Data, bom)) {
		switch {
		case r == '\n':
			line++
		case r != '\t' && r != '\r' && unicode.IsControl(r):
			found.block("binary", f.Path, line, "The file holds control characters.", "")
		case (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) || (r >= 0xE0000 && r <= 0xE007F):
			found.block("hidden-text", f.Path, line, "Holds invisible characters that change or hide what is read.", "")
		}
	}
}

func firstLine(data []byte) []byte {
	line, _, _ := bytes.Cut(data, []byte("\n"))
	return line
}
