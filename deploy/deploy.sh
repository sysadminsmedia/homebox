#!/usr/bin/env bash
# Runs on the VPS, in /srv/homebox. Expects compose.yaml.new beside it.
#   IMAGE_TAG           image tag to deploy (commit SHA)
#   ALLOW_REGISTRATION  true|false (default false)
#   BACKUP_DB           true|false (default false): copy the database before updating
#   REGISTRY_USER       if set, logs in to GHCR with the token read from stdin
set -euo pipefail
cd "$(dirname "$0")"
umask 077

: "${IMAGE_TAG:?IMAGE_TAG is required}"
ALLOW_REGISTRATION="${ALLOW_REGISTRATION:-false}"
IMAGE="${IMAGE:-ghcr.io/npe-dev/homebox}"
WAIT_TIMEOUT="${WAIT_TIMEOUT:-120}"
BACKUP_DB="${BACKUP_DB:-false}"
KEEP_BACKUPS=5
# Compose prefers exported variables over .env, which would make a rollback start
# the new image again. Keep these out of its environment.
export -n IMAGE IMAGE_TAG ALLOW_REGISTRATION
unset HBOX_AUTH_API_KEY_PEPPER
case "$ALLOW_REGISTRATION" in true|false) ;; *) echo "ALLOW_REGISTRATION must be true or false"; exit 1 ;; esac

if [ -n "${REGISTRY_USER:-}" ]; then
  trap 'docker logout ghcr.io >/dev/null 2>&1 || true' EXIT
  docker login ghcr.io -u "$REGISTRY_USER" --password-stdin
fi

env_value() { [ -f .env ] && sed -n "s/^$1=//p" .env | tail -1 || true; }

# Made once and then kept: changing it invalidates every API key.
PEPPER="$(env_value HBOX_AUTH_API_KEY_PEPPER)"
[ -n "$PEPPER" ] || PEPPER="$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')"
PREV_TAG="$(env_value IMAGE_TAG)"

cat > .env.new <<EOF
IMAGE=$IMAGE
IMAGE_TAG=$IMAGE_TAG
ALLOW_REGISTRATION=$ALLOW_REGISTRATION
HBOX_AUTH_API_KEY_PEPPER=$PEPPER
EOF

echo "→ Pulling $IMAGE:$IMAGE_TAG (the old version keeps serving)"
docker compose --env-file .env.new -f compose.yaml.new config -q
docker compose --env-file .env.new -f compose.yaml.new pull -q

mkdir -p data
if [ "$BACKUP_DB" = true ]; then mkdir -p backups; fi
# The app writes its files as root, so file work goes through a container.
as_root() {
  docker run --rm --network none -v "$PWD/data:/data" -v "$PWD/backups:/backups" \
    --entrypoint sh "$IMAGE:$IMAGE_TAG" -c "$1"
}

BACKUP=""
UPDATE=false
if [ -f .env ] && [ -f compose.yaml ]; then UPDATE=true; fi

rollback() {
  trap - ERR
  echo "✗ Deploy failed. Last logs:"
  docker compose logs --tail 40 || true
  if [ "$UPDATE" != true ]; then
    echo "First install: nothing to roll back to."
    exit 1
  fi
  echo "→ Rolling back to $PREV_TAG"
  docker compose stop || true
  if [ -n "$BACKUP" ]; then
    # Migrations only go forward: the old version needs its old database.
    docker run --rm --network none -v "$PWD/data:/data" -v "$PWD/backups:/backups" \
      --entrypoint sh "$IMAGE:$PREV_TAG" \
      -c "rm -f /data/homebox.db /data/homebox.db-wal /data/homebox.db-shm && cp -p /backups/$BACKUP/homebox.db* /data/"
  fi
  if [ -f .env.prev ]; then cp .env.prev .env; fi
  if [ -f compose.yaml.prev ]; then cp compose.yaml.prev compose.yaml; fi
  docker compose up -d --wait --wait-timeout "$WAIT_TIMEOUT"
  echo "✓ $PREV_TAG is serving again"
  exit 1
}

if [ "$UPDATE" = true ]; then
  cp .env .env.prev
  cp compose.yaml compose.yaml.prev
  trap rollback ERR
  if [ "$BACKUP_DB" = true ]; then
    echo "→ Stopping and backing up the database"
    docker compose stop
    STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
    as_root "if [ -f /data/homebox.db ]; then mkdir -p /backups/$STAMP && cp -p /data/homebox.db* /backups/$STAMP/; fi"
    if [ -d "backups/$STAMP" ]; then BACKUP="$STAMP"; fi
  fi
else
  trap rollback ERR
fi

mv .env.new .env
mv compose.yaml.new compose.yaml

echo "→ Starting (waits for the healthcheck)"
docker compose up -d --wait --wait-timeout "$WAIT_TIMEOUT" --remove-orphans
trap - ERR

echo "→ Cleaning up"
if [ "$BACKUP_DB" = true ]; then
  as_root "cd /backups && ls -1d 20*Z 2>/dev/null | sort -r | tail -n +$((KEEP_BACKUPS + 1)) | xargs -r rm -rf" || true
fi
# Every deploy has its own tag, so 'image prune' would never remove old ones.
docker images "$IMAGE" --format '{{.Tag}}' | while read -r tag; do
  case "$tag" in "$IMAGE_TAG"|"$PREV_TAG"|"<none>") ;; *) docker rmi "$IMAGE:$tag" >/dev/null 2>&1 || true ;; esac
done

docker compose ps
echo "✓ Homebox $IMAGE_TAG deployed"
