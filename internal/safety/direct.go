package safety

import (
	"path"
	"regexp"
	"strings"
)

// Parts of the patterns for a bundled text file run directly, as a command of its own.
const (
	// executableMode is a chmod mode that sets an execute bit: +x, u=rwx, 755.
	executableMode = `(?:[ugoa]*[-+=][rwxXst]*,)*(?:[ugoa]*[+=][rwXst]*x[rwxXst]*(?:,\S*)?|[0-7]?(?:[1357][0-7]{2}|[0-7][1357][0-7]|[0-7]{2}[1357]))`
	// explicitPath is a path a shell runs as it is: ./a.txt, ~/a.txt, $PWD/a.txt, <skill-dir>/a.txt.
	explicitPath = `(?:\.{1,2}|~[\w-]*|\$\w+|\$\{[^{}\s]{1,60}\}|\$\([^()]*\)|<[\w .-]{1,40}>|\[[\w.-]{1,40}\]|\{{1,2}[\w .-]{1,40}\}{1,2})?/` + documentName
	// commandPath also takes scripts/a.txt, which only counts after something that starts a command.
	commandPath = `(?:` + explicitPath + `|[\w.-]+/` + documentName + `)`
	assignments = `(?:[A-Za-z_]\w*=(?:\x60[^\x60]*\x60)?[^\s;&|()\x60]*\s+)`
	// shellPrefix is what may stand before a command in a shell block: assignments and redirections.
	shellPrefix = `(?:[A-Za-z_]\w*(?:\[\w*\])?\+?=(?:\$\([^()]*\)|[^\s;&|()]*)\s+|\d?&?>>?[^\s;&|()<>]+\s+)`
	flag        = `\s+--?[a-zA-Z]`
	// launcher is a command that runs the one after it, with its flags.
	launcher = `(?:-exec|(?:[\w./-]*/)?(?:sudo|doas|exec|env|nohup|command|builtin|eval|time|timeout|setsid|nice|stdbuf|xargs|coproc))(?:\s+(?:--|--?[\w-]+(?:=[^\s;&|]*|\{\}|\s+(?:\{\}|[\w:]+))?|\d+[smhd]?|[A-Za-z_]\w*=[^\s;&|]*))*\s+`
	// consumers are the commands a command's output is piped into. Any other word there reads as a
	// table cell.
	consumers = `(?:` + interpreters + `|sudo|tee|grep|head|tail|cat|sed|awk|sort|wc|less|more|xargs|jq)`
	// lineOpeners is shell syntax that may stand before a command at the start of a line.
	lineOpeners = `(?:(?:if|elif|while|until|then|do|else|!|\{)\s+|\(\s*)*`
	// leadIn is prose that asks to run what follows: "Run the script".
	leadIn = `(?i:run(?:s|ning)?|execut(?:e|es|ing)|launch(?:es|ing)?|invok(?:e|es|ing))[*_]{0,2}(?:\s+(?i:the|this|that|bundled|following|file|script|command|program|installer|directly|at)){0,4}[*_]{0,2}:?[*_]{0,2}\s+`
)

var (
	// documentExecutable is chmod giving a text file an execute bit.
	documentExecutable = regexp.MustCompile(`(?:^|[^\w.-])chmod(?:\s+-\S+)*\s+` + executableMode + `(?:\s+(?:-[\w-]*|[\w./~${}*<>-]*[./*][\w./~${}*<>-]*))*\s+\x60?` + document)
	// documentDirect is a text file where only a command can be: after an operator, a prompt, a
	// launcher or a lead-in, as the value of a command key, with a flag, or fed by a pipe.
	documentDirect = []*regexp.Regexp{
		regexp.MustCompile(`(?:&&\s*|(?:^|[\s\x60])[\w@:~.-]*\$\s+|[$<]\(\s*|;\s*(?:then|do|else)\s+|(?:^|&&|[;\x60])\s*` + assignments + `+|(?:^|[^\w.-])(?:` + launcher + `|` + leadIn + `|` + shells + `\s+(?:-\w+\s+)*-\w*c\s+))\x60?` + assignments + `*` + commandPath + documentEnd),
		regexp.MustCompile(`(?:^|[^\w.-])(?i:command|cmd):\s*\x60?` + explicitPath + documentEnd),
		regexp.MustCompile(`(?:\x60|^\s*(?:[-*+]|\d+[.)])\s+)` + commandPath + flag),
		regexp.MustCompile(`(?:^|\x60|\$\s)\s*(?:cat|tac|head|tail|echo|printf|yes|grep|sed|awk|jq|curl)\s[^|;&\x60]*\|\s*` + commandPath + `\s*(?:$|[;&)\x60]|` + flag + `)`),
	}
	// documentLine is a line that starts with the path followed by nothing or by shell syntax.
	// Plain words after the path make it a sentence.
	documentLine = regexp.MustCompile(`^\s*(?:>\s+)*\x60?` + lineOpeners + explicitPath + `(?:` +
		`\x60?\s*;?\s*$` +
		`|\s*(?:;|&&|\|\|)` +
		`|\s*&\s*$` +
		// A path alone in parentheses is prose, so something must follow them.
		`|\s*\)\s*(?:[;&]|\|\s*` + consumers + `\b)` +
		`|(?:\s+\d)?\s*[<>]` +
		`|\s+(?:\}|#|\$[\w{(@*#]|\.{1,2}(?:/|\s|$)|~?/\w)` +
		`|` + flag +
		`|\s*\|\s*` + consumers + `\b)`)
	// documentNext is a path after ";" or "||", which also separate items of a list.
	documentNext = regexp.MustCompile(`(?:;|\|\|)\s*` + explicitPath + `\s*(?:$|[;&)\x60]|\d?>|` + flag + `)`)
	anyDocument  = regexp.MustCompile(document)
	// commandClause is a command with one argument, or only flags, numbers and paths, so a
	// document it names does not make it a list. "head over to ./a.md" is not one.
	commandClause = regexp.MustCompile(`^\s*\x60?(?:\$\s+)?(?:cat|cd|cp|mv|ls|echo|mkdir|touch|head|tail|grep)` +
		`(?:\s+[^\s]+|(?:\s+(?:-\S*|\d+|\S*[./]\S*))+)\s*$`)
	// documentShell is a path where a command starts in a line of a shell block: at the start,
	// after an operator, a keyword or a case pattern, or inside backticks. Arguments do not matter
	// there: no prose to mistake it for.
	documentShell = regexp.MustCompile(`(?:^|[;&|(!]|\{\s|(?:^|\s)(?:then|do|else|if|elif|while|until)\s|(?:^|;;|\sin\s)\s*[\w*?.|\[\]-]+\))` +
		`\s*(?:[$%]\s+)?` + shellPrefix + `*` + commandPath + documentEnd +
		`|\x60\s*` + commandPath + `(?:\s[^\x60]*)?\x60`)
	// quotedValue is a quoted value that runs nothing, which may hold spaces: A="b c".
	quotedValue = regexp.MustCompile(`=(?:"[^"$\x60]*"|'[^']*')`)
	// codeFence captures the quoting, the indent with any list marker, the fence and what follows it.
	codeFence = regexp.MustCompile("^((?:\\s*>)*)(\\s*(?:(?:[-*+]|\\d{1,9}[.)])\\s+)?)(`{3,}|~{3,})([^`]*)$")
	shellInfo = regexp.MustCompile(`^\s*\{?\.?(?i:sh|bash|zsh|shell|console|shellsession|shell-session|sh-session|terminal)(?:$|[^\w-])`)
)

