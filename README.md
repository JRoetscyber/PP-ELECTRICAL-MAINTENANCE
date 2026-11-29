# PP Electrical & Maintenance — Go + HTMX Web Application

High-performance, mobile-responsive web platform for **PP Electrical & Maintenance**, built with Go (`net/http` + `html/template` + `embed.FS`), HTMX, and embedded SQLite (`modernc.org/sqlite` in WAL mode).

## Features
- **Landing & About Pages:** Dark glassmorphic UI, full CMS (`/admin/cms`), services, testimonials, and About page (`/about`).
- **E-Commerce Shop & PUDO Shipping:** Product catalog (`/shop`), SEO slugs (`/product/{slug}`), live HTMX cart (`/cart`), PUDO Locker-to-Door / Locker-to-Locker / Workshop Collection smart shipping calculator, and Capitec EFT checkout.
- **Portfolio & Lead Funnel:** Case studies (`/portfolio`, `/portfolio/{slug}`) funneling into the Quote Builder.
- **Engineering & Operations:** Universal Quote Builder (`/quotes` with 15% VAT), Invoicing (`/invoices`), Custom DB Board Configurator (`/custom-db` with schematic upload), Bookings (`/bookings`), Certificates of Compliance (`/cocs`), and Customer Portal (`/portal`).
- **Auto WebP Uploads:** Product, portfolio, hero, and about images are automatically validated, downscaled, and converted to `.webp`.
- **SEO & POPIA Compliance:** Dynamic `/sitemap.xml` & `/robots.txt`, JSON-LD structured data, `/privacy-policy` (POPIA Act 4 of 2013), and `/cookie-policy`.

## Configuration & Running Locally
1. Copy `.env.example` to `.env` and set your admin passwords and Capitec EFT banking details.
2. Build and run:
   ```bash
   go build -o server ./cmd/server
   ./server
   ```

## Zero-Downtime Blue-Green Deployment (Docker + Nginx + Cloudflare Tunnel)
See `cloudflared/README.md` and `deploy-blue-green.sh`.
