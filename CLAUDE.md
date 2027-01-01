# My Skills Directory Backend

Go API that serves Claude agent skills: lists them, serves their files, tarballs and install scripts, stores categories and imports skills from GitHub or browser uploads. Skills are plain folders with a `SKILL.md` under `skills/`. The Next.js UI lives in the `my-skills-directory` repo.

## Rules

- Do not write or run behavior tests while implementing. Implement the code, make sure it compiles, and tell the user when it is ready for them to test.
- Commit in small work units with Conventional Commit messages.
- Swappable implementations (LLM providers, fetchers, tools) use the Strategy pattern: a shared interface, one type per implementation, injected through constructors.

## Skills to read before implementing anything

| Work | Skills |
|------|--------|
| Any task | `implement-task`, `work-unit-commits` |
| Go tests (only when the user asks for them) | `go-testing` |

## Structure

```
cmd/server/                entrypoint, wiring, provider selection
internal/config/           env + .env loading
internal/fsutil/           safe path joins, file listing
internal/skills/           read skill folders, parse SKILL.md, publish drafts
internal/auth/             Auth Manager token check (Verifier strategy: Manager, Open)
internal/links/            signed, expiring links for private installs
internal/workspace/        which skills a caller sees (Resolver strategy: Single, PerUser)
internal/catalog/          category per skill (skills/.catalog.json)
internal/install/          install commands, install.sh, tar.gz archives
internal/importer/         Source interface; GitHub download and browser folder upload staging
internal/safety/           checks a skill must pass to be published
internal/published/        published snapshots and publisher profiles (DATA_DIR/published)
internal/httpapi/          chi router and handlers (/api/skills, /api/categories, /api/imports)
skills/                    the skills this directory serves (git-tracked; pushing redeploys them)
Dockerfile                 image Railway builds from the repo root
```

## Run

`cp .env.example .env`, then `make install` and `make dev` (API on :8787). `go.mod` pins toolchain go1.27.5.
