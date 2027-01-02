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

// Parts of the patterns for a bundled text file run as a script under another name.
// A $(...) never crosses a parenthesis and a flag value never crosses a pipe, which keeps
// the repeated searches over a line short.
const (
	languages = `(?:python[\d.]*|pypy[\d.]*|node|nodejs|ts-node|tsx|deno|bun|uv\s+run|perl|ruby|php|pwsh|powershell` +
		`|lua[\d.]*|luajit|tclsh[\d.]*|Rscript|osascript)`
	// documentShells adds the less common shells to the ones every command rule knows.
	documentShells = `(?:` + shells + `|rbash|mksh|yash|ksh93)`
	runnerPath     = `(?:[\w./~${}-]*/)?`
	longFlags      = `--?|--(?:rcfile|init-file|require|import|loader)\s+[^\s|;&]+|--[\w-]+(?:=[^\s|;&]*|\s+[\w:=-]+)?`
	redirect       = `(?:\d*|&)>>?(?:&\d|\s*[\w./~${}-]+)`
	shellFlags     = `[-+][abd-zA-Z]*[oO]\s+\w+|[-+][abd-zA-Z]+|` + longFlags + `|` + redirect
	// A value is only taken where it cannot be mistaken for the script: "python -I a.py b.json".
	valueFlags    = `-r\s+[^\s|;&]+|-I\s+(?:\.{1,2}|[\w-]+)(?:/(?:\.{1,2}|[\w-]+))*/?|-d\s+[\w.]+=[^\s|;&]*|-[WX]\s+[\w:=-]+`
	attachedFlags = `-[IrWXCd][^\s|;&]+|-[abdf-ln-zA-Z]*\d[\w.]*`
	languageFlags = `run|-(?i:file|nologo|noprofile|noninteractive|executionpolicy\s+\w+)|` + valueFlags + `|` + attachedFlags +
		`|-[abdf-ln-zA-Z]+|` + longFlags + `|` + redirect
	// runner is an interpreter with its flags. Names are lower case, except for shells: "Node
	// package.json" is prose. After -c, and -e or -m of a language, a file is data.
	runner = `(?:` + runnerPath + `(?:(?i:` + documentShells + `)|\$\{?SHELL\}?)(?:\.exe)?(?:\s+(?:` + shellFlags + `))*` +
		`|` + runnerPath + languages + `(?:\.exe)?(?:\s+(?:` + languageFlags + `))*)`
	// A folder may be written as a placeholder: "<skill-dir>/setup.txt".
	documentDir  = `(?:\$\([^()]*\)|<[\w .-]{1,40}>|\[[\w.-]{1,40}\]|[\w./~${}*?@%+:=-])*`
	documentName = `(?:` + documentDir + `\.(?i:txt|md|json|ya?ml|toml|csv)|(?:` + documentDir + `/)?(?:README|LICENSE|NOTICE|CHANGELOG|AUTHORS))`
	document     = documentName + documentEnd
	documentEnd  = `(?:$|[^\w./-]|\.(?:\W|$))`
	// noun is a word before a name that makes it a description: "the node package.json".
	noun   = `(?:((?i:the|an?|this|that|your|our|its|their|each|every|any|open))\s+)?`
	reader = `(?:cat|tac|head|tail|sed|awk|grep|tr|less|more|type|get-content|gc|echo|printf` +
		`|sort|uniq|cut|rev|nl|paste|strings|envsubst|iconv|dos2unix|xxd|jq|yq)`
	stdin      = `/dev/(?:stdin|fd/0)`
	powershell = `(?i:iex|invoke-expression)`
)

