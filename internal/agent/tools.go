package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/oscarprdev/my-skills-directory/backend/internal/catalog"
	"github.com/oscarprdev/my-skills-directory/backend/internal/llm"
	"github.com/oscarprdev/my-skills-directory/backend/internal/skills"
	"github.com/oscarprdev/my-skills-directory/backend/internal/webfetch"
)

// Result is what a tool returns to the model, plus side effects the UI cares about.
type Result struct {
	Output       string
	FilesChanged bool
	Suggestion   *Suggestion
}

// Tool is one capability the agent can call. Each tool is a small strategy with its own schema.
type Tool interface {
	Spec() llm.ToolSpec
	// Describe turns a call into a short line for the UI, such as "Fetching https://…".
	Describe(input json.RawMessage) string
	Run(ctx context.Context, input json.RawMessage) (Result, error)
}

// toolDeps are the collaborators tools need for one session.
type toolDeps struct {
	workspace *Workspace
	library   Library
	fetcher   webfetch.Fetcher
}

func newToolset(d toolDeps) []Tool {
	return []Tool{
		&fetchURLTool{d.fetcher},
		&listFilesTool{d.workspace},
		&readFileTool{d.workspace},
		&writeFileTool{d.workspace},
		&deleteFileTool{d.workspace},
		&listSkillsTool{d.library},
		&readSkillFileTool{d.library},
		&setMetadataTool{},
	}
}

func schema(s string) json.RawMessage { return json.RawMessage(s) }

func decode[T any](input json.RawMessage) (T, error) {
	var v T
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	if err := json.Unmarshal(input, &v); err != nil {
		return v, fmt.Errorf("invalid input: %w", err)
	}
	return v, nil
}

// field reads a string field for Describe without failing.
func field(input json.RawMessage, key string) string {
	var m map[string]any
	_ = json.Unmarshal(input, &m)
	s, _ := m[key].(string)
	return s
}

// fetch_url

type fetchURLTool struct{ fetcher webfetch.Fetcher }

func (t *fetchURLTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{
		Name:        "fetch_url",
		Description: "Fetch a web page (documentation, README, API reference) and return it as Markdown. Use it for every URL the user shares, and to follow links that look essential.",
		InputSchema: schema(`{"type":"object","properties":{"url":{"type":"string","description":"Absolute http(s) URL"}},"required":["url"]}`),
	}
}

func (t *fetchURLTool) Describe(input json.RawMessage) string {
	return "Reading " + field(input, "url")
}

func (t *fetchURLTool) Run(ctx context.Context, input json.RawMessage) (Result, error) {
	in, err := decode[struct {
		URL string `json:"url"`
	}](input)
	if err != nil {
		return Result{}, err
	}
	page, err := t.fetcher.Fetch(ctx, in.URL)
	if err != nil {
		return Result{}, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "URL: %s\n", page.URL)
	if page.Title != "" {
		fmt.Fprintf(&b, "Title: %s\n", page.Title)
	}
	b.WriteString("\n" + page.Text)
	if page.Truncated {
		b.WriteString("\n\n[Page truncated. Fetch more specific sub-pages if you need the rest.]")
	}
	return Result{Output: b.String()}, nil
}

// list_files

type listFilesTool struct{ ws *Workspace }

func (t *listFilesTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{
		Name:        "list_files",
		Description: "List the files currently in the draft skill.",
		InputSchema: schema(`{"type":"object","properties":{}}`),
	}
}

func (t *listFilesTool) Describe(json.RawMessage) string { return "Listing draft files" }

func (t *listFilesTool) Run(context.Context, json.RawMessage) (Result, error) {
	files, err := t.ws.Files()
	if err != nil {
		return Result{}, err
	}
	if len(files) == 0 {
		return Result{Output: "The draft is empty."}, nil
	}
	var b strings.Builder
	for _, f := range files {
		fmt.Fprintf(&b, "%s (%d bytes)\n", f.Path, f.Size)
	}
	return Result{Output: b.String()}, nil
}

// read_file

type readFileTool struct{ ws *Workspace }

func (t *readFileTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{
		Name:        "read_file",
		Description: "Read a file from the draft skill.",
		InputSchema: schema(`{"type":"object","properties":{"path":{"type":"string","description":"Path relative to the skill root, e.g. SKILL.md or references/api.md"}},"required":["path"]}`),
	}
}

func (t *readFileTool) Describe(input json.RawMessage) string {
	return "Reading " + field(input, "path")
}

func (t *readFileTool) Run(_ context.Context, input json.RawMessage) (Result, error) {
	in, err := decode[struct {
		Path string `json:"path"`
	}](input)
	if err != nil {
		return Result{}, err
	}
	content, err := t.ws.Read(in.Path)
	if err != nil {
		return Result{}, err
	}
	return Result{Output: content}, nil
}

// write_file

type writeFileTool struct{ ws *Workspace }

func (t *writeFileTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{
		Name:        "write_file",
		Description: "Create or overwrite a file in the draft skill. Folders are created automatically. Always write the complete file content.",
		InputSchema: schema(`{"type":"object","properties":{"path":{"type":"string","description":"Path relative to the skill root, e.g. SKILL.md, references/api.md, scripts/setup.sh, assets/template.md"},"content":{"type":"string","description":"Full file content"}},"required":["path","content"]}`),
	}
}

