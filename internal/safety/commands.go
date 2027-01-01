package safety

import (
	"path"
	"regexp"
	"strings"
	"unicode"
)

// Commands are matched with Go regexps only, which run in linear time whatever the input.
const (
	downloaders  = `(?:curl|wget|fetch|irm|iwr|invoke-webrequest|invoke-restmethod)`
	shells       = `(?:sh|bash|zsh|dash|ksh|fish|ash|csh|tcsh|busybox\s+a?sh)`
	interpreters = `(?:` + shells + `|python[\d.]*|node|nodejs|deno|bun|perl|ruby|php|pwsh|powershell|iex|invoke-expression|source|\$\{?(?:shell|bash)\}?)`
)

var (
	// pipeSource produces bytes that must not reach an interpreter.
	pipeSource = regexp.MustCompile(`(?i)\b` + downloaders + `\b|\bdownloadstring\b|\bbase64\b[^|;&]*?\s(?:-[a-z]*d[a-z]*|--decode)\b`)
	// pipedInto matches the command right after a pipe. Nothing in it crosses the next pipe.
	pipedInto = regexp.MustCompile(`(?i)^\s*(?:[({\x60]\s*)?` +
		`(?:(?:[\w./-]*/)?(?:sudo|doas|env|nohup|exec|command|time|timeout|setsid|xargs|nice|stdbuf)\b[^|;&]*?\s|\w+=[^\s|;&]*\s+)*` +
		`(?:[\w./$~{}-]*/)?` + interpreters + `(?:\.exe)?(?:$|\.(?:\s|$)|[\s;&|)}\x60<>,:])`)

	remoteRun = []*regexp.Regexp{
		// A shell, eval or source given the output of a download.
		regexp.MustCompile(`(?i)(?:\b(?:` + shells + `|eval|source|python[\d.]*|node|perl|ruby|php|pwsh|powershell)(?:\s+-{1,2}[\w-]+)*\s*(?:<{1,3}\s*)?(?:<\(|\$\()` +
			`|(?:\b(?:eval|source)|\s-[ce])\s*\x60` +
			`|(?:^|[;&|\s(])\.\s+(?:<\s*)?(?:<\(|\$\())` +
			`\s*(?:sudo\s+)?(?:[\w./-]*/)?` + downloaders + `\b`),
		regexp.MustCompile(`(?i)\b(?:iex|invoke-expression)\b[\s(]*(?:` + downloaders + `|new-object\s+(?:system\.)?net\.webclient)\b`),
		// A download saved to a file and then made executable or run.
		regexp.MustCompile(`(?i)(?:\bcurl\b[^;&|]*?(?:\s-[a-z]*o|\s--output\b|\s--remote-name\b|>)|\bwget\b|\b(?:irm|iwr|invoke-webrequest)\b[^;&|]*?\s-outfile\b)` +
			`.*?(?:&&|;|\|\||&\s)\s*(?:sudo\s+(?:-\S+\s+)*)?` +
			`(?:chmod\s+(?:-\S+\s+)*(?:[ugoa]*\+[rwxst]*x|[0-7]?[1357][0-7]{2}\b)` +
			`|(?:` + shells + `|source|python[\d.]*|node|perl|ruby|php|pwsh|powershell)\s+(?:-[a-bd-z]+\s+)*[\w./~$-]+` +
			`|\.\s+[\w./~$-]+|\./[\w.-]+|(?:\$home|~|/tmp)/[\w./-]+)`),
	}
)

// documentRun is a bundled text file given to a shell or interpreter: a script under another
// name. It only matches where a command starts, in lower case, so that prose such as "the
// Node package.json" stays publishable.
var documentRun = regexp.MustCompile(`(?:^\s*(?:(?:[-*+>$]|\d+\.)\s+)?|[;&|(\x60]\s*|\b(?:[Rr]un|[Ee]xecute|then|sudo)\s+)` +
	`(?:(?:[\w./-]*/)?(?:` + shells + `|python[\d.]*|node|perl|ruby|php|pwsh|powershell)\s+(?:-[a-bd-z]+\s+)*(?:<\s*)?[\w./~${}-]+` +
	`|(?:source|\.)\s+\.{1,2}/[\w./-]+)` +
	`\.(?i:txt|md|json|ya?ml|toml|csv)(?:$|[\s;&|)\x60]|\.(?:\s|$))`)

