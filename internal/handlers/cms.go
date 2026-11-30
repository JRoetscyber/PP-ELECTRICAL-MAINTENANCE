package handlers

import (
	"net/http"
	"strings"

	"p3_website/internal/database"
)

type CMSViewData struct {
	Contents   map[string]database.SiteContent
	ActivePage string
}

func GetSiteContentsMap() map[string]database.SiteContent {
	res := make(map[string]database.SiteContent)
	rows, err := database.DB.Query("SELECT id, key, title, value, updated_at FROM site_content")
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var sc database.SiteContent
			if err := rows.Scan(&sc.ID, &sc.Key, &sc.Title, &sc.Value, &sc.UpdatedAt); err == nil {
				res[sc.Key] = sc
			}
		}
	}
	return res
}

func HandleAdminCMS(w http.ResponseWriter, r *http.Request) {
	contents := GetSiteContentsMap()
	page := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("page")))
	data := CMSViewData{
		Contents:   contents,
		ActivePage: page,
	}

	Render(w, r, "admin_cms.html", data, "admin-cms", "Content Management System (CMS) — Admin")
}

func upsertSiteContent(key, value string) error {
	title := humanizeKey(key)
	_, err := database.DB.Exec(`INSERT INTO site_content (key, title, value, updated_at) 
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP`,
		key, title, value)
	return err
}

func humanizeKey(k string) string {
	parts := strings.Split(k, "_")
	for i, p := range parts {
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}

func HandleAdminSaveCMS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	imageFields := []string{"about_image", "hero_image"}
	for _, field := range imageFields {
		imgPath, err := SaveUploadedImage(r, field, "site")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if imgPath != "" {
			if err := upsertSiteContent(field, imgPath); err != nil {
				http.Error(w, "Failed to save "+field+": "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
	}

	keys := []string{
		// Header & Contact
		"announcement",
		"tagline",
		"business_area",
		"emergency_phone",
		"contact_email",
		// Hero & 4 Feature Cards
		"hero_badge",
		"hero_headline",
		"hero_subtext",
		"hero_cta_primary",
		"hero_cta_whatsapp",
		"feat1_title", "feat1_desc",
		"feat2_title", "feat2_desc",
		"feat3_title", "feat3_desc",
		"feat4_title", "feat4_desc",
		// Services Section
		"services_tag",
		"services_title",
		"services_subtitle",
		"svc1_title", "svc1_desc",
		"svc2_title", "svc2_desc",
		"svc3_title", "svc3_desc",
		"svc4_title", "svc4_desc",
		"svc5_title", "svc5_desc",
		"svc6_title", "svc6_desc",
		// Why Choose Us & Stats
		"why_tag",
		"why_title",
		"why_desc",
		"stat1_num", "stat1_label",
		"stat2_num", "stat2_label",
		"stat3_num", "stat3_label",
		"stat4_num", "stat4_label",
		// About Section & Page
		"about_title",
		"about_subtitle",
		"about_body",
		"about_experience",
		"about_certifications",
		// Shop & Portfolio Sections
		"products_tag", "products_title", "products_subtitle",
		"projects_tag", "projects_title", "projects_subtitle",
		// Testimonials
		"testimonials_tag", "testimonials_title", "testimonials_subtitle",
		"test1_quote", "test1_name", "test1_role",
		"test2_quote", "test2_name", "test2_role",
		"test3_quote", "test3_name", "test3_role",
		// Lead Funnel, Areas & Footer
		"lead_headline",
		"lead_subtext",
		"areas_tag", "areas_title", "areas_subtitle", "areas_list",
		"company_bio",
		"footer_hours",
		"footer_copyright",
		// Shop, Bookings, Custom DB, Quotes & Portfolio Pages
		"shop_badge", "shop_title", "shop_subtitle",
		"bookings_title", "bookings_subtitle", "bookings_card_title",
		"customdb_title", "customdb_subtitle", "customdb_notice",
		"quotes_title", "quotes_subtitle",
		"portfolio_badge", "portfolio_title", "portfolio_subtitle",
	}
	for _, k := range keys {
		val := strings.TrimSpace(r.FormValue(k))
		if val != "" {
			if err := upsertSiteContent(k, val); err != nil {
				http.Error(w, "Failed to save "+k+": "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(`<div class="notice success" style="margin-bottom:18px;">Content saved and updated across website!</div>`))
}

func GetCMSValue(key, fallback string) string {
	var val string
	err := database.DB.QueryRow("SELECT value FROM site_content WHERE key = ?", key).Scan(&val)
	if err != nil || val == "" {
		return fallback
	}
	return val
}