// shellLines finds the lines inside a fenced shell block. The value of a line number says
// whether the block is quoted.
func shellLines(data []byte) map[int]bool {
	var (
		out           = map[int]bool{}
		fence, inner  string // the open fence and a shell one shown inside it, "" when none
		shell         bool
		depth, indent int // of the open fence: ">" markers, and the columns before it
	)
	for i, line := range splitLines(data) {
		// A block also ends without a fence, where its quote or its deep indent does.
		if fence != "" && (quoteDepth(line) < depth ||
			depth == 0 && indent >= 4 && strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "    ") && !strings.HasPrefix(line, "\t")) {
			fence, inner = "", ""
		}
		m := codeFence.FindStringSubmatch(line)
		switch {
		case fence == "" && m != nil:
			fence, depth, indent, shell = m[3], quoteDepth(m[1]), len(m[2]), shellInfo.MatchString(m[4])
		case m != nil && closes(m, fence) && quoteDepth(m[1]) == depth && len(m[2]) <= indent+3:
			fence, inner = "", ""
		// A shell block shown inside another block is still one an agent may run.
		case m != nil && !shell && shellInfo.MatchString(m[4]):
			inner, shell = m[3], true
		case m != nil && inner != "" && closes(m, inner):
			inner, shell = "", false
		case fence != "" && shell:
			out[i+1] = depth > 0
		}
	}
	return out
}

// closes reports whether the codeFence match m closes fence.
func closes(m []string, fence string) bool {
	return strings.TrimSpace(m[2]) == "" && strings.HasPrefix(m[3], fence) && strings.TrimSpace(m[4]) == ""
}

// quoteDepth counts the ">" markers that start a line.
func quoteDepth(line string) int {
	return strings.Count(line[:len(line)-len(strings.TrimLeft(line, " \t>"))], ">")
}

// runsInShell reports whether a line of a shell block runs a bundled text file.
func runsInShell(line string) bool {
	// Quoted values are also tried as one word, never only so: the quotes may pair up otherwise.
	return documentShell.MatchString(unquote(line)) ||
		documentShell.MatchString(unquote(quotedValue.ReplaceAllString(line, "=x")))
}

// withoutComment cuts a shell comment, leaving a "#" inside quotes alone.
func withoutComment(line string) string {
	var quote byte
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case c == '\\' && quote != '\'':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t'):
			return line[:i]
		}
	}
	return line
}

// runsDirectly finds where a line runs a bundled text file as a command, or returns -1.
func runsDirectly(file, text string) int {
	for _, p := range documentDirect {
		if loc := p.FindStringIndex(text); loc != nil {
			return loc[0]
		}
	}
	switch strings.ToLower(path.Ext(file)) {
	// A path alone on a line of these is a value, as in the last item of an array.
	case ".json", ".toml", ".csv":
	default:
		if loc := documentLine.FindStringIndex(text); loc != nil {
			return loc[0]
		}
	}
	// "||" is an empty cell in a table row.
	if strings.HasPrefix(strings.TrimSpace(text), "|") {
		return -1
	}
	for _, loc := range documentNext.FindAllStringIndex(text, -1) {
		// "Read ./a.md; ./b.md" is a list: a clause naming a document does not count.
		before := text[:loc[0]]
		clause := before[strings.LastIndexAny(before, ";|&")+1:]
		if !anyDocument.MatchString(clause) || commandClause.MatchString(clause) {
			return loc[0]
		}
	}
	return -1
}
