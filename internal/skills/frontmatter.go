package skills

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// Frontmatter is the YAML header of a SKILL.md file.
type Frontmatter struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
}

// ErrUnterminatedFrontmatter means a SKILL.md opens a --- block but never closes it.
var ErrUnterminatedFrontmatter = errors.New("frontmatter is not terminated")

// ParseSkillMD splits a SKILL.md into its frontmatter and markdown body.
// A file without frontmatter is valid: it returns an empty Frontmatter and the whole body.
func ParseSkillMD(data []byte) (Frontmatter, string, error) {
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))

	if !bytes.HasPrefix(data, []byte("---\n")) {
		return Frontmatter{}, string(data), nil
	}
	rest := data[len("---\n"):]

	var header, body []byte
	if bytes.HasPrefix(rest, []byte("---\n")) || bytes.Equal(rest, []byte("---")) {
		header, body = nil, bytes.TrimPrefix(bytes.TrimPrefix(rest, []byte("---")), []byte("\n"))
	} else {
		end := bytes.Index(rest, []byte("\n---\n"))
		switch {
		case end >= 0:
			header, body = rest[:end], rest[end+len("\n---\n"):]
		case bytes.HasSuffix(rest, []byte("\n---")):
			header, body = rest[:len(rest)-len("\n---")], nil
		default:
			return Frontmatter{}, "", ErrUnterminatedFrontmatter
		}
	}

	var fm Frontmatter
	if err := yaml.Unmarshal(header, &fm); err != nil {
		return Frontmatter{}, "", fmt.Errorf("parse frontmatter: %w", err)
	}
	fm.Name = strings.TrimSpace(fm.Name)
	fm.Description = strings.TrimSpace(fm.Description)
	return fm, string(body), nil
}
