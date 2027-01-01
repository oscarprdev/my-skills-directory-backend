// Package safety decides whether a skill may be published. Published skills are written by
// anyone and read by other people's agents, so the checks block everything that can run on its
// own and flag the commands a reader should look at first. No check can prove a skill is safe.
package safety

import (
	"bytes"
	"cmp"
	"slices"
	"strings"
	"unicode"
)

// Severity of a finding: SeverityBlock stops publishing, SeverityWarn is only shown.
const (
	SeverityBlock = "block"
	SeverityWarn  = "warn"
)

const (
	maxFindings = 100
	maxExcerpt  = 160
)

// File is one file of a skill with the exact bytes that were read.
type File struct {
	Path string
	Data []byte
}

// Package is a skill loaded into memory, files sorted by path.
type Package struct {
	Name  string
	Files []File
}

// Finding is one thing a rule has to say about a skill.
type Finding struct {
	Rule     string `json:"rule"`
	Severity string `json:"severity"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Message  string `json:"message"`
	Excerpt  string `json:"excerpt"`
}

// Report is the outcome of a check. Revision is set by the caller when OK.
type Report struct {
	OK        bool      `json:"ok"`
	Revision  string    `json:"revision"`
	Findings  []Finding `json:"findings"`
	Truncated bool      `json:"truncated"`
}

// Rule is the strategy one family of checks implements.
type Rule interface {
	Check(p *Package) []Finding
}

// Checker runs a set of rules over a skill.
type Checker struct{ rules []Rule }

// NewChecker returns a Checker that runs rules.
func NewChecker(rules ...Rule) *Checker { return &Checker{rules: rules} }

// DefaultRules are the rules a skill must pass to be published.
func DefaultRules() []Rule {
	return []Rule{StructureRule{}, ClaudeRule{}, CommandRule{}}
}

// Check runs every rule. found are the findings Load already made.
func (c *Checker) Check(p *Package, found []Finding) Report {
	all := slices.Clone(found)
	for _, rule := range c.rules {
		all = append(all, rule.Check(p)...)
	}
	slices.SortStableFunc(all, compare)

	report := Report{OK: true, Findings: all, Truncated: len(all) > maxFindings}
	for _, f := range all {
		if f.Severity == SeverityBlock {
			report.OK = false
			break
		}
	}
	if report.Truncated {
		report.Findings = sample(all)
	}
	if report.Findings == nil {
		report.Findings = []Finding{}
	}
	return report
}

// compare orders blocks first, then by file and line.
func compare(a, b Finding) int {
	return cmp.Or(
		cmp.Compare(a.Severity, b.Severity), // "block" sorts before "warn"
		cmp.Compare(a.File, b.File),
		cmp.Compare(a.Line, b.Line),
		cmp.Compare(a.Rule, b.Rule),
	)
}

// sample keeps maxFindings of a sorted list, taking rules in turn within each severity, so a
// flood of one harmless warning cannot push another kind of warning out of sight.
func sample(all []Finding) []Finding {
	kept := make([]Finding, 0, maxFindings)
	for _, severity := range []string{SeverityBlock, SeverityWarn} {
		var order []string
		byRule := map[string][]Finding{}
		for _, f := range all {
			if f.Severity != severity {
				continue
			}
			if _, seen := byRule[f.Rule]; !seen {
				order = append(order, f.Rule)
			}
			byRule[f.Rule] = append(byRule[f.Rule], f)
		}
		for took := true; took && len(kept) < maxFindings; {
			took = false
			for _, rule := range order {
				if rest := byRule[rule]; len(rest) > 0 && len(kept) < maxFindings {
					kept = append(kept, rest[0])
					byRule[rule] = rest[1:]
					took = true
				}
			}
		}
	}
	slices.SortStableFunc(kept, compare)
	return kept
}

// collector gathers findings: one per rule, file and line, and a bounded number per rule.
type collector struct {
	list  []Finding
	count map[string]int
	seen  map[position]bool
}

type position struct {
	rule, file string
	line       int
}

func (c *collector) add(rule, severity, file string, line int, message, excerpt string) {
	if c.count == nil {
		c.count, c.seen = map[string]int{}, map[position]bool{}
	}
	at := position{rule, file, line}
	// One more than can be shown, so the report knows it was truncated.
	if c.seen[at] || c.count[rule] > maxFindings {
		return
	}
	c.seen[at] = true
	c.count[rule]++
	c.list = append(c.list, Finding{
		Rule: rule, Severity: severity, File: file, Line: line, Message: message, Excerpt: clean(excerpt),
	})
}

func (c *collector) block(rule, file string, line int, message, excerpt string) {
	c.add(rule, SeverityBlock, file, line, message, excerpt)
}

// clean makes an excerpt safe to show: no control or invisible characters, bounded length.
func clean(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range strings.TrimSpace(s) {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		if n == maxExcerpt {
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// lines splits file content on line feeds.
func lines(data []byte) []string {
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	return strings.Split(string(data), "\n")
}
