# Deployment Guide

The API deploys to Railway from the `Dockerfile` at the repo root. The UI deploys separately from the `my-skills-directory` repo (Vercel).

## Railway

1. Create a project from this repo
2. Leave **Root Directory** empty and let Railway pick up the `Dockerfile`
3. Set env:
   - `PUBLIC_URL` – your Railway domain, e.g. `https://my-skills-directory-production.up.railway.app`
   - `ALLOWED_ORIGIN` – the UI origin, e.g. `https://my-skills-directory.vercel.app` (comma separated for several)
   - `GITHUB_TOKEN` – optional, higher GitHub rate limit and private repo access
4. Deploy

Railway injects `PORT`. `SKILLS_DIR` and `DATA_DIR` default to `./skills` and `./.data` inside `/app`, so they need no value.

## Updating

Push to `main` → Railway rebuilds the image. Skills travel in the image, so adding one is a commit:

```bash
git add skills/
git commit -m "feat(skills): add skill-name"
git push origin main
```

## Troubleshooting

- **Build fails on `COPY skills`:** Root Directory is set. Clear it, the context must be the repo root.
- **UI says "Cannot reach the API" only for writes:** `ALLOWED_ORIGIN` does not match the UI origin exactly (scheme, host, no trailing slash) or the service was not redeployed after setting it. Check with `curl -si -X OPTIONS https://<api>/api/skills/x/meta -H "Origin: https://<ui>" -H "Access-Control-Request-Method: PATCH" | grep -i access-control`.
- **Install commands point at localhost:** `PUBLIC_URL` is unset.
