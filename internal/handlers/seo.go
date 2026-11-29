package handlers

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"net/http"
	"strings"

	"p3_website/internal/database"
)

func sanitizeHost(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == ':' {
			b.WriteRune(r)
		}
	}
	res := b.String()
	if res == "" {
		return "localhost:8080"
	}
	return res
}

func requestBaseURL(r *http.Request) string {
	scheme := "http"
	if isHTTPS(r) {
		scheme = "https"
	}
	host := sanitizeHost(r.Host)
	return scheme + "://" + host
}

func HandleRobotsTxt(w http.ResponseWriter, r *http.Request) {
	baseURL := html.EscapeString(requestBaseURL(r))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	body := fmt.Sprintf("User-agent: *\nAllow: /\nDisallow: /admin/\n\nSitemap: %s/sitemap.xml\n", baseURL)
	_, _ = w.Write([]byte(body))
}

type sitemapURLSet struct {
	XMLName xml.Name     `xml:"urlset"`
	Xmlns   string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

type sitemapURL struct {
	Loc string `xml:"loc"`
}

func HandleSitemapXML(w http.ResponseWriter, r *http.Request) {
	baseURL := requestBaseURL(r)
	staticPaths := []string{
		"/",
		"/about",
		"/privacy-policy",
		"/cookie-policy",
		"/shop",
		"/portfolio",
		"/custom-db",
		"/bookings",
		"/quotes",
		"/portal",
	}

	var urls []sitemapURL
	for _, p := range staticPaths {
		urls = append(urls, sitemapURL{Loc: baseURL + p})
	}

	if prodRows, err := database.DB.Query("SELECT id, COALESCE(slug, '') FROM products ORDER BY id DESC"); err == nil {
		for prodRows.Next() {
			var id int
			var slug string
			if err := prodRows.Scan(&id, &slug); err == nil {
				path := strings.TrimSpace(slug)
				if path == "" {
					path = fmt.Sprintf("%d", id)
				}
				urls = append(urls, sitemapURL{Loc: baseURL + "/product/" + path})
			}
		}
		_ = prodRows.Close()
	}

	if portRows, err := database.DB.Query("SELECT id, COALESCE(slug, '') FROM portfolio_items ORDER BY id DESC"); err == nil {
		for portRows.Next() {
			var id int
			var slug string
			if err := portRows.Scan(&id, &slug); err == nil {
				path := strings.TrimSpace(slug)
				if path == "" {
					path = fmt.Sprintf("%d", id)
				}
				urls = append(urls, sitemapURL{Loc: baseURL + "/portfolio/" + path})
			}
		}
		_ = portRows.Close()
	}

	urlSet := sitemapURLSet{
		Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9",
		URLs:  urls,
	}

	out, err := xml.MarshalIndent(urlSet, "", "  ")
	if err != nil {
		http.Error(w, "Failed to generate sitemap", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write([]byte(xml.Header))
	_, _ = w.Write(out)
}

func HandleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if database.DB == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "error"})
		return
	}
	if err := database.DB.PingContext(r.Context()); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "error"})
		return
	}
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func HandlePrivacyPolicy(w http.ResponseWriter, r *http.Request) {
	Render(w, r, "privacy_policy.html", nil, "privacy", "Privacy Policy & POPIA Notice — PP Electrical & Maintenance")
}

func HandleCookiePolicy(w http.ResponseWriter, r *http.Request) {
	Render(w, r, "cookie_policy.html", nil, "cookies", "Cookie & Data Collection Policy — PP Electrical & Maintenance")
}
