# Production Deployment Guide — PP Electrical & Maintenance

This guide walks through deploying **PP Electrical & Maintenance** on a Linux VPS with **Docker**, **Nginx**, **Zero-Downtime Blue-Green Deployments**, and **Cloudflare Tunnel**.

---

## Architecture Overview

```text
Internet (HTTPS)
   │
   ▼
Cloudflare Edge ──▶ cloudflared (VPS container on `pp_net`)
                         │
                         ▼
                    pp-nginx (:80)
                     ├──▶ pp-app-blue (:8080)   [Active or Standby]
                     └──▶ pp-app-green (:8080)  [Active or Standby]
                              │
                              ├── /app/data    (shared volume: pp_data -> SQLite WAL)
                              └── /app/uploads (shared volume: pp_uploads -> WebP photos & DB drawings)
```

---

## 1. VPS Prerequisites

- Ubuntu 22.04 / 24.04 or Debian 12 VPS
- Docker Engine & Docker Compose v2 (`docker compose version`)
- `git`
- A running `cloudflared` container (or host daemon) on the VPS

---

## 2. Clone the Repository & Configure `.env`

```bash
git clone https://github.com/JRoetscyber/PP-ELECTRICAL-MAINTENANCE.git
cd PP-ELECTRICAL-MAINTENANCE
cp .env.example .env
chmod 600 .env
nano .env
```

Fill in your production values in `.env`:

```env
PORT=8080

# Admin Accounts (use strong unique passwords)
ADMIN_EMAIL=admin@ppelectrical.local
ADMIN_PASSWORD=your-strong-pedrie-password
JONATHAN_ADMIN_PASSWORD=your-strong-jonathan-password

# Business & Capitec EFT Details (shown on Quotes, Invoices & Shop Checkout)
BUSINESS_PHONE=082 610 1136
BUSINESS_EMAIL=pedrieelectrical@gmail.com
BUSINESS_ADDRESS=Nigel, Gauteng, South Africa
BUSINESS_AREA=Nigel, Gauteng • South Africa
BANK_NAME=Capitec
BANK_ACCOUNT_HOLDER=YOUR ACCOUNT HOLDER NAME
BANK_ACCOUNT_TYPE=Main Account
BANK_ACCOUNT_NUMBER=YOUR_ACCOUNT_NUMBER
BANK_BRANCH_CODE=470010
BANK_SWIFT_BIC=CABLZAJJ
```

> **Important:** Never commit `.env` to Git (it is already ignored in `.gitignore`).

---

## 3. Initial Startup (Blue + Nginx)

Start `nginx` and `app-blue` (default active upstream in `nginx/upstream.conf`):

```bash
docker compose -f docker-compose.blue-green.yml up -d --build
```

Verify both containers are healthy:

```bash
docker ps
docker exec pp-nginx wget -qO- http://app-blue:8080/healthz
# Expected: {"status":"ok"}
```

---

## 4. Connect Cloudflare Tunnel (`cloudflared`)

### Option A: `cloudflared` Running as a Docker Container on the Same VPS

1. Connect your existing `cloudflared` container to the `pp_net` Docker network:
   ```bash
   docker network connect pp_net <your-cloudflared-container-name>
   ```
2. In your Cloudflare Zero Trust dashboard (or `cloudflared/config.yml`), point your public hostnames to Nginx over the Docker network:
   ```yaml
   ingress:
     - hostname: ppelectrical.co.za
       service: http://nginx:80
     - hostname: www.ppelectrical.co.za
       service: http://nginx:80
     - service: http_status:404
   ```
3. Ensure **HTTPS / Always Use HTTPS** is enabled in Cloudflare SSL/TLS settings (Full). Cloudflare automatically passes `X-Forwarded-Proto: https` through Nginx to Go so `Secure` cookies and `https://` sitemaps work seamlessly.

### Option B: `cloudflared` Running Directly on the VPS Host
Expose Nginx on localhost only in `docker-compose.blue-green.yml`:
```yaml
ports:
  - "127.0.0.1:8088:80"
```
Then point your Cloudflare Tunnel ingress to `http://127.0.0.1:8088`.

---

## 5. Zero-Downtime Blue-Green Updates

Whenever you push new code and want to deploy with **zero dropped connections**:

```bash
git pull origin main
chmod +x deploy-blue-green.sh
./deploy-blue-green.sh
```

What `deploy-blue-green.sh` does automatically:
1. Reads `nginx/upstream.conf` to detect the active container (`app-blue` or `app-green`).
2. Builds the new Docker image for the **inactive** container.
3. Starts the inactive container (`pp-app-green` or `pp-app-blue`).
4. Polls `http://app-<next>:8080/healthz` from inside `pp_net` up to 30 times.
   - If the healthcheck fails, it stops the new container and aborts — **live traffic is untouched**.
5. Updates `nginx/upstream.conf` in-place, runs `nginx -t` (auto-rolling back if invalid), and executes `nginx -s reload` for graceful zero-downtime switching.
6. Waits 5 seconds for in-flight requests to drain, then stops the old container.

---

## 6. Backups (SQLite Database & WebP Uploads)

Both `app-blue` and `app-green` share persistent Docker volumes `pp_data` (`/app/data/ppelectrical.db`) and `pp_uploads` (`/app/uploads`).

Example nightly backup cron (`crontab -e`):

```bash
0 2 * * * mkdir -p /root/backups && docker run --rm -v pp_data:/data -v /root/backups:/backup alpine sh -c "cp /data/ppelectrical.db /backup/ppelectrical_\$(date +\%F).db" && tar -czf /root/backups/uploads_\$(date +\%F).tar.gz -C /var/lib/docker/volumes/pp_uploads/_data .
```

---

## 7. Quick Operations & Troubleshooting

- **View live logs:**
  ```bash
  docker logs -f pp-app-blue   # or pp-app-green
  docker logs -f pp-nginx
  ```
- **Check active Blue/Green slot:**
  ```bash
  cat nginx/upstream.conf
  ```
- **Verify SEO & Health endpoints:**
  ```bash
  curl -I https://ppelectrical.co.za/healthz
  curl -I https://ppelectrical.co.za/sitemap.xml
  curl -I https://ppelectrical.co.za/robots.txt
  ```
