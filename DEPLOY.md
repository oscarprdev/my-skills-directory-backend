# Deployment Guide

The API deploys to Railway from the `Dockerfile` at the repo root. The UI deploys separately from the `my-skills-directory` repo (Vercel).

## Railway

1. Create a project from this repo
2. Leave **Root Directory** empty and let Railway pick up the `Dockerfile`
3. Set env:
   - `PUBLIC_URL` – your Railway domain, e.g. `https://my-skills-directory-production.up.railway.app`
   - `ALLOWED_ORIGIN` – the UI origin, e.g. `https://my-skills-directory.vercel.app` (comma separated for several)
   - `AUTH_URL` – Auth Manager, `https://tiny-auth-manager.vercel.app`. Without it the API is open and everyone sees the same skills
   - `AUTH_APP_ID` – optional, defaults to `my-skills-directory`
   - `OWNER_EMAIL` – your email: the account that works in the committed `skills/`. Every other user, the demo included, starts empty and private
   - `GITHUB_TOKEN` – optional, higher GitHub rate limit. Only the owner can import private repositories with it
   - `LINK_SECRET` – recommended: `openssl rand -hex 32`. Signs private install links; at least 32 characters or the server refuses to start
4. Mount a volume at `/app/.data` (see below)
5. Deploy

Railway injects `PORT`. `SKILLS_DIR` and `DATA_DIR` default to `./skills` and `./.data` inside `/app`, so they need no value.

## Before real users upload anything

1. **Volume.** Check that the service has a volume mounted at `/app/.data` (or wherever `DATA_DIR` points). The Dockerfile declares none. Without it private skills, published skills and profiles are erased on every redeploy.
2. **Owner changes made in the app.** `SKILLS_DIR` (`/app/skills`) is inside the image, so a redeploy resets it to what is in git: an import disappears and a committed skill deleted only in the app **comes back**. Remove it from git too (`git rm -r skills/<name>`), or point `SKILLS_DIR` and `CATALOG_PATH` at the volume. Removing a skill from git alone leaves any published copy visible until its publisher unpublishes it.
3. **`PUBLIC_URL`** must be the API's real public HTTPS address: every install command is built from it.
4. **Email verification.** Check that Auth Manager's production env does not have `REQUIRE_EMAIL_VERIFICATION=false`. The owner is recognised by email alone.
5. **One instance.** The published index and the catalogs are held in memory.

## Deploying this version

1. Do the checks above and set `LINK_SECRET`.
2. Deploy the API first, then the web app.
3. Replace install commands pasted in docs, dotfiles or CI: old unsigned links now answer 403. To share a skill permanently, publish it and use its public command.

## Removing published skills

Only the publisher can remove a published skill, by unpublishing it or deleting their private skill. There is no owner or admin delete.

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
- **Everyone sees the owner's skills:** `AUTH_URL` is unset, so the API runs open.
- **The owner sees an empty list:** `OWNER_EMAIL` is unset or does not match the Auth Manager email.
