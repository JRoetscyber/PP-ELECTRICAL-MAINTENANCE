package templates

import (
	"embed"
	"fmt"
	"html/template"
	"io"
	"strings"
	"p3_website/internal/database"
)

//go:embed *.html
var TemplateFS embed.FS

var (
	PageTemplates    = make(map[string]*template.Template)
	PartialTemplates = make(map[string]*template.Template)
)

func InitTemplates() error {
	funcMap := template.FuncMap{
		"formatMoney": func(f float64) string {
			return database.FormatZAR(f)
		},
		"add": func(a, b int) int {
			return a + b
		},
		"sub": func(a, b int) int {
			return a - b
		},
		"cmsVal": func(m map[string]database.SiteContent, key, fallback string) string {
			if m != nil {
				if sc, ok := m[key]; ok && strings.TrimSpace(sc.Value) != "" {
					return sc.Value
				}
			}
			return fallback
		},
		"splitComma": func(s string) []string {
			parts := strings.Split(s, ",")
			var out []string
			for _, p := range parts {
				if t := strings.TrimSpace(p); t != "" {
					out = append(out, t)
				}
			}
			return out
		},
		"dict": func(values ...interface{}) (map[string]interface{}, error) {
			m := make(map[string]interface{})
			for i := 0; i < len(values); i += 2 {
				key, ok := values[i].(string)
				if !ok {
					continue
				}
				if i+1 < len(values) {
					m[key] = values[i+1]
				}
			}
			return m, nil
		},
	}

	partials := []string{
		"product_cards.html",
		"cart_table.html",
		"cart_shipping_summary.html",
		"order_success.html",
		"db_success.html",
		"quote_table_partial.html",
		"quote_preview_modal.html",
		"invoice_table_partial.html",
		"invoice_preview_modal.html",
		"booking_success.html",
		"admin_bookings_partial.html",
		"admin_cocs_partial.html",
		"portal_results.html",
		"admin_products_table.html",
		"admin_dbrequests_partial.html",
		"admin_orders_partial.html",
		"portfolio_cards.html",
		"admin_portfolio_table.html",
	}

	pages := []string{
		"home.html",
		"about.html",
		"privacy_policy.html",
		"cookie_policy.html",
		"shop.html",
		"product_detail.html",
		"portfolio.html",
		"portfolio_detail.html",
		"cart.html",
		"custom_db.html",
		"quotes.html",
		"invoices.html",
		"bookings.html",
		"cocs.html",
		"portal.html",
		"admin_dashboard.html",
		"admin_dbrequests.html",
		"admin_orders.html",
		"admin_bookings.html",
		"admin_portfolio.html",
		"admin_cms.html",
		"login.html",
	}

	// 1. Parse all partials together for direct HTMX responses (allows nested partials)
	for _, partial := range partials {
		tmpl, err := template.New(partial).Funcs(funcMap).ParseFS(TemplateFS, partials...)
		if err != nil {
			return fmt.Errorf("failed to parse partial %s: %w", partial, err)
		}
		PartialTemplates[partial] = tmpl
	}

	// 2. Parse each page with layout.html and all partials
	for _, page := range pages {
		files := append([]string{"layout.html", page}, partials...)
		tmpl, err := template.New("layout.html").Funcs(funcMap).ParseFS(TemplateFS, files...)
		if err != nil {
			return fmt.Errorf("failed to parse page %s: %w", page, err)
		}
		PageTemplates[page] = tmpl
	}

	return nil
}

func RenderPage(w io.Writer, page string, data interface{}) error {
	tmpl, ok := PageTemplates[page]
	if !ok {
		return fmt.Errorf("template %s not found in PageTemplates", page)
	}
	return tmpl.ExecuteTemplate(w, "layout.html", data)
}

func RenderPartial(w io.Writer, partial string, data interface{}) error {
	tmpl, ok := PartialTemplates[partial]
	if !ok {
		return fmt.Errorf("partial %s not found in PartialTemplates", partial)
	}
	return tmpl.ExecuteTemplate(w, partial, data)
}
