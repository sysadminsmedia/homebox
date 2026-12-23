# Deploying this fork

The `production` branch is upstream's stable release (v0.27.1) plus our changes. A push to it that touches the app or `deploy/` builds the image on GitHub, pushes it to
`ghcr.io/npe-dev/homebox:<commit>`, and runs `deploy.sh` in `/srv/homebox` on the VPS.
`deploy.sh` pulls the image and starts the new version. If it doesn't become healthy, the
previous version comes back and the workflow fails.

**Database backups are off.** A rollback restores the app, not the database, so it may not work
after an update that changed the database. To copy the database before each update (last 5 kept,
in `/srv/homebox/backups`), add `BACKUP_DB='true'` beside `IMAGE_TAG=` in the workflow's Deploy step.

## One-time setup

1. On the VPS: `sudo mkdir -p /srv/homebox && sudo chown <deploy user>: /srv/homebox`
2. In GitHub, Settings → Environments → `production-managed-vps`:

   | Secret | Value |
   |---|---|
   | `VPS_HOST` | server hostname or IP |
   | `VPS_USER` | deploy user (can write `/srv/homebox` and run docker) |
   | `VPS_SSH_KEY` | private key for that user, no passphrase |
   | `VPS_KNOWN_HOSTS` | output of `ssh-keyscan -t ed25519 <host>` |
   | `VPS_PORT` | optional, defaults to 22 |

   Variable `ALLOW_REGISTRATION`: `true` for the first deploy only.
3. Push `production`, make it the default branch (Settings → General) so "Run workflow" shows up,
   and enable workflows in the Actions tab. Keep our changes off `main`: upstream's own
   publishing workflows run on pushes there.
4. DNS record for the domain → VPS. In Nginx Proxy Manager: forward to `http`, `homebox_app`,
   port `7745`; Websockets Support on; Let's Encrypt, Force SSL, HTTP/2, HSTS.
5. Deploy, create your account, set `ALLOW_REGISTRATION` to `false`, and run the workflow again.

Print QR labels only from the final `https://` address: they contain it.

## On the VPS

```
/srv/homebox/
  compose.yaml, deploy.sh   # written by the workflow
  .env                      # written by deploy.sh; holds the API key secret
  data/                     # database and attachments
```

There is no automatic backup: copy `data/` off the server regularly.

## Getting upstream updates

Merge release tags, not upstream's `main` (unreleased code):

```sh
git remote add upstream https://github.com/sysadminsmedia/homebox.git   # once
git switch production
git fetch upstream tag vX.Y.Z --no-tags
git merge vX.Y.Z
git push   # deploys
```

Copy `/srv/homebox/data` first: releases often change the database, and that can't be undone.
