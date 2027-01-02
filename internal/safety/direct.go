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
	assignments = `(?:[A-Za-z_]\w*=[^\s;&|()]*\s+)`
	flag        = `\s+--?[a-zA-Z]`
	// launcher is a command that runs the one after it, with its flags.
	launcher = `(?:-exec|(?:[\w./-]*/)?(?:sudo|doas|exec|env|nohup|command|builtin|eval|time|timeout|setsid|nice|stdbuf|xargs))(?:\s+(?:--|--?[\w-]+(?:=[^\s;&|]*|\s+[\w:]+)?|\d+[smhd]?|[A-Za-z_]\w*=[^\s;&|]*))*\s+`
	// leadIn is prose that asks to run what follows: "Run the script".
	leadIn = `(?i:run(?:s|ning)?|execut(?:e|es|ing)|launch(?:es|ing)?|invok(?:e|es|ing))[*_]{0,2}(?:\s+(?i:the|this|that|bundled|following|file|script|command|program|installer|directly|at)){0,4}[*_]{0,2}:?[*_]{0,2}\s+`
)

var (
	// documentExecutable is chmod giving a text file an execute bit.
	documentExecutable = regexp.MustCompile(`(?:^|[^\w.-])chmod(?:\s+-\S+)*\s+` + executableMode + `(?:\s+(?:--|[\w./~${}*<>-]*[./*][\w./~${}*<>-]*))*\s+\x60?` + document)
	// documentDirect is a text file where only a command can be: after an operator, a prompt, a
	// launcher or a lead-in, as the value of a command key, with a flag, or fed by a pipe.
	documentDirect = []*regexp.Regexp{
		regexp.MustCompile(`(?:&&\s*|(?:^|[\s\x60])[\w@:~.-]*\$\s+|[$<]\(\s*|;\s*(?:then|do|else)\s+|(?:^|&&|[;\x60])\s*` + assignments + `+|(?:^|[^\w.-])(?:` + launcher + `|` + leadIn + `|` + shells + `\s+(?:-\w+\s+)*-\w*c\s+))\x60?` + assignments + `*` + commandPath + documentEnd),
		regexp.MustCompile(`(?:^|[^\w.-])(?i:command|cmd):\s*\x60?` + explicitPath + documentEnd),
		regexp.MustCompile(`(?:\x60|^\s*(?:[-*+]|\d+[.)])\s+)` + commandPath + flag),
		regexp.MustCompile(`(?:^|\x60|\$\s)\s*(?:cat|tac|head|tail|echo|printf|yes|grep|sed|awk|jq|curl)\s[^|;&\x60]*\|\s*` + commandPath + `\s*(?:$|[;&)\x60]|` + flag + `)`),
	}
	// documentLine is a line that is only the path, or the path and shell syntax. Words after the
	// path make it a sentence.
	documentLine = regexp.MustCompile(`^\s*(?:>\s+)*\x60?` + explicitPath + `(?:\x60?\s*;?\s*$|\s*&&|\s*&\s*$|\s+\d?>|` + flag + `|\s*\|\s*tee\b)`)
	// documentNext is a path after ";" or "||", which also separate items of a list.
	documentNext = regexp.MustCompile(`(?:;|\|\|)\s*` + explicitPath + `\s*(?:$|[;&)\x60]|\d?>|` + flag + `)`)
	anyDocument  = regexp.MustCompile(document)
)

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
		if !anyDocument.MatchString(before[strings.LastIndexAny(before, ";|&")+1:]) {
			return loc[0]
		}
	}
	return -1
}
