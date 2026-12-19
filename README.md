# My Skills Directory

A local directory for Claude agent skills: browse them in a grid grouped by category, filter and search them, create new ones by chatting with an AI agent that reads documentation for you, and install any skill into a project with one command.

## Quick start

Requirements: Go 1.21+ (it downloads the pinned go1.27.5 toolchain automatically), Node 20+ and pnpm.

```bash
cp .env.example .env        # then set ANTHROPIC_API_KEY
make install
make dev                    # API on http://localhost:8787, UI on http://localhost:3000
```

Run them separately with `make api` and `make web`. Without an API key everything works except the creator.

## Features

**Overview.** Skills appear as cards grouped under their category, each category shown as a colored badge. Search matches name, description and category. Filter by category (any of), sort by name, last update or file count, and switch between grouped and flat layouts. Press `/` to focus search. Every category group has an **Install all** button with the commands that install all of its skills at once.

**Skill detail.** Browse every file of a skill, read SKILL.md rendered, change its category, copy install commands or download the tarball.

**Import.** The Import button on the overview is a menu: *From my computer* or *From GitHub*. From your computer, drop one or more skill folders on the dialog, or a folder that holds several: every folder with a SKILL.md at its top becomes its own skill, uploaded in parallel with the same category. Dropping never triggers the browser's "upload files?" confirmation, browsing for a folder does (that prompt is the browser's and cannot be disabled). Limits per skill: 200 files, 2 MB per file, 20 MB.

**Import from GitHub.** Paste the link to a skill's `SKILL.md` or its folder, for example `https://github.com/oscarprdev/my-prompts/blob/main/src/skills/review/SKILL.md`. The whole folder (references, scripts, assets) is downloaded into your directory. Name defaults to the skill's own name, and you can set the category on the way in.

**Creator.** Describe the skill and paste documentation URLs. The agent fetches the pages, checks your existing skills to reuse categories, and writes SKILL.md plus any `references/`, `scripts/` or `assets/` files. The draft preview updates as it writes. Ask for changes in the chat, then save it to the directory. The draft survives page reloads.

**Install.** Every skill has a command you can run in any project (and every category has one that installs all its skills, see *Install all*):

```bash
# into ./.claude/skills/<name>
curl -fsSL http://localhost:8787/api/skills/<name>/install.sh | sh

# into ~/.claude/skills/<name>, for every project
curl -fsSL http://localhost:8787/api/skills/<name>/install.sh | sh -s -- --global

# elsewhere, replacing an existing copy
curl -fsSL http://localhost:8787/api/skills/<name>/install.sh | sh -s -- --dir .agents/skills --force
```

## Configuration

All settings live in `.env` (see `.env.example`).

| Variable | Default | Purpose |
|----------|---------|---------|
| `ANTHROPIC_API_KEY` | empty | Enables the creator agent |
| `ANTHROPIC_MODEL` | `claude-sonnet-5-5` | Model the creator uses |
| `GITHUB_TOKEN` | empty | Optional. Raises the GitHub rate limit (60 requests/hour without it) and allows private repos |
| `SKILLS_DIR` | `../skills` | Folder with one sub-folder per skill. Point it at `~/.claude/skills` to browse your own |
| `CATALOG_PATH` | `$SKILLS_DIR/.catalog.json` | Where categories are stored |
| `DATA_DIR` | `../.data` | Creator drafts |
| `PUBLIC_URL` | `http://localhost:8787` | Base URL baked into install commands |
| `PORT` | `8787` | API port |
| `ALLOWED_ORIGIN` | `http://localhost:3000` | Extra CORS origins for the UI (comma separated). Any localhost port is always allowed |
| `NEXT_PUBLIC_API_URL` | `http://localhost:8787` | API URL the UI calls |

Relative paths resolve from `backend/`.

## How skills are stored

A skill is a folder with a `SKILL.md` whose frontmatter has `name` and `description`. The category lives in the catalog file, not in SKILL.md, so skills stay portable.

```
skills/
  .catalog.json
  readme-writer/
    SKILL.md
    assets/README.template.md
    scripts/check-readme.sh
```

## Architecture

The Go API (`backend/`) reads skill folders, serves files, tarballs and install scripts, and runs the creator. The creator is a tool-use loop over an `llm.Provider` interface (Anthropic today, others can be added in `cmd/server/main.go`). Its tools fetch web pages as Markdown, read and write files in a per-session draft folder, read existing skills, and propose metadata. Each step streams to the UI as Server-Sent Events. Saving copies the draft into `SKILLS_DIR` atomically.

The UI (`web/`) is Next.js 16 with Cache Components. Pages fetch from the API on the server inside `Suspense`, interactive parts are client components.

| Endpoint | Purpose |
|----------|---------|
| `GET /api/skills` | List skills with category and install commands |
| `GET /api/skills/{name}` | Skill with SKILL.md body and file list |
| `GET /api/skills/{name}/files/{path}` | Raw file |
| `PATCH /api/skills/{name}/meta` | Set the category |
| `GET /api/skills/{name}/install.sh` | Install script |
| `GET /api/skills/{name}/archive.tar.gz` | Skill tarball |
| `GET /api/categories` | Categories with their skills and install-all commands |
| `GET /api/categories/{name}/install.sh` | Script that installs every skill of a category (skips ones already installed unless `--force`) |
| `POST /api/imports/github` | Download a skill folder from a GitHub link and publish it |
| `POST /api/imports/upload` | Publish a skill folder uploaded from the browser (multipart: `files`, `paths`, plus name, category, overwrite) |
| `GET /api/creator/status` | Whether the creator is configured |
| `POST /api/creator/sessions` | Start a draft |
| `POST /api/creator/sessions/{id}/messages` | Send a message, streams agent events (SSE) |
| `GET /api/creator/sessions/{id}/files/{path}` | Draft file |
| `POST /api/creator/sessions/{id}/save` | Publish the draft as a skill |

## Development

```bash
make test-api   # go vet + go test
make test-web   # eslint + next build
```
