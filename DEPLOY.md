# Deployment Guide: Railway

This monorepo contains a Go backend API and a Next.js frontend. Deploy both to Railway.

## Setup

1. **Sign up** at [railway.app](https://railway.app) and connect your GitHub account
2. **Create a new project** from your `oscarprdev/my-skills-directory` repo
3. Railway auto-detects `docker-compose.yml` and creates two services: `api` and `web`

## Configure Environment

In Railway dashboard, set these variables:

**For the `api` service:**
- `GITHUB_TOKEN`: (optional, for higher GitHub rate limits and private repo access)

**For the `web` service:**
- `NEXT_PUBLIC_API_URL`: `https://api-prod.railway.app` (replace with your actual api domain)

Railway assigns domains like `api-prod.railway.app` and `web-prod.railway.app` automatically.

## After Deployment

- **Frontend:** Visit `https://web-prod.railway.app`
- **API:** Available at `https://api-prod.railway.app/api/skills` (etc.)

## Environment Variables Reference

### Backend (Go)
- `ANTHROPIC_API_KEY` – Claude API key (required to enable creator)
- `PORT` – Server port (default: `8787`)
- `API_BASE_URL` – Public base URL for install commands (default: `http://localhost:8787`)
- `LOG_LEVEL` – `debug`, `info`, or `error` (default: `info`)

### Frontend (Next.js)
- `NEXT_PUBLIC_API_URL` – Backend URL (default: `http://localhost:8787`)

## Updating

After pushing to GitHub, Railway will automatically redeploy both services.

### Adding or updating skills

1. Import a skill in the UI (from GitHub or by uploading a folder)
2. Commit and push:
   ```bash
   git add skills/
   git commit -m "add: skill-name"
   git push origin main
   ```
3. Railway redeploys the backend with the new skill files

## Troubleshooting

- **Backend won't build:** Ensure `go.mod` has the correct Go version and toolchain is pinned
- **Frontend 502 error:** Check that `NEXT_PUBLIC_API_URL` matches the backend's actual deployed domain
- **Skills not showing:** Backend expects `skills/` folder with `.catalog.json` and skill folders inside
