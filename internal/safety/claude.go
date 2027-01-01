package safety

import (
	"bytes"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const maxDescription = 1024

// frontmatterKeys is an allowlist: a field Claude Code adds later stays blocked until someone
// has looked at what it can do.
var frontmatterKeys = set("name", "description", "license", "compatibility", "metadata", "version",
	"author", "tags", "when_to_use", "argument-hint", "arguments", "paths", "effort",
	"disable-model-invocation", "user-invocable", "disallowed-tools")

var (
	topKey = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_-]*):(\s|$)`)
	// substitution is replaced before the skill is read, possibly by nothing.
	substitution = regexp.MustCompile(`\$(?:\{[^}]*\}|[A-Za-z0-9_-]+(?:\[[^\]]*\])?)`)
	commandFence = regexp.MustCompile("(?:`{3,}|~{3,})[\\s\\p{Z}\\p{Cf}]*!")
)

// ClaudeRule blocks what makes Claude Code run something by itself when it reads a skill:
// frontmatter that grants powers or registers hooks, and dynamic command injection.
type ClaudeRule struct{}

// Check implements Rule.
func (ClaudeRule) Check(p *Package) []Finding {
	var found collector
	hasSkillFile := false
	for _, f := range p.Files {
		if f.Path == "SKILL.md" {
			hasSkillFile = true
			checkFrontmatter(&found, p.Name, f)
		}
		checkDynamic(&found, f)
	}
	if !hasSkillFile {
		found.block("frontmatter", "", 0, "The skill needs a SKILL.md at its root.", "")
	}
	return found.list
}

func checkFrontmatter(found *collector, name string, f File) {
	block := func(line int, message, excerpt string) {
		found.block("frontmatter", f.Path, line, message, excerpt)
	}
	if bytes.HasPrefix(f.Data, bom) {
		block(1, "SKILL.md must not start with a byte order mark.", "")
		return
	}
	all := lines(f.Data)
	end := 0
	for i := 1; i < len(all); i++ {
		if all[i] == "---" {
			end = i
			break
		}
	}
	if all[0] != "---" || end == 0 {
		block(1, "SKILL.md must start with a frontmatter block between two --- lines.", all[0])
		return
	}

	// Other YAML readers must not see keys this one does not, so the header is kept plain:
	// no unusual line breaks, no document markers, and only known keys at the left margin.
	plain := true
	for i := 1; i < end; i++ {
		line, number := all[i], i+1
		reject := func(message string) {
			plain = false
			block(number, message, line)
		}
		switch {
		case strings.ContainsAny(line, "\r\u0085\u2028\u2029"):
			reject("The frontmatter holds an unusual line break.")
		case strings.HasPrefix(line, "---"), strings.HasPrefix(line, "..."):
			reject("The frontmatter holds a YAML document marker.")
		case strings.TrimSpace(line) == "", line == "-":
		case strings.HasPrefix(line, " "), strings.HasPrefix(line, "\t"),
			strings.HasPrefix(line, "#"), strings.HasPrefix(line, "- "):
		default:
			match := topKey.FindStringSubmatch(line)
			switch {
			case match == nil:
				reject("Frontmatter lines must be plain \"key: value\" entries.")
			case !frontmatterKeys[match[1]]:
				reject("Frontmatter key not allowed: " + clean(match[1]) + ".")
			}
		}
	}

	decoder := yaml.NewDecoder(strings.NewReader(strings.Join(all[1:end], "\n")))
	var header map[string]any
	if err := decoder.Decode(&header); err != nil || header == nil {
		block(1, "The frontmatter is not a YAML mapping.", "")
		return
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		block(1, "The frontmatter holds more than one YAML document.", "")
		return
	}
	if plain {
		for key := range header {
			if !frontmatterKeys[key] {
				block(1, "Frontmatter key not allowed: "+clean(key)+".", key)
			}
		}
	}
	if declared, ok := header["name"].(string); !ok || declared != name {
		block(1, "The frontmatter name must be the skill's name.", "")
	}
	description, ok := header["description"].(string)
	if n := utf8.RuneCountInString(strings.TrimSpace(description)); !ok || n == 0 || n > maxDescription {
		block(1, "The frontmatter needs a description of 1 to 1024 characters.", "")
	}
}

// checkDynamic blocks the two forms of command injection, in every file and inside code
// fences too: !`command` and a fence opened with "!".
func checkDynamic(found *collector, f File) {
	const message = "Claude Code would run this command by itself when it reads the skill."
	for i, line := range lines(f.Data) {
		// A placeholder may be replaced by nothing, also between "!" and the backtick or
		// between a fence and "!", so the line is read without them too.
		for _, text := range []string{line, substitution.ReplaceAllString(line, "")} {
			if excerpt, ok := dynamicCommand(text); ok {
				found.block("dynamic-command", f.Path, i+1, message, excerpt)
				break
			}
		}
	}
}

// dynamicCommand finds a command injection in one line and returns the part to show.
func dynamicCommand(line string) (string, bool) {
	if commandFence.MatchString(line) {
		return line, true
	}
	var substituted map[int]bool // offsets where a substitution ends, built when needed
	for at := 0; ; {
		next := strings.Index(line[at:], "!`")
		if next < 0 {
			return "", false
		}
		at += next
		// Claude Code only sees it at the start of a line or after whitespace. Anything that
		// is not printable ASCII is treated as whitespace.
		runs := at == 0 || line[at-1] < 0x21 || line[at-1] > 0x7E
		if !runs {
			if substituted == nil {
				substituted = map[int]bool{}
				for _, loc := range substitution.FindAllStringIndex(line, -1) {
					substituted[loc[1]] = true
				}
			}
			runs = substituted[at]
		}
		if runs {
			return line[at:], true
		}
		at += len("!`")
	}
}