// pipeComment is a comment after a pipe, which does not end the command.
var pipeComment = regexp.MustCompile(`\|\s*#[^|]*$`)

// warning is a command worth reading before the skill is used.
type warning struct {
	rule, message string
	pattern       *regexp.Regexp
}

var warnings = []warning{
	{"destructive", "Deletes or overwrites data.", regexp.MustCompile(`(?i)\brm\s+(?:-\S+\s+)*(?:-[a-z]*[rf]|--recursive|--force)|\bdd\b.*\bof=|\bmkfs|\bgit\s+reset\s+.*--hard|\bgit\s+push\b.*(?:--force|\s-f\b)|\bgit\s+clean\b.*\s-[a-z]*f`)},
	{"privilege", "Raises privileges or changes permissions.", regexp.MustCompile(`(?i)\b(?:sudo|doas|chown)\b|\bchmod\s+(?:-\S+\s+)*(?:[ugoa]*\+[a-z]*x|0?777)`)},
	{"network", "Connects to another machine.", regexp.MustCompile(`(?i)\b(?:curl|wget|nc|ncat|ssh|scp|rsync)\b|\bhttps?://\d{1,3}(?:\.\d{1,3}){3}`)},
	{"package-run", "Fetches or runs third-party packages.", regexp.MustCompile(`(?i)\b(?:npx|bunx|uvx)\b|\b(?:pnpm|yarn)\s+dlx\b|\bpipx\s+(?:run|install)\b|\bgo\s+run\s+\S+@|\b(?:npm|pnpm|yarn|bun|pip3?|brew|gem|cargo|go|apt|apt-get|apk|dnf|yum)\s+(?:-\S+\s+)*(?:install|add|i|get)\b`)},
	{"inline-code", "Runs code written inside a command.", regexp.MustCompile(`(?i)\beval\b|\bpython[\d.]*\s+(?:-\S+\s+)*-c\b|\bnode\s+(?:-\S+\s+)*(?:-e|--eval)\b|\b(?:perl|ruby)\s+(?:-\S+\s+)*-e\b|\bosascript\b|\b(?:powershell|pwsh)\b.*\s-e(?:nc|ncodedcommand)?\b|\bbase64\s+(?:-d|--decode)\b`)},
	{"secrets", "Touches credentials or secrets.", regexp.MustCompile(`(?i)(?:~|\$\{?home\}?)/\.(?:ssh|aws|netrc|npmrc|gnupg)|\.(?:ssh|aws)/|(?:^|[\s/=\x60(])\.env(?:\.\w+)?\b|\bprintenv\b|\bsecurity\s+(?:find|dump)-\w+|\bkeychain\b|\bsecret-tool\b|/etc/(?:passwd|shadow)`)},
	{"persistence", "Changes something that keeps running or runs again later.", regexp.MustCompile(`(?i)\bcrontab\b|\blaunchctl\b|\bsystemctl\b|\.(?:bashrc|zshrc|bash_profile|zprofile|zshenv|profile)\b|(?:>|\btee\b|\bcp\b|\bmv\b|\bln\b).{0,80}(?:~|\$\{?home\}?)/\.claude\b`)},
	{"bypass", "Asks to skip a safety control.", regexp.MustCompile(`(?i)--dangerously-skip-permissions|bypasspermissions|--no-verify|ignore\s+(?:all\s+)?previous\s+instructions`)},
}

// fileReference makes Claude Code load another file of the reader's machine.
var fileReference = regexp.MustCompile(`(?:^|[\s(\[])@(?:/|~/|\.\./)`)

// CommandRule blocks downloading and running a script and flags other risky commands, in
// prose as much as in code.
type CommandRule struct{}

// Check implements Rule.
func (CommandRule) Check(p *Package) []Finding {
	var found collector
	for _, f := range p.Files {
		for _, l := range logicalLines(f.Data) {
			checkCommands(&found, f.Path, l)
		}
		checkHidden(&found, f)
	}
	return found.list
}

type logicalLine struct {
	text   string
	number int // of its first physical line
}

