#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

COMPOSE_FILE="docker-compose.blue-green.yml"
UPSTREAM_CONF="nginx/upstream.conf"
NGINX_CONTAINER="pp-nginx"
MAX_RETRIES=30
RETRY_INTERVAL=1
DRAIN_SECONDS=5

log() {
    printf '[%s] %s\n' "$(date '+%Y-%m-%d %H:%M:%S')" "$*"
}

die() {
    log "ERROR: $*" >&2
    exit 1
}

# 1. Detect currently active upstream
if [[ ! -f "$UPSTREAM_CONF" ]]; then
    die "Missing $UPSTREAM_CONF"
fi

if grep -qE 'server[[:space:]]+app-blue:8080' "$UPSTREAM_CONF"; then
    CURRENT="app-blue"
    NEXT="app-green"
elif grep -qE 'server[[:space:]]+app-green:8080' "$UPSTREAM_CONF"; then
    CURRENT="app-green"
    NEXT="app-blue"
else
    die "Could not determine active upstream (app-blue or app-green) in $UPSTREAM_CONF"
fi

log "Active upstream: $CURRENT -> Deploying to: $NEXT"

# Ensure Nginx is running before we probe the new container over pp_net
docker compose -f "$COMPOSE_FILE" up -d nginx

# 2. Build the new Docker image
log "Building image for $NEXT..."
docker compose -f "$COMPOSE_FILE" build "$NEXT"

# 3. Start the inactive container
log "Starting $NEXT..."
docker compose -f "$COMPOSE_FILE" up -d --no-deps "$NEXT"

# 4. Poll healthcheck from inside pp_net
log "Waiting for http://${NEXT}:8080/healthz to become healthy (max ${MAX_RETRIES} attempts)..."
HEALTHY=false
for ((i = 1; i <= MAX_RETRIES; i++)); do
    if docker exec "$NGINX_CONTAINER" wget -qO- "http://${NEXT}:8080/healthz" >/dev/null 2>&1; then
        HEALTHY=true
        log "$NEXT passed healthcheck on attempt ${i}/${MAX_RETRIES}."
        break
    fi
    sleep "$RETRY_INTERVAL"
done

if [[ "$HEALTHY" != "true" ]]; then
    log "Healthcheck failed for $NEXT after ${MAX_RETRIES} attempts. Stopping $NEXT and aborting."
    docker compose -f "$COMPOSE_FILE" stop "$NEXT" || true
    die "Deployment aborted; live traffic on $CURRENT was not affected."
fi

# 5. Update nginx/upstream.conf (preserving inode for bind mount) and reload Nginx
BACKUP_CONF="$(mktemp)"
TMP_CONF="$(mktemp)"
trap 'rm -f "$BACKUP_CONF" "$TMP_CONF"' EXIT

cp "$UPSTREAM_CONF" "$BACKUP_CONF"
cat > "$TMP_CONF" <<EOF
# Active upstream for PP Electrical & Maintenance zero-downtime Blue-Green deployment.
# deploy-blue-green.sh automatically swaps between app-blue:8080 and app-green:8080,
# validates with \`nginx -t\`, and runs \`nginx -s reload\`.

upstream pp_backend {
    server ${NEXT}:8080 max_fails=3 fail_timeout=10s;
}
EOF

cp "$TMP_CONF" "$UPSTREAM_CONF"

log "Validating Nginx configuration..."
if ! docker exec "$NGINX_CONTAINER" nginx -t; then
    log "nginx -t failed! Rolling back $UPSTREAM_CONF to $CURRENT..."
    cp "$BACKUP_CONF" "$UPSTREAM_CONF"
    docker compose -f "$COMPOSE_FILE" stop "$NEXT" || true
    die "Nginx config validation failed; rolled back to $CURRENT."
fi

log "Reloading Nginx gracefully..."
docker exec "$NGINX_CONTAINER" nginx -s reload

# 6. Drain connections and stop the old container
log "Traffic switched to $NEXT. Waiting ${DRAIN_SECONDS}s to drain connections from $CURRENT..."
sleep "$DRAIN_SECONDS"

log "Stopping old container $CURRENT..."
docker compose -f "$COMPOSE_FILE" stop "$CURRENT"

log "Blue-Green deployment complete! Active upstream is now $NEXT."