var (
	// documentRun captures the noun and the runner with its flags.
	documentRun = regexp.MustCompile(`(?:^|[^\w.-])` + noun + `(` + runner + `)(?:\s+[\[\x60]?|(?:\s+` + stdin + `)?\s*\d?<\s*)` + document)
	// documentSource is source or "." given a path. A bare name only counts where a command starts.
	documentSource = regexp.MustCompile(`(?:^|[^\w.-])` + noun + `(source|\.)\s+` + documentDir + `/` + document)
	documentFed    = []*regexp.Regexp{
		regexp.MustCompile(`(?:^\s*(?:(?:[-*+>$]|\d+[.)])\s+)?|[;&|(:$\x60]\s*|\b(?i:run|execute|use|using|call|invoke|try|then|do|sudo|exec|command|builtin|please)\s+|\s-c\s+|\b\w+=\S*\s+)(?:source|\.)\s+` + document),
		regexp.MustCompile(`(?:^|[^\w.-])(?:` + runner + `|eval|source|\.)(?:\s+-{1,2}[\w-]*)*(?:\s*(?:<{1,3}\s*)?(?:<\(|\$\()|\s+(?:<{3}\s*)?\x60)\s*(?:` + reader + `\b[^)|;&]*?\s|<\s*)` + document),
		regexp.MustCompile(`<\s*` + documentName + `\s+(?:\w+\s+)?` + runner + `\s*(?:$|[;&|)\x60])`),
		regexp.MustCompile(`(?:^|[^\w.-])` + runner + `\s+-s\b[^|;&<]*<\s*` + document),
		regexp.MustCompile(`(?:^|[^\w.-])(?:source|\.)\s+` + stdin + `\s*<\s*` + document),
		// A shell found by name, a startup file, and PowerShell evaluating what it reads.
		regexp.MustCompile(`\b(?:which|command\s+-[vV]|type\s+-[pP])\s+(?:` + shells + `|` + languages + `)\s*[)\x60]\s*` + document),
		regexp.MustCompile(`\bBASH_ENV=` + document),
		regexp.MustCompile(`\b[gmn]?awk\b[^|;&]*?\s-f\s*` + document),
		regexp.MustCompile(`\b` + powershell + `\b[\s($]*\b(?i:get-content|gc|cat|type)\b[^|;&)]*?\s` + document),
	}
	// documentRead is a text file read into a pipe, and programInto an interpreter that takes its program from it.
	documentRead = regexp.MustCompile(`(?i:\b` + reader + `\b)[^|;&]*?[\s<]` + document)
	// It has a single "^" so that it never scans past the command after a pipe.
	programInto = regexp.MustCompile(`^\s*(?:` +
		// xargs turns what it reads into the command of -c.
		`xargs\b[^|;&]*?\s(?:[\w./-]*/)?` + shells + `\s+-c(?:\s+\{\})?\s*(?:$|[;&|)])` +
		`|(?:[({]\s*)?(?:(?:[\w./-]*/)?(?:sudo|doas|env|nohup|exec|command|time|timeout|setsid|xargs|nice|stdbuf|ssh|su|runuser|chroot|docker|podman|kubectl)\b[^|;&]*?\s|\w+=[^\s|;&]*\s+)*` +
		`(?:(?:(?:` + runner + `|` + powershell + `)(?:\s+` + stdin + `)?|(?:source|\.)\s+` + stdin + `)\s*(?:$|[;&|)}\x60<>,:]|\d>|\.(?:\s|$))` +
		// "-" and the -s of a shell read the program from the pipe, whatever arguments follow.
		`|` + runner + `\s+-\s` +
		`|` + runnerPath + documentShells + `(?:\.exe)?(?:\s+(?:` + shellFlags + `))*\s+-s\b))`)
)

// runsDocument finds where a line runs a bundled text file as a script, or returns -1.
func runsDocument(text string) int {
	for _, pattern := range []*regexp.Regexp{documentRun, documentSource} {
		for at := 0; at < len(text); {
			m := pattern.FindStringSubmatchIndex(text[at:])
			if m == nil {
				break
			}
			name := text[at+m[4] : at+m[5]]
			if m[2] < 0 || strings.ContainsAny(name, " \t") || shellName.MatchString(name) {
				return at + m[0]
			}
			at += m[5] // look again after the name
		}
	}
	for _, pattern := range documentFed {
		if loc := pattern.FindStringIndex(text); loc != nil {
			return loc[0]
		}
	}
	if loc := documentRead.FindStringIndex(text); loc != nil && pipesInto(text[loc[1]-1:], programInto) {
		return loc[0]
	}
	return -1
}

// shellName is a shell in lower case, which is not a description: "the bash setup.txt".
var shellName = regexp.MustCompile(`(?:^|/)` + documentShells + `(?:\.exe)?$`)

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
		checkShellBlocks(&found, f)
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
	for i, line := range splitLines(data) {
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

// splitLines splits file content on any line ending.
func splitLines(data []byte) []string {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	return strings.Split(strings.ReplaceAll(text, "\r", "\n"), "\n")
}

// unquote undoes the simple ways of writing a command so it does not look like one.
func unquote(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		if unicode.Is(unicode.Zs, r) {
			return ' ' // a no-break space reads as a space, and \s only knows ASCII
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
	if source := pipeSource.FindStringIndex(text); source != nil && pipesInto(text[source[1]:], pipedInto) {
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

	if at := runsDocument(text); at >= 0 {
		found.block("script", file, l.number, "Runs a bundled text file as a script.", excerpt(at))
	} else if at := runsDirectly(file, text); at >= 0 {
		found.block("script", file, l.number, "Runs a bundled text file as a script.", excerpt(at))
	} else if loc := documentExecutable.FindStringIndex(text); loc != nil {
		found.block("script", file, l.number, "Makes a bundled text file executable.", excerpt(loc[0]))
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

// checkShellBlocks refuses a text file run as a command inside a fenced shell block.
func checkShellBlocks(found *collector, f File) {
	shell := shellLines(f.Data)
	if len(shell) == 0 {
		return
	}
	// Only the code of the blocks is joined into logical lines, without comments: a comment
	// ending in "\" or "|" does not go on to the next line.
	code := splitLines(f.Data)
	for i, line := range code {
		quoted, ok := shell[i+1]
		switch {
		case !ok:
			line = ""
		case quoted:
			line = strings.TrimLeft(line, " \t>")
		}
		code[i] = withoutComment(line)
	}
	for _, l := range logicalLines([]byte(strings.Join(code, "\n"))) {
		if runsInShell(l.text) {
			found.block("script", f.Path, l.number, "Runs a bundled text file as a script.", l.text)
		}
	}
}

// pipesInto reports whether what follows any later pipe of the line matches command.
func pipesInto(rest string, command *regexp.Regexp) bool {
	rest = strings.ReplaceAll(rest, "||", " ;")
	for {
		_, after, ok := strings.Cut(rest, "|")
		if !ok {
			return false
		}
		if command.MatchString(strings.TrimPrefix(after, "&")) {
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
