# Cloudflare Tunnel & Blue-Green Deployment Guide

This guide explains how to connect an existing `cloudflared` container on your VPS to the `pp_net` Docker network so traffic flows securely through Cloudflare Tunnel -> Nginx -> the active Blue/Green Go container with zero downtime.

## Traffic Flow

```text
Internet
  -> Cloudflare Edge (TLS termination & CDN)
  -> cloudflared container (on VPS, connected to pp_net)
  -> http://nginx:80 (pp-nginx container)
  -> http://app-blue:8080 OR http://app-green:8080 (active Go container)
```

## 1. Initial Stack Startup

Start Nginx and the initial `app-blue` container:

```bash
export ADMIN_EMAIL="admin@ppelectrical.co.za"
export ADMIN_PASSWORD="your-strong-password"

docker compose -f docker-compose.blue-green.yml up -d nginx app-blue
```

This creates the `pp_net` bridge network and the shared `pp_data` (SQLite) and `pp_uploads` volumes.

## 2. Connect `cloudflared` to `pp_net`

Attach your existing `cloudflared` container on the VPS to the `pp_net` network so it can resolve `nginx` by container/service name:

```bash
docker network connect pp_net <cloudflared-container>
```

Verify connectivity from inside `cloudflared`:

```bash
docker exec <cloudflared-container> wget -qO- http://nginx:80/nginx-health
# Expected output: ok
```

## 3. Configure Tunnel Ingress

If you manage your tunnel via a local config file, use [config.yml](config.yml) as your template:

- Route `ppelectrical.co.za` -> `http://nginx:80`
- Route `www.ppelectrical.co.za` -> `http://nginx:80`
- Keep the `http_status:404` catch-all rule at the end.

If you manage your tunnel via the **Cloudflare Zero Trust Dashboard** (Public Hostnames), point both `ppelectrical.co.za` and `www.ppelectrical.co.za` to Service Type `HTTP` and URL `nginx:80`.

## 4. Zero-Downtime Deployments

Whenever you pull new code on the VPS, run:

```bash
chmod +x deploy-blue-green.sh
./deploy-blue-green.sh
```

The script will:
1. Detect which container (`app-blue` or `app-green`) is currently active in `nginx/upstream.conf`.
2. Build and start the inactive container.
3. Poll `http://app-<next>:8080/healthz` up to 30 times before touching live traffic.
4. Update `nginx/upstream.conf`, validate with `nginx -t`, and run `nginx -s reload` gracefully (zero dropped connections).
5. Wait 5 seconds to drain in-flight requests, then stop the old container.
