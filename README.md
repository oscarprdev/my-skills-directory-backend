# My Skills Directory Backend

Go API behind [My Skills Directory](https://github.com/oscarprdev/my-skills-directory): it reads skill folders, serves their files, tarballs and install scripts, stores categories, imports skills from GitHub or from folders uploaded in the browser, and lets users publish checked copies of their skills for everyone.

## Quick start

Requirements: Go 1.21+ (it downloads the pinned go1.27.5 toolchain automatically).

```bash
cp .env.example .env
make install
make dev                    # API on http://localhost:8787
```

Point the UI at it with `NEXT_PUBLIC_API_URL=http://localhost:8787`.

## Install commands

The API hands out ready-made commands. Copy them unchanged, quotes included.

```bash
# a private skill: signed link, works for 1 hour
curl -fsSL 'http://localhost:8787/api/skills/<name>/install.sh?t=<token>' | sh

# a published skill: public link, no sign-in, never expires
curl -fsSL 'http://localhost:8787/api/users/<user id>/skills/<name>/install.sh' | sh
```

Add `-s -- --global` to install into `~/.claude/skills`, or `-s -- --dir <path> --force` to install elsewhere and replace an existing copy.

## Configuration

All settings live in `.env` (see `.env.example`). Relative paths resolve from the repo root.

| Variable | Default | Purpose |
|----------|---------|---------|
| `GITHUB_TOKEN` | empty | Optional. Raises the GitHub rate limit (60 requests/hour without it) and lets the owner import private repos |
| `SKILLS_DIR` | `./skills` | Folder with one sub-folder per skill. Point it at `~/.claude/skills` to browse your own |
| `CATALOG_PATH` | `$SKILLS_DIR/.catalog.json` | Where categories are stored |
| `DATA_DIR` | `./.data` | Private skills of non-owner users (`users/`) and published skills and profiles (`published/`). Must be persistent in production |
| `PUBLIC_URL` | `http://localhost:8787` | Base URL baked into install commands |
| `LINK_SECRET` | empty | Signs private install links. At least 32 characters, otherwise the server refuses to start. Empty uses a random key, so links stop working on restart |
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

Private install links (`install.sh`, `archive.tar.gz`) are opened by a terminal or a download with no sign-in, so each carries a signature (`?t=`) that opens only that path for 1 hour. The owner's are at `/api/...`, a user's under `/u/<user id>/api/...`. The session token is never accepted in a URL. Published skills have separate public links.

Without `AUTH_URL` everybody is one user called "Local user", who can publish, unpublish and delete anything local. Never run a public deployment that way.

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

## Publishing

Publishing takes a snapshot of a private skill. Editing or importing over the private skill does not change the published copy until it is checked and published again. Each user can publish up to 50 skills.

The server refuses a skill that holds or runs anything by itself:

| Rule | Blocks |
|---|---|
| `limits` | over 100 files, a file over 512 KiB, over 2 MiB in total, over 6 levels deep |
| `symlink` | links, devices, sockets, pipes |
| `path` | names outside `A-Z a-z 0-9 . _ -` or starting with `.` or `-` (so every dotfile), paths differing only in case |
| `file-type` | anything but `.md .txt .json .yaml .yml .toml .csv` and `LICENSE NOTICE README CHANGELOG AUTHORS` |
| `reserved-file` | agent, plugin and package config files (`settings.json`, `plugin.json`, `CLAUDE.md`, `AGENTS.md`, `package.json`, a nested `SKILL.md`, ...) and `hooks monitors bin commands agents skills node_modules` folders |
| `script` | content starting with `#!`, or a command anywhere in a line that hands a text file of the skill to a shell or interpreter, by argument, redirection, pipe or substitution (`sh ./setup.txt`, `env bash <skill-dir>/setup.txt`, `cat setup.txt \| ssh host bash`); running a text file directly where a command can start (`./setup.txt`, `sudo <skill-dir>/setup.txt`, `Run scripts/setup.txt`, and, in a fenced `sh`, `bash`, `zsh`, `shell` or `console` block, also in a list item or a quote, a command such as `scripts/setup.txt install`); or making one executable, even if it is never run (`chmod +x setup.txt`) |
| `binary`, `hidden-text` | control characters, invalid UTF-8, bidi and tag characters |
| `name` | a name that is not kebab-case |
| `frontmatter` | a missing or unusual `SKILL.md` header, a `name` that does not match, no `description`, and any key outside `name description license compatibility metadata version author tags when_to_use argument-hint arguments paths effort disable-model-invocation user-invocable disallowed-tools` |
| `dynamic-command` | ``!`command` `` and ` ```! ` fences, in any file |
| `remote-script` | downloading a script and running it, in any file, prose included |

Other risky commands are only flagged: `destructive`, `privilege`, `network`, `package-run`, `inline-code`, `secrets`, `persistence`, `bypass`, `file-reference`, `hidden-comment`. Flags are shown before publishing and to everyone viewing the skill.

Limits of the check:

- No check proves a skill is safe. Its text instructs an AI agent, and wording can evade patterns.
- The `script` rule matches command forms only. A plain instruction (`Run the commands in setup.txt`) is accepted.
- A file run directly is refused by where it stands, not by its path, and published files are installed without the execute bit. Some forms still get through. Outside a fenced shell block (so in prose, and in untagged or indented code blocks): a path followed by plain arguments (`./setup.txt install`, `./setup.txt 1`, `./setup.txt -- x`, `./setup.txt & echo`), a list item (`- ./setup.txt`), a path in parentheses (`(./setup.txt)`), after a quoted value with spaces (`A="b c" ./setup.txt go`), a path without `./` alone on a line (`scripts/setup.txt`). Anywhere: a path alone on a line of a `.json`, `.toml` or `.csv` file, Windows `.\setup.txt`, and other wording (`Use ./setup.txt`, `Type ./setup.txt`, `Run setup.txt`, `Run [setup](./setup.txt)`). Inside a shell block: after a redirection with a space (`> log scripts/setup.txt`), or after an assignment holding a nested `$(...)` or a quoted `$`.
- `chmod` is not refused when the file is not named (`chmod +x *`, `chmod +x <skill-dir>/*`, `chmod -R +x <skill-dir>`), comes after another bare name (`chmod +x gradlew setup.txt`), is quoted with spaces or built by a substitution in backticks, or when the mode and the file are apart in a sentence (``Run `chmod +x` on setup.txt``).
- It also misses indirection (a copy, a variable, `install -m 755`, `os.chmod`, `find -exec` over `{}`, `xargs -a`, a `while read` loop, `python3 -c`, `ruby -e`, nested `$(...)`), tools it does not list as runners (`make -f`, `sed -f`, `sqlite3`, `parallel`, `at`), quoted paths with spaces, a command wrapped over two lines of prose, and wording that reads as a description (`Use Python setup.txt`, `Python3 -u setup.txt`, `bash readme`).
- It can refuse prose that puts a language or shell name right before a text file, backticked or not (`Install python requirements.txt`, ``Use python `requirements.txt` ``, `lua README.md`, `See a bash config.yaml`), as well as `Please source data.csv`, `git add . docs/guide.md` and a pipe from a text file into an interpreter (`jq config.json \| bash`). Rewording passes: `Install the packages in requirements.txt`.
- It also refuses a path where a command could start, even when prose is meant: `Run ./references/checklist.md` meaning "follow it" (`Follow ./references/checklist.md` passes), `Do not run ./setup.txt`, `Never chmod +x notes.txt`, a line holding only a path such as `/openapi.json` or `find` output (a list item passes), `command: ./config.json`, a path with a flag in backticks (`` `docs/a.md --help` ``), and words such as `run`, `time` or `command` right before a path (`See the command ./references/guide.md`), and a line that starts with a path followed by `;`, `#`, `|` into a command (`./a.md | more details`), a redirection, a variable or another path (`./a.md # the guide`). Inside a shell block, a path where a command could start is refused even when it is only text or data: `echo "See (./a.md)"`, `files=(./a.md ./b.md)`, and a line of a multi-line array or heredoc that starts with a path. A shell block that is never closed makes the rest of the file count as shell.
- Published skills are not re-checked when the rules get stricter.
- A skill can have the same name as a built-in Claude Code command and replace it once installed.
- There is no rate limiting and no quota on private skills.
- Deleting an account in Auth Manager does not remove its published skills.

## Storage

```
$DATA_DIR/users/<user id>/skills/                                private skills of non-owners
$DATA_DIR/published/<user id>/profile.json                       display name
$DATA_DIR/published/<user id>/skills/<name>/publication.json     metadata and warnings
$DATA_DIR/published/<user id>/skills/<name>/files/               the snapshot
```

Published skills are indexed in memory at start, so run exactly one instance. Entries that cannot be read are logged and skipped. Folders starting with `.` are half-written or removed copies and are deleted at start.

## API contract

### General

- Base URL: the API's own origin. `{userID}` matches `^[A-Za-z0-9_-]{1,128}$`. A publishable `{name}` is kebab-case, at most 64 characters.
- **Session** auth means `Authorization: Bearer <Auth Manager session token>`. The `?token=` query parameter is no longer accepted.
- **Public** endpoints ignore `Authorization` completely. A missing, expired or invalid token never makes them fail, and the response is the same for everyone. They never say "this one is yours": compare `author.id` with the signed-in user's `user.id` from Auth Manager.
- **Signed** endpoints need `?t=<token>`. Only the API creates these links.
- JSON responses are `application/json`. Times are RFC 3339 UTC strings. Arrays are never `null`.
- Errors from the handlers below: `{"error": "human-readable message", "code": "optional_machine_code"}`. `code` is present only where listed. Unknown routes and wrong methods use the router's plain, non-JSON answers, as today.
- Any session endpoint can also answer **401** (not signed in, or session ended) and **502** (Auth Manager unreachable). Any endpoint can answer **500** `{"error":"internal error"}`.
- Every response has `X-Content-Type-Options: nosniff` and `Cache-Control: no-store`.
- New first path segments under `/api/`: **`published`** and **`users`**. A proxy with a list of allowed roots must add both. Methods used: GET, POST, PATCH, DELETE. Never PUT.

### Shared types

```ts
type InstallCommands = { project: string; global: string };   // complete shell commands, show and copy as they are

type Publication = {
  publishedAt: string;
  warningCount: number;          // at most 100
};

// Your own private skill. Existing type, with two new fields.
type Skill = {
  name: string;
  description: string;
  category: string;              // "" when none
  fileCount: number;
  updatedAt: string;
  install: InstallCommands;      // now a signed link that expires
  archiveUrl: string;            // now a signed link that expires
  installExpiresAt: string;      // NEW: when install and archiveUrl stop working
  publication: Publication | null; // NEW: null when you have not published it
};

type SkillFile = { path: string; size: number };

type SkillDetail = Skill & {
  body: string;                  // SKILL.md without its frontmatter
  files: SkillFile[];
  hasUnpublishedChanges: boolean; // NEW: false when not published
};

type Category = {
  name: string; count: number; skills: string[];
  install: InstallCommands;      // now a signed link that expires
  installExpiresAt: string;      // NEW
};

type Author = { id: string; displayName: string };

type Finding = {
  rule: string;                  // see "Finding rules"
  severity: "block" | "warn";
  file: string;                  // path in the skill, "" when it concerns the whole skill
  line: number;                  // 1-based, 0 when it concerns the whole file
  message: string;               // English sentence, safe to show as text
  excerpt: string;               // at most 160 characters, "" when none
};

type CheckReport = {
  ok: boolean;                   // true when nothing blocks publishing
  revision: string;              // send it back to publish; "" when ok is false
  findings: Finding[];           // blocks first, at most 100
  truncated: boolean;            // true when there were more than 100; every rule that fired is still listed
};

// A skill published by anyone, you included.
type PublishedSkill = {
  name: string;
  description: string;
  category: string;              // "" when none
  fileCount: number;
  updatedAt: string;             // same value as publishedAt, so it can be used like a Skill
  publishedAt: string;
  author: Author;
  warningCount: number;
  install: InstallCommands;      // public link, never expires
  archiveUrl: string;            // public link, never expires
};

type PublishedSkillDetail = PublishedSkill & {
  body: string;                  // SKILL.md without its frontmatter
  files: SkillFile[];
  warnings: Finding[];           // all have severity "warn"
};

type PublicUser = {
  id: string;
  displayName: string;           // not unique; never an email
  publishedCount: number;        // at least 1
  lastPublishedAt: string;
};

type Page<T> = { items: T[]; total: number; limit: number; offset: number };
```

A published skill is identified by **`author.id` + `name`**. Two users can publish the same name, and it can match one of your private skills. Never use `name` alone as a key or a URL.

### Public endpoints (no session)

**`GET /api/published`** → 200 `Page<PublishedSkill>`, newest `publishedAt` first.

| Query | Meaning |
|---|---|
| `q` | case-insensitive text in name, description or author display name |
| `author` | only this user id. This is how you list one user's skills |
| `excludeAuthor` | everything except this user id. Use it for "From other users" when signed in. Guests omit it |
| `category` | exact category name |
| `limit` | 1 to 200, default 100 |
| `offset` | 0 or more, default 0 |

Filters combine with AND, and `total` counts all matches. An unknown author gives an empty page, not 404. 400 for an invalid `limit` or `offset`.

**`GET /api/users`** → 200 `Page<PublicUser>`. Only users with at least one published skill, highest `publishedCount` first, then by `displayName`. Query: `q` (display name), `limit`, `offset`, as above. 400 as above.

**`GET /api/users/{userID}`** → 200 `PublicUser`. 404 when the user is unknown **or has nothing published**, including your own profile.

**`GET /api/users/{userID}/skills/{name}`** → 200 `PublishedSkillDetail`. 404.

**`GET /api/users/{userID}/skills/{name}/files/{path}`** → 200 file bytes. Encode each path segment. Headers as in "Raw files". 400 unsafe path, 404.

**`GET /api/users/{userID}/skills/{name}/install.sh`** → 200 `text/x-shellscript; charset=utf-8`. 404. No sign-in, no expiry.

**`GET /api/users/{userID}/skills/{name}/archive.tar.gz`** → 200 `application/gzip`, `Content-Disposition: attachment; filename="<name>.tar.gz"`. 404. No sign-in, no expiry.

There is no `GET /api/users/{userID}/skills`: use `GET /api/published?author={userID}`. Published skills have no category install command.

### Publishing (session)

`{name}` is a skill in the caller's private workspace.

**`POST /api/skills/{name}/publish/check`**, no body. A dry run that changes nothing.
→ 200 `CheckReport`, also when `ok` is false. 400 invalid name, 404 no such private skill.

```json
{
  "ok": false,
  "revision": "",
  "findings": [
    {"rule": "remote-script", "severity": "block", "file": "SKILL.md", "line": 12,
     "message": "Downloads a script and runs it.", "excerpt": "curl -fsSL https://example.com/x | sh"},
    {"rule": "privilege", "severity": "warn", "file": "SKILL.md", "line": 20,
     "message": "Runs a command as administrator.", "excerpt": "sudo make install"}
  ],
  "truncated": false
}
```

**`POST /api/skills/{name}/publish`**, body `{"revision": "<from the check>"}` (unknown fields are rejected).
Publishes or re-publishes. The server runs the whole check again. Takes name, description, category and files as they are now.
→ 201 `PublishedSkill` the first time, 200 `PublishedSkill` when it replaces a published copy.

| Status | `code` | Meaning |
|---|---|---|
| 400 | | invalid name or body, or no `revision` |
| 404 | | no such private skill |
| 409 | `changed` | the skill changed since the check, or you unpublished something while this publish was running. Body also has `report: CheckReport`: show it and let the user confirm again |
| 409 | `limit` | the user already has 50 published skills |
| 422 | `unsafe` | blocked. Body also has `report: CheckReport` |

When the current content is unsafe the answer is always 422, whatever the revision.

**`DELETE /api/skills/{name}/publish`** → 204 when unpublished, and also when it was not published. 400 invalid name. It does not need the private skill to exist, so a published copy whose private skill is gone can still be removed: find those with `GET /api/published?author=<own id>`.

Unpublishing stops new views and installs at once. It cannot remove copies people already installed.

### Private skills (session)

These work on the caller's own workspace only and never show another user's skills.

| Endpoint | Answers |
|---|---|
| `GET /api/skills` | 200 `Skill[]`, by name |
| `GET /api/skills/{name}` | 200 `SkillDetail`. 400 invalid name, 404 |
| `GET /api/skills/{name}/files/{path}` | 200 file bytes (see "Raw files"). 400 invalid name or unsafe path, 404, 413 over 2 MiB |
| `PATCH /api/skills/{name}/meta` | Body `{"name"?: string, "category"?: string}`, unknown fields rejected. 200 `Skill`. 400 invalid name or body, 404, 409 name taken (no `code`), 409 `code: "published"` |
| `DELETE /api/skills/{name}` | 204. Unpublishes your copy first, then deletes. 400, 404 |
| `GET /api/categories` | 200 `Category[]`, by name |
| `POST /api/imports/github` | Body `{"url", "name"?, "category"?, "overwrite"?}`. 201 `Skill`. 400 bad body, link, folder or name; 404 nothing there; 409 exists; 413 too large; 429 GitHub rate limit |
| `POST /api/imports/upload` | Multipart: repeated `files` and `paths` (same order, every path under one folder), `name`, `category`, `overwrite` (`"true"` to replace). 201 `Skill`. 400, 409, 413 |

`GET /api/health` needs no session and answers `{"status": "ok"}`.

- A published skill cannot be renamed: unpublish it first. Nothing in a refused request is applied. Changing its category is allowed and shows as an unpublished change.
- For anyone but the owner, private GitHub repositories answer 404.
- Import does **not** run the safety check: private skills may contain scripts. An upload takes up to 200 files, 2 MiB each and 20 MiB per skill. Publishing limits are lower: 100 files, 512 KiB each, 2 MiB in total, 6 levels deep.
- There is no endpoint to move guest skills into an account: after sign-in, upload each one with `POST /api/imports/upload`. Guests cannot check or publish.

### Who can remove what

- **Only the publisher removes a published skill.** `DELETE /api/skills/{name}/publish` and `DELETE /api/skills/{name}` act on the caller's own user id. There is no owner or admin delete.
- A removed skill is gone at once from the published list and search, the users list and counts, the profile, the detail, its files, `install.sh` and the archive, and stays gone after a restart. Copies people already installed stay with them.
- A publish that races with a delete or unpublish of the same skill is either removed by it or refused: no public copy is left.
- Users listed together in `OWNER_EMAIL` share one private workspace but publish under their own ids. Deleting a shared private skill unpublishes **the caller's copy only**; the others stay public until their publishers unpublish them (`DELETE .../publish` works without the private skill).

### How install links work

**Private skills: signed links.** `install`, `archiveUrl` and a category's `install` contain a ready-made link such as:

```
curl -fsSL 'https://api.example.com/u/<userID>/api/skills/foo/install.sh?t=1798765200.Jm3...' | sh
```

- Owner paths are `/api/skills/{name}/install.sh`, `/api/skills/{name}/archive.tar.gz` and `/api/categories/{name}/install.sh`. Other users have the same three under `/u/{userID}`.
- The token works for that one path and expires **1 hour** after the response. It is not the session token and opens nothing else. Anyone who has the link can use it until it expires.
- Missing, wrong or expired token: **403** `{"error": "this install link has expired or is not valid, copy a new one from the app", "code": "link_invalid"}`. The answer is the same whether or not the skill exists.
- To refresh a link, call `GET /api/skills`, `GET /api/skills/{name}` or `GET /api/categories` again. A page can stay open longer than an hour, so refetch before copying or downloading once `installExpiresAt` has passed or is close.
- Never build these URLs in the client, and never store them.
- The URL is in single quotes on purpose (`?` is special in zsh). Copy the command unchanged.

**Published skills: public links.** They have no token and no expiry, and always serve the currently published version:

```
curl -fsSL 'https://api.example.com/api/users/<userID>/skills/foo/install.sh' | sh
```

Both kinds accept `| sh -s -- --global`, `--dir <path>` and `--force`, as today. `archiveUrl` is absolute and can be used directly in `<a href>`: no `Authorization` header is needed.

### Raw files

Both file endpoints always answer with:

```
Content-Type: text/plain; charset=utf-8
X-Content-Type-Options: nosniff
Content-Disposition: attachment; filename=<file name>
Content-Security-Policy: default-src 'none'; sandbox
```

A `.json` file is `text/plain` too. `fetch` works normally. Opening the URL in a tab downloads the file.

### Finding rules

- `block`: `limits`, `symlink`, `path`, `file-type`, `reserved-file`, `script`, `binary`, `hidden-text`, `name`, `frontmatter`, `dynamic-command`, `remote-script`.
- `warn`: `destructive`, `privilege`, `network`, `package-run`, `inline-code`, `secrets`, `persistence`, `bypass`, `file-reference`, `hidden-comment`.

Show `message` and treat an unknown `rule` as valid: rules will be added. Publishable file types: `.md .txt .json .yaml .yml .toml .csv`, and extensionless `LICENSE NOTICE README CHANGELOG AUTHORS`.

### What the web app must do

1. Add `published` and `users` to the proxy's allowed roots, and let them through **without a session cookie**. Today the web proxy answers 401 by itself when there is none.
2. Forward `X-Content-Type-Options` and `Content-Security-Policy` from the API. Today the web proxy keeps only `Content-Type`, `Content-Disposition` and `Cache-Control`.
3. Treat every published field as untrusted: `displayName`, `name`, `description`, `category`, `body`, file paths, `excerpt`. Render as text or as markdown without raw HTML. Do not load remote images from someone else's skill (they reveal the viewer's IP address to the publisher). Links get `rel="noopener noreferrer nofollow ugc"`.
4. Show `warnings` and a clear notice next to the install command of another user's skill: it was checked automatically, no check can prove it is safe, its instructions tell an AI agent what to do, so read it first.
5. Let people read the raw `SKILL.md` through the files endpoint. `body` leaves out the frontmatter, and rendered markdown hides HTML comments.
6. Since display names can be imitated, link the chip by `author.id`.

### What breaks when this backend is deployed first

The current web app keeps working: all existing fields stay, the commands it displays are already signed, and its download link works.

What does break:

1. **Every install command or archive link copied before the deploy** (`/api/skills/...`, `/u/<id>/api/skills/...`, `/api/categories/...`) answers 403, the owner's public ones included. With `curl -fsSL ... | sh`, curl prints a 403 error and nothing is installed. To share a skill permanently, publish it and use its new public command.
2. In the current web app, a page left open for more than an hour shows expired commands and download links until it is refreshed.
3. Without `LINK_SECRET`, links also stop working when the server restarts.
4. `?token=<session>` on GET requests is refused. The web app does not use it.
5. Non-owners can no longer import private GitHub repositories through the server's token.

Until the new web app is deployed, guests still see its login page. The public endpoints work, but nothing in the UI calls them.

## Development

```bash
make test   # go vet + go test
```

## Deployment

See [DEPLOY.md](DEPLOY.md) for Railway.