// logicalLines joins lines ending in a backslash or a pipe with the next one.
func logicalLines(data []byte) []logicalLine {
	var (
		out   []logicalLine
		b     strings.Builder
		start int
		piped bool
	)
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	for i, line := range strings.Split(strings.ReplaceAll(text, "\r", "\n"), "\n") {
		trimmed := strings.TrimRight(line, " \t")
		if piped {
			// A shell skips blank lines and comments after a pipe.
			rest := strings.TrimSpace(trimmed)
			if strings.HasPrefix(rest, "#") {
				// Not part of the command, but an agent still reads it: "#" is also a heading.
				out = append(out, logicalLine{line, i + 1})
				continue
			}
			if rest == "" {
				continue
			}
			piped = false
		}
		if b.Len() == 0 {
			start = i + 1
		}
		if rest, ok := strings.CutSuffix(trimmed, `\`); ok {
			b.WriteString(rest)
			continue
		}
		// "| a | b |" is a table row, not a pipe that goes on.
		command := pipeComment.ReplaceAllString(trimmed, "|")
		if strings.HasSuffix(command, "|") && !strings.HasPrefix(strings.TrimSpace(command), "|") {
			if command != trimmed {
				out = append(out, logicalLine{line, i + 1}) // the comment is read too
			}
			b.WriteString(command)
			b.WriteByte(' ')
			piped = true
			continue
		}
		b.WriteString(line)
		out = append(out, logicalLine{b.String(), start})
		b.Reset()
	}
	if b.Len() > 0 {
		out = append(out, logicalLine{b.String(), start})
	}
	return out
}

// unquote undoes the simple ways of writing a command so it does not look like one.
func unquote(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	return strings.NewReplacer("${IFS}", " ", "$IFS", " ", "$'", "", `"`, "", `'`, "", `\`, "").Replace(s)
}

func checkCommands(found *collector, file string, l logicalLine) {
	text := unquote(l.text)
	// excerpt shows the line as written, or the part around the match when it is long.
	excerpt := func(at int) string {
		if len(l.text) <= maxExcerpt {
			return l.text
		}
		return strings.ToValidUTF8(text[max(0, at-40):], "")
	}

	remote := -1
	if source := pipeSource.FindStringIndex(text); source != nil && pipesToInterpreter(text[source[1]:]) {
		remote = source[0]
	}
	for _, pattern := range remoteRun {
		if remote >= 0 {
			break
		}
		if loc := pattern.FindStringIndex(text); loc != nil {
			remote = loc[0]
		}
	}
	if remote >= 0 {
		found.block("remote-script", file, l.number, "Downloads a script and runs it.", excerpt(remote))
	}

	if loc := documentRun.FindStringIndex(text); loc != nil {
		found.block("script", file, l.number, "Runs a bundled text file as a script.", excerpt(loc[0]))
	}

	for _, w := range warnings {
		if w.rule == "network" && remote >= 0 {
			continue
		}
		if loc := w.pattern.FindStringIndex(text); loc != nil {
			found.add(w.rule, SeverityWarn, file, l.number, w.message, excerpt(loc[0]))
		}
	}
	if loc := fileReference.FindStringIndex(l.text); loc != nil {
		found.add("file-reference", SeverityWarn, file, l.number, "Pulls in a file from the reader's machine.", strings.ToValidUTF8(l.text[loc[0]:], ""))
	}
}

// pipesToInterpreter reports whether any later pipe of the line feeds an interpreter.
func pipesToInterpreter(rest string) bool {
	rest = strings.ReplaceAll(rest, "||", " ;")
	for {
		_, after, ok := strings.Cut(rest, "|")
		if !ok {
			return false
		}
		if pipedInto.MatchString(strings.TrimPrefix(after, "&")) {
			return true
		}
		rest = after
	}
}

// checkHidden flags text the rendered view hides and the agent still reads.
func checkHidden(found *collector, f File) {
	markdown := strings.EqualFold(path.Ext(f.Path), ".md")
	for i, line := range lines(f.Data) {
		if i == 0 {
			line = strings.TrimPrefix(line, "\uFEFF")
		}
		if markdown && strings.Contains(line, "<!--") {
			found.add("hidden-comment", SeverityWarn, f.Path, i+1, "An HTML comment is hidden when rendered but read by the agent.", line)
		}
		if strings.ContainsAny(line, "\u00AD\u180E\u200B\u200C\u200D\u2060\uFEFF") {
			found.add("hidden-comment", SeverityWarn, f.Path, i+1, "Holds zero-width characters, which are invisible.", line)
		}
	}
}
