# My Skills Directory

Local app to browse, tag, create (with an AI agent) and install Claude agent skills. Go API + Next.js UI. Skills are plain folders with a `SKILL.md`.

## Rules

- Do not write or run behavior tests while implementing. Implement the code, make sure it compiles, and tell the user when it is ready for them to test.
- Commit in small work units with Conventional Commit messages.
- Swappable implementations (LLM providers, fetchers, tools) use the Strategy pattern: a shared interface, one type per implementation, injected through constructors.

## Skills to read before implementing anything

| Work | Skills |
|------|--------|
| Any task | `implement-task`, `work-unit-commits` |
| UI in `web/` | `frontend-craft` → `interface-design` and `baseline-ui` |
| Next.js code | `web/AGENTS.md` and the bundled docs in `web/node_modules/next/dist/docs/` (Next 16, Cache Components on) |
| Go tests (only when the user asks for them) | `go-testing` |

## Structure

```
backend/                     Go API (go.mod pins toolchain go1.27.5)
  cmd/server/                entrypoint, wiring, provider selection
  internal/config/           env + .env loading
  internal/fsutil/           safe path joins, file listing
  internal/skills/           read skill folders, parse SKILL.md, publish drafts
  internal/catalog/          category + tags per skill (skills/.catalog.json)
  internal/install/          install commands, install.sh, tar.gz archives
  internal/importer/         Source interface; GitHub implementation that downloads a skill folder from a link
  internal/llm/              Provider interface; anthropic/ implementation
  internal/webfetch/         fetch docs pages, HTML -> Markdown
  internal/agent/            skill creator: tool-use loop, tools, sessions, draft workspaces
  internal/httpapi/          chi router and handlers (/api/skills, /api/creator)
web/                         Next.js UI (overview grid, skill detail, creator chat)
skills/                      the skills this directory serves
.data/                       creator drafts (gitignored)
```

## Run

`cp .env.example .env`, set `ANTHROPIC_API_KEY`, then `make install` and `make dev` (API on :8080, UI on :3000).
