# My Skills Directory Backend

Go API behind [My Skills Directory](https://github.com/oscarprdev/my-skills-directory): it reads skill folders, serves their files, tarballs and install scripts, stores categories, and imports skills from GitHub or from folders uploaded in the browser.

## Quick start

Requirements: Go 1.21+ (it downloads the pinned go1.27.5 toolchain automatically).

```bash
cp .env.example .env
make install
make dev                    # API on http://localhost:8787
```

Point the UI at it with `NEXT_PUBLIC_API_URL=http://localhost:8787`.

## Install commands

Every skill has a command you can run in any project (and every category has one that installs all its skills):

```bash
# into ./.claude/skills/<name>
curl -fsSL http://localhost:8787/api/skills/<name>/install.sh | sh

# into ~/.claude/skills/<name>, for every project
curl -fsSL http://localhost:8787/api/skills/<name>/install.sh | sh -s -- --global

# elsewhere, replacing an existing copy
curl -fsSL http://localhost:8787/api/skills/<name>/install.sh | sh -s -- --dir .agents/skills --force
```

## Configuration

All settings live in `.env` (see `.env.example`). Relative paths resolve from the repo root.

| Variable | Default | Purpose |
|----------|---------|---------|
| `GITHUB_TOKEN` | empty | Optional. Raises the GitHub rate limit (60 requests/hour without it) and allows private repos |
| `SKILLS_DIR` | `./skills` | Folder with one sub-folder per skill. Point it at `~/.claude/skills` to browse your own |
| `CATALOG_PATH` | `$SKILLS_DIR/.catalog.json` | Where categories are stored |
| `DATA_DIR` | `./.data` | Scratch space for import staging |
| `PUBLIC_URL` | `http://localhost:8787` | Base URL baked into install commands |
| `PORT` | `8787` | API port |
| `ALLOWED_ORIGIN` | `http://localhost:3000` | CORS origins of the UI (comma separated). Any localhost port is always allowed |
| `AUTH_URL` | empty | Auth Manager, e.g. `https://tiny-auth-manager.vercel.app`. Empty runs the API open, with no sign-in and one shared workspace |
| `AUTH_APP_ID` | `my-skills-directory` | This app's slug in Auth Manager |
| `OWNER_EMAIL` | empty | Emails (comma separated) that work in `SKILLS_DIR`. Every other user gets a private, empty workspace |

## Who sees which skills

With `AUTH_URL` set, every request carries `Authorization: Bearer <token>` from Auth Manager and is answered from the caller's own workspace:

- The users in `OWNER_EMAIL` work in `SKILLS_DIR`, the folder committed to this repo.
- Everyone else, the demo account included, gets an empty workspace at `$DATA_DIR/users/<user id>/skills`, with its own catalog. Nothing is shared between users. Those folders live on the container's disk, so they reset on redeploy unless `DATA_DIR` is on a volume.
- With `OWNER_EMAIL` empty nobody is the owner: every user starts empty and `SKILLS_DIR` is not served.

Install links (`install.sh`, `archive.tar.gz`) are opened by a terminal or a download with no sign-in, so they are public. The owner's stay at `/api/skills/...`, a user's live under `/u/<user id>/api/skills/...`, and the install commands the API returns already point at the right one.

To call the API from curl, sign in to Auth Manager and use the token it returns in the `set-auth-token` header:

```bash
TOKEN=$(curl -si -X POST "$AUTH_URL/api/auth/sign-in/email" \
  -H "Content-Type: application/json" -H "x-app-id: my-skills-directory" -H "Origin: $UI_ORIGIN" \
  -d '{"email":"me@example.com","password":"..."}' | awk -F': ' 'tolower($1)=="set-auth-token"{print $2}' | tr -d '\r')
curl -H "Authorization: Bearer $TOKEN" "$API/api/skills"
```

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

`skills/` is tracked in git: committing and pushing a skill redeploys the API with it.

## Endpoints

| Endpoint | Purpose |
|----------|---------|
| `GET /api/skills` | List skills with category and install commands |
| `GET /api/skills/{name}` | Skill with SKILL.md body and file list |
| `GET /api/skills/{name}/files/{path}` | Raw file |
| `PATCH /api/skills/{name}/meta` | Rename the skill and/or set its category (both optional, JSON `{"name", "category"}`). Renaming also updates `name` in SKILL.md |
| `DELETE /api/skills/{name}` | Delete the skill and all its files |
| `GET /api/skills/{name}/install.sh` | Install script |
| `GET /api/skills/{name}/archive.tar.gz` | Skill tarball |
| `GET /api/categories` | Categories with their skills and install-all commands |
| `GET /api/categories/{name}/install.sh` | Script that installs every skill of a category (skips ones already installed unless `--force`) |
| `POST /api/imports/github` | Download a skill folder from a GitHub link and publish it |
| `POST /api/imports/upload` | Publish a skill folder uploaded from the browser (multipart: `files`, `paths`, plus name, category, overwrite) |

## Development

```bash
make test   # go vet + go test
```

## Deployment

See [DEPLOY.md](DEPLOY.md) for Railway.
