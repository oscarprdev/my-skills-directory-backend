# Deployment Guide

Backend deploys to Railway. Frontend deploys to Vercel.

## Backend (Railway)

1. Sign up at [railway.app](https://railway.app) and connect your GitHub account
2. Create a new project from your repo
3. Create a service from `backend/` directory
4. Railway finds `backend/railway.json` and uses `Dockerfile.backend`
5. Set env: `GITHUB_TOKEN` (optional, for higher GitHub rate limits and private repo access)
6. Deploy

Railway assigns a domain like `api-prod.railway.app`.

## Frontend (Vercel)

1. Sign up at [vercel.com](https://vercel.com) and connect your GitHub account
2. Create a new project from your repo
3. Set **Root Directory** to `web/`
4. Set env: `NEXT_PUBLIC_API_URL` → your Railway backend domain (e.g., `https://api-prod.railway.app`)
5. Deploy

Vercel assigns a domain like `my-skills-directory.vercel.app`.

## After Deployment

- **Frontend:** Visit your Vercel domain
- **API:** Available at your Railway domain (e.g., `https://api-prod.railway.app/api/skills`)

## Environment Variables Reference

### Backend (Go)
- `GITHUB_TOKEN` – Optional. Raises GitHub rate limit and allows private repo access
- `PORT` – Server port (default: `8787`)
- `PUBLIC_URL` – Base URL baked into install commands (default: `http://localhost:8787`)
- `SKILLS_DIR` – Skill folder (default: `../skills`)
- `CATALOG_PATH` – Catalog file (default: `$SKILLS_DIR/.catalog.json`)
- `ALLOWED_ORIGIN` – CORS origins for the UI (comma separated, default: `http://localhost:3000`)

### Frontend (Next.js)
- `NEXT_PUBLIC_API_URL` – Backend URL (required on Vercel, so frontend knows where to call)

## Updating

**Backend:** Push to `main` → Railway auto-redeploys

**Frontend:** Push to `main` → Vercel auto-redeploys

**Skills:** Commit `skills/` folder and push → Railway redeploys with new skills:
```bash
git add skills/
git commit -m "add: skill-name"
git push origin main
```

## Troubleshooting

- **Backend won't build:** Ensure `go.mod` has correct Go version pinned
- **Frontend 502 error:** Check that `NEXT_PUBLIC_API_URL` matches your Railway backend domain exactly
- **Skills not showing:** Backend expects `skills/` folder with `.catalog.json` and skill subdirectories
- **Frontend can't reach API:** Verify `NEXT_PUBLIC_API_URL` is set in Vercel environment
