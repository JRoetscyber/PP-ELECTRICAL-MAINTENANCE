package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"p3_website/internal/database"
	"p3_website/internal/handlers"
	catalogsync "p3_website/internal/sync"
	"p3_website/internal/templates"
)

func resolvePort() int {
	raw := strings.TrimSpace(os.Getenv("PORT"))
	if raw == "" {
		return 8080
	}
	p, err := strconv.Atoi(raw)
	if err != nil || p < 1 || p > 65535 {
		return 8080
	}
	return p
}

func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline' https://challenges.cloudflare.com; style-src 'self' 'unsafe-inline'; img-src 'self' data: https:; font-src 'self' data:; frame-src 'self' https://challenges.cloudflare.com;")
		next.ServeHTTP(w, r)
	})
}

func csrfOriginMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}

		if r.Host == "" {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}

		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || !strings.EqualFold(u.Host, r.Host) {
				// #nosec G706 -- diagnostic log for CSRF origin mismatch
				log.Printf("CSRF blocked: origin=%q host=%q path=%s", origin, r.Host, r.URL.Path)
				http.Error(w, "Forbidden: invalid origin", http.StatusForbidden)
				return
			}
		} else if referer := r.Header.Get("Referer"); referer != "" {
			u, err := url.Parse(referer)
			if err != nil || !strings.EqualFold(u.Host, r.Host) {
				// #nosec G706 -- diagnostic log for CSRF referer mismatch
				log.Printf("CSRF blocked: referer=%q host=%q path=%s", referer, r.Host, r.URL.Path)
				http.Error(w, "Forbidden: invalid referer", http.StatusForbidden)
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

type rateLimitEntry struct {
	count   int
	resetAt time.Time
}

type ipRateLimiter struct {
	mu      sync.Mutex
	entries map[string]*rateLimitEntry
	limit   int
	window  time.Duration
}

func newIPRateLimiter(limit int, window time.Duration) *ipRateLimiter {
	return &ipRateLimiter{
		entries: make(map[string]*rateLimitEntry),
		limit:   limit,
		window:  window,
	}
}

func (rl *ipRateLimiter) allow(ip string) bool {
	now := time.Now()
	rl.mu.Lock()
	defer rl.mu.Unlock()

	if len(rl.entries) > 1000 {
		for k, v := range rl.entries {
			if now.After(v.resetAt) {
				delete(rl.entries, k)
			}
		}
	}

	entry, ok := rl.entries[ip]
	if !ok || now.After(entry.resetAt) {
		rl.entries[ip] = &rateLimitEntry{
			count:   1,
			resetAt: now.Add(rl.window),
		}
		return true
	}

	if entry.count >= rl.limit {
		return false
	}
	entry.count++
	return true
}

func clientIP(r *http.Request) string {
	remote := r.RemoteAddr
	if host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr)); err == nil && host != "" {
		remote = host
	}

	// Behind Cloudflare/nginx the TCP peer is a private proxy address, so every visitor would share
	// one rate-limit bucket. Only trust forwarded headers when the direct peer is a private/loopback proxy.
	if ip := net.ParseIP(remote); ip != nil && (ip.IsPrivate() || ip.IsLoopback()) {
		if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" && net.ParseIP(cf) != nil {
			return cf
		}
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			first := strings.TrimSpace(strings.Split(xff, ",")[0])
			if net.ParseIP(first) != nil {
				return first
			}
		}
	}
	return remote
}

func rateLimitLogin(rl *ipRateLimiter, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			if !rl.allow(clientIP(r)) {
				http.Error(w, "Too many login attempts. Please try again later.", http.StatusTooManyRequests)
				return
			}
		}
		next(w, r)
	}
}