func (t *writeFileTool) Describe(input json.RawMessage) string {
	return "Writing " + field(input, "path")
}

func (t *writeFileTool) Run(_ context.Context, input json.RawMessage) (Result, error) {
	in, err := decode[struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}](input)
	if err != nil {
		return Result{}, err
	}
	if in.Path == skills.SkillFile {
		if _, _, err := skills.ParseSkillMD([]byte(in.Content)); err != nil {
			return Result{}, fmt.Errorf("SKILL.md frontmatter is invalid: %w", err)
		}
	}
	if err := t.ws.Write(in.Path, in.Content); err != nil {
		return Result{}, err
	}
	return Result{Output: fmt.Sprintf("Wrote %s (%d bytes).", in.Path, len(in.Content)), FilesChanged: true}, nil
}

// delete_file

type deleteFileTool struct{ ws *Workspace }

func (t *deleteFileTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{
		Name:        "delete_file",
		Description: "Delete a file from the draft skill.",
		InputSchema: schema(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`),
	}
}

func (t *deleteFileTool) Describe(input json.RawMessage) string {
	return "Deleting " + field(input, "path")
}

func (t *deleteFileTool) Run(_ context.Context, input json.RawMessage) (Result, error) {
	in, err := decode[struct {
		Path string `json:"path"`
	}](input)
	if err != nil {
		return Result{}, err
	}
	if err := t.ws.Delete(in.Path); err != nil {
		return Result{}, err
	}
	return Result{Output: "Deleted " + in.Path + ".", FilesChanged: true}, nil
}

// list_skills

type listSkillsTool struct{ lib Library }

func (t *listSkillsTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{
		Name:        "list_skills",
		Description: "List the skills already in the user's directory with their category, tags and description. Use it to avoid duplicates and to reuse existing categories.",
		InputSchema: schema(`{"type":"object","properties":{}}`),
	}
}

func (t *listSkillsTool) Describe(json.RawMessage) string { return "Checking existing skills" }

func (t *listSkillsTool) Run(context.Context, json.RawMessage) (Result, error) {
	list, err := t.lib.List()
	if err != nil {
		return Result{}, err
	}
	if len(list) == 0 {
		return Result{Output: "The directory has no skills yet."}, nil
	}
	categories := map[string]bool{}
	var b strings.Builder
	for _, s := range list {
		if s.Category != "" {
			categories[s.Category] = true
		}
		fmt.Fprintf(&b, "- %s [%s] {%s}: %s\n", s.Name, s.Category, strings.Join(s.Tags, ", "), s.Description)
	}
	names := make([]string, 0, len(categories))
	for c := range categories {
		names = append(names, c)
	}
	sort.Strings(names)
	return Result{Output: "Existing categories: " + strings.Join(names, ", ") + "\n\n" + b.String()}, nil
}

// read_skill_file

type readSkillFileTool struct{ lib Library }

func (t *readSkillFileTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{
		Name:        "read_skill_file",
		Description: "Read a file from an existing skill in the directory, to use as a reference for structure or style.",
		InputSchema: schema(`{"type":"object","properties":{"skill":{"type":"string"},"path":{"type":"string","description":"Defaults to SKILL.md"}},"required":["skill"]}`),
	}
}

func (t *readSkillFileTool) Describe(input json.RawMessage) string {
	return "Reading skill " + field(input, "skill")
}

func (t *readSkillFileTool) Run(_ context.Context, input json.RawMessage) (Result, error) {
	in, err := decode[struct {
		Skill string `json:"skill"`
		Path  string `json:"path"`
	}](input)
	if err != nil {
		return Result{}, err
	}
	if in.Path == "" {
		in.Path = skills.SkillFile
	}
	data, err := t.lib.ReadFile(in.Skill, in.Path)
	if err != nil {
		return Result{}, err
	}
	return Result{Output: string(data)}, nil
}

// set_metadata

type setMetadataTool struct{}

func (t *setMetadataTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{
		Name:        "set_metadata",
		Description: "Propose the directory metadata for the draft: its kebab-case name, a category (reuse an existing one when it fits) and 2-6 short lowercase tags. The user can edit these before saving.",
		InputSchema: schema(`{"type":"object","properties":{"name":{"type":"string"},"category":{"type":"string"},"tags":{"type":"array","items":{"type":"string"}}},"required":["name","category","tags"]}`),
	}
}

func (t *setMetadataTool) Describe(input json.RawMessage) string {
	return "Suggesting category " + field(input, "category")
}

func (t *setMetadataTool) Run(_ context.Context, input json.RawMessage) (Result, error) {
	in, err := decode[Suggestion](input)
	if err != nil {
		return Result{}, err
	}
	if !skills.ValidNewName(in.Name) {
		return Result{}, fmt.Errorf("name %q must be kebab-case (a-z, 0-9, single dashes), max 64 chars", in.Name)
	}
	meta := catalog.Normalize(catalog.Entry{Category: in.Category, Tags: in.Tags})
	s := &Suggestion{Name: in.Name, Category: meta.Category, Tags: meta.Tags}
	return Result{Output: "Metadata saved.", Suggestion: s}, nil
}