func main() {
	syncNow := flag.Bool("sync-keyelectric", false, "Run Key Electrical catalog sync once and exit")
	flag.Parse()

	port := resolvePort()

	// 1. Initialize SQLite Database
	dbPath := filepath.Join("data", "ppelectrical.db")
	db, err := database.InitDB(dbPath)
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer db.Close()
	log.Printf("Connected to SQLite database at: %s", dbPath)

	if *syncNow {
		if err := catalogsync.RunKeyElectricSync(context.Background()); err != nil {
			log.Fatalf("Key Electrical sync failed: %v", err)
		}
		return
	}

	// Start daily Key Electrical supplier sync if enabled via KEY_ELECTRIC_SYNC_ENABLED=true
	catalogsync.StartDailyScheduler(context.Background())
	catalogsync.StartImageURLBackfill(context.Background())

	// 2. Initialize HTML Templates
	if err := templates.InitTemplates(); err != nil {
		log.Fatalf("Failed to parse templates: %v", err)
	}
	log.Println("HTML templates initialized successfully")

	// 3. Setup Router
	mux := http.NewServeMux()

	// Static & Uploaded assets
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("static"))))
	mux.Handle("/uploads/", http.StripPrefix("/uploads/", http.FileServer(http.Dir("uploads"))))

	// Public Home, About & Legal Pages
	mux.HandleFunc("/", handlers.HandleHome)
	mux.HandleFunc("/about", handlers.HandleAbout)
	mux.HandleFunc("/privacy-policy", handlers.HandlePrivacyPolicy)
	mux.HandleFunc("/cookie-policy", handlers.HandleCookiePolicy)

	// SEO & Healthcheck
	mux.HandleFunc("/robots.txt", handlers.HandleRobotsTxt)
	mux.HandleFunc("/sitemap.xml", handlers.HandleSitemapXML)
	mux.HandleFunc("/healthz", handlers.HandleHealthz)

	// Public Shop & Product Details
	mux.HandleFunc("/shop", handlers.HandleShop)
	mux.HandleFunc("/shop/products", handlers.HandleShopProductsPartial)
	mux.HandleFunc("/product/", handlers.HandleProductDetail)

	// Portfolio & Completed Projects
	mux.HandleFunc("/portfolio", handlers.HandlePortfolio)
	mux.HandleFunc("/portfolio/", handlers.HandlePortfolioDetail)

	// Cart & EFT Orders
	mux.HandleFunc("/cart", handlers.HandleViewCart)
	mux.HandleFunc("/cart/add", handlers.HandleAddToCart)
	mux.HandleFunc("/cart/update", handlers.HandleUpdateCartQty)
	mux.HandleFunc("/cart/remove", handlers.HandleRemoveFromCart)
	mux.HandleFunc("/cart/shipping", handlers.HandleCartShipping)
	mux.HandleFunc("/cart/checkout", handlers.HandleCheckoutEFT)

	// Custom DB Requests
	mux.HandleFunc("/custom-db", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			handlers.HandleSubmitCustomDB(w, r)
			return
		}
		handlers.HandleCustomDB(w, r)
	})

	// Universal Quote Builder
	mux.HandleFunc("/quotes", handlers.HandleQuotes)
	mux.HandleFunc("/quotes/save", handlers.HandleSaveQuote)
	mux.HandleFunc("/quotes/preview", handlers.HandlePreviewQuote)
	mux.HandleFunc("/quotes/accept", handlers.HandleAcceptQuote)
	mux.HandleFunc("/quotes/convert", handlers.HandleConvertQuoteToInvoice)
	mux.HandleFunc("/quotes/delete", handlers.HandleDeleteQuote)

	// Invoices & Payments
	mux.HandleFunc("/invoices", handlers.HandleInvoices)
	mux.HandleFunc("/invoices/preview", handlers.HandlePreviewInvoice)
	mux.HandleFunc("/invoices/due-date", handlers.HandleSetInvoiceDueDate)
	mux.HandleFunc("/invoices/payment", handlers.HandleRecordPayment)

	// Bookings & Appointments
	mux.HandleFunc("/bookings", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			handlers.HandleCreateBooking(w, r)
			return
		}
		handlers.HandleBookings(w, r)
	})

	// Certificates of Compliance (COCs)
	mux.HandleFunc("/cocs", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			handlers.HandleSaveCOC(w, r)
			return
		}
		handlers.HandleCOCs(w, r)
	})
	mux.HandleFunc("/cocs/save", handlers.HandleSaveCOC)
	mux.HandleFunc("/cocs/download", handlers.HandleDownloadCOCFile)
	mux.HandleFunc("/cocs/delete", handlers.HandleDeleteCOC)

	// Customer Portal
	mux.HandleFunc("/portal", handlers.HandlePortal)
	mux.HandleFunc("/portal/search", handlers.HandlePortalSearch)

	// Admin / Store Manager Authentication
	loginLimiter := newIPRateLimiter(10, time.Minute)
	mux.HandleFunc("/admin/login", rateLimitLogin(loginLimiter, handlers.HandleLogin))
	mux.HandleFunc("/admin/logout", handlers.HandleLogout)

	// Admin Protected Routes
	mux.HandleFunc("/admin", handlers.RequireAdmin(handlers.HandleAdminDashboard))
	mux.HandleFunc("/admin/products/save", handlers.RequireAdmin(handlers.HandleAdminSaveProduct))
	mux.HandleFunc("/admin/products/delete", handlers.RequireAdmin(handlers.HandleAdminDeleteProduct))
	mux.HandleFunc("/admin/sync-keyelectric", handlers.RequireAdmin(handlers.HandleAdminSyncKeyElectric))
	mux.HandleFunc("/admin/orders", handlers.RequireAdmin(handlers.HandleAdminOrders))
	mux.HandleFunc("/admin/orders/status", handlers.RequireAdmin(handlers.HandleAdminUpdateOrderStatus))
	mux.HandleFunc("/admin/bookings", handlers.RequireAdmin(handlers.HandleAdminBookings))
	mux.HandleFunc("/admin/bookings/status", handlers.RequireAdmin(handlers.HandleUpdateBookingStatus))
	mux.HandleFunc("/admin/bookings/delete", handlers.RequireAdmin(handlers.HandleDeleteBooking))
	mux.HandleFunc("/admin/db-requests", handlers.RequireAdmin(handlers.HandleAdminDBRequests))
	mux.HandleFunc("/admin/db-requests/status", handlers.RequireAdmin(handlers.HandleAdminDBRequestStatus))
	mux.HandleFunc("/admin/db-requests/download", handlers.RequireAdmin(handlers.HandleDownloadDBFile))
	mux.HandleFunc("/admin/portfolio", handlers.RequireAdmin(handlers.HandleAdminPortfolio))
	mux.HandleFunc("/admin/portfolio/save", handlers.RequireAdmin(handlers.HandleAdminSavePortfolio))
	mux.HandleFunc("/admin/portfolio/delete", handlers.RequireAdmin(handlers.HandleAdminDeletePortfolio))
	mux.HandleFunc("/admin/cms", handlers.RequireAdmin(handlers.HandleAdminCMS))
	mux.HandleFunc("/admin/cms/save", handlers.RequireAdmin(handlers.HandleAdminSaveCMS))

	addr := fmt.Sprintf(":%d", port)
	log.Printf("==================================================")
	log.Printf("PP Electrical & Maintenance Server Started")
	log.Printf("   URL: http://localhost:%d", port)
	log.Printf("   Store: http://localhost:%d/shop", port)
	log.Printf("   Admin: http://localhost:%d/admin", port)
	log.Printf("==================================================")

	handler := securityHeadersMiddleware(csrfOriginMiddleware(mux))
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("Server stopped: %v", err)
	}
}
