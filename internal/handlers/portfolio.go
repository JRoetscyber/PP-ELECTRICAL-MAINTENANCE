package handlers

import (
	"database/sql"
	"net/http"
	"strings"

	"p3_website/internal/config"
	"p3_website/internal/database"
)

type PortfolioViewData struct {
	Items       []database.PortfolioItem
	Categories  []string
	SelectedCat string
	Business    config.BusinessInfo
}

func GetPortfolioItems(category string) ([]database.PortfolioItem, []string, error) {
	catRows, err := database.DB.Query("SELECT DISTINCT category FROM portfolio_items WHERE category != '' ORDER BY category ASC")
	var categories []string
	if err == nil {
		defer catRows.Close()
		for catRows.Next() {
			var cat string
			if err := catRows.Scan(&cat); err == nil {
				categories = append(categories, cat)
			}
		}
	}

	query := `SELECT id, title, slug, category, COALESCE(location, ''), COALESCE(description, ''), 
		COALESCE(challenge, ''), COALESCE(solution, ''), COALESCE(specs, ''), COALESCE(image_url, ''), 
		COALESCE(symbol, 'bolt'), COALESCE(badge, ''), job_type, created_at 
		FROM portfolio_items WHERE 1=1`
	var args []interface{}

	if strings.TrimSpace(category) != "" {
		query += " AND category = ?"
		args = append(args, category)
	}

	query += " ORDER BY id DESC"

	rows, err := database.DB.Query(query, args...)
	if err != nil {
		return nil, categories, err
	}
	defer rows.Close()

	var items []database.PortfolioItem
	for rows.Next() {
		var it database.PortfolioItem
		var loc, desc, chall, sol, specs, img, sym, badge sql.NullString
		if err := rows.Scan(&it.ID, &it.Title, &it.Slug, &it.Category, &loc, &desc, &chall, &sol, &specs, &img, &sym, &badge, &it.JobType, &it.CreatedAt); err == nil {
			if loc.Valid {
				it.Location = loc.String
			}
			if desc.Valid {
				it.Description = desc.String
			}
			if chall.Valid {
				it.Challenge = chall.String
			}
			if sol.Valid {
				it.Solution = sol.String
			}
			if specs.Valid {
				it.Specs = specs.String
			}
			if img.Valid {
				it.ImageURL = img.String
			}
			if sym.Valid {
				it.Symbol = sym.String
			}
			if badge.Valid {
				it.Badge = badge.String
			}
			items = append(items, it)
		}
	}

	return items, categories, nil
}

func HandlePortfolio(w http.ResponseWriter, r *http.Request) {
	cat := r.URL.Query().Get("cat")
	items, categories, err := GetPortfolioItems(cat)
	if err != nil {
		http.Error(w, "Failed to load portfolio: "+err.Error(), http.StatusInternalServerError)
		return
	}

	data := PortfolioViewData{
		Items:       items,
		Categories:  categories,
		SelectedCat: cat,
		Business:    config.Business,
	}

	if r.Header.Get("HX-Request") == "true" && r.URL.Query().Get("partial") == "true" {
		RenderPartial(w, "portfolio_cards.html", items)
		return
	}

	Render(w, r, "portfolio.html", data, "portfolio", "Completed Projects & Electrical Case Studies — PP Electrical")
}

func HandlePortfolioDetail(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimPrefix(r.URL.Path, "/portfolio/")
	slug = strings.Trim(slug, "/")
	if slug == "" {
		http.Redirect(w, r, "/portfolio", http.StatusSeeOther)
		return
	}

	var it database.PortfolioItem
	var loc, desc, chall, sol, specs, img, sym, badge sql.NullString
	query := `SELECT id, title, slug, category, COALESCE(location, ''), COALESCE(description, ''), 
		COALESCE(challenge, ''), COALESCE(solution, ''), COALESCE(specs, ''), COALESCE(image_url, ''), 
		COALESCE(symbol, 'bolt'), COALESCE(badge, ''), job_type, created_at 
		FROM portfolio_items WHERE slug = ? OR id = ? LIMIT 1`
	id := ParseInt(slug, 0)
	err := database.DB.QueryRow(query, slug, id).Scan(
		&it.ID, &it.Title, &it.Slug, &it.Category, &loc, &desc, &chall, &sol, &specs, &img, &sym, &badge, &it.JobType, &it.CreatedAt,
	)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if loc.Valid {
		it.Location = loc.String
	}
	if desc.Valid {
		it.Description = desc.String
	}
	if chall.Valid {
		it.Challenge = chall.String
	}
	if sol.Valid {
		it.Solution = sol.String
	}
	if specs.Valid {
		it.Specs = specs.String
	}
	if img.Valid {
		it.ImageURL = img.String
	}
	if sym.Valid {
		it.Symbol = sym.String
	}
	if badge.Valid {
		it.Badge = badge.String
	}

	// Related projects
	relItems, _, _ := GetPortfolioItems(it.Category)
	var filteredRelated []database.PortfolioItem
	for _, rel := range relItems {
		if rel.ID != it.ID && len(filteredRelated) < 3 {
			filteredRelated = append(filteredRelated, rel)
		}
	}

	data := struct {
		Item     database.PortfolioItem
		Related  []database.PortfolioItem
		Business config.BusinessInfo
	}{
		Item:     it,
		Related:  filteredRelated,
		Business: config.Business,
	}

	Render(w, r, "portfolio_detail.html", data, "portfolio", it.Title+" — PP Electrical Portfolio")
}

// Admin Portfolio Handlers
func HandleAdminPortfolio(w http.ResponseWriter, r *http.Request) {
	items, categories, err := GetPortfolioItems("")
	if err != nil {
		http.Error(w, "Database error: "+err.Error(), http.StatusInternalServerError)
		return
	}

	data := struct {
		Items      []database.PortfolioItem
		Categories []string
	}{
		Items:      items,
		Categories: categories,
	}

	if r.Header.Get("HX-Request") == "true" && r.URL.Query().Get("partial") == "true" {
		RenderPartial(w, "admin_portfolio_table.html", items)
		return
	}

	Render(w, r, "admin_portfolio.html", data, "admin-portfolio", "Portfolio & Lead Funnel CMS — Admin")
}

func HandleAdminSavePortfolio(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	imgURL, err := SaveUploadedImage(r, "image", "portfolio")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	id := ParseInt(r.FormValue("id"), 0)
	title := strings.TrimSpace(r.FormValue("title"))
	slug := strings.TrimSpace(r.FormValue("slug"))
	category := strings.TrimSpace(r.FormValue("category"))
	location := strings.TrimSpace(r.FormValue("location"))
	desc := strings.TrimSpace(r.FormValue("description"))
	challenge := strings.TrimSpace(r.FormValue("challenge"))
	solution := strings.TrimSpace(r.FormValue("solution"))
	specs := strings.TrimSpace(r.FormValue("specs"))
	symbol := strings.TrimSpace(r.FormValue("symbol"))
	badge := strings.TrimSpace(r.FormValue("badge"))
	jobType := strings.TrimSpace(r.FormValue("job_type"))
	removeImage := r.FormValue("remove_image") == "1"

	if title == "" {
		http.Error(w, "Project title is required", http.StatusBadRequest)
		return
	}
	if slug == "" {
		slug = database.Slugify(title)
	} else {
		slug = database.Slugify(slug)
	}
	if symbol == "" {
		symbol = "bolt"
	}
	if jobType == "" {
		jobType = "Electrical Installation"
	}

	if id > 0 {
		if imgURL != "" {
			_, err = database.DB.Exec(`UPDATE portfolio_items 
				SET title = ?, slug = ?, category = ?, location = ?, description = ?, challenge = ?, 
				solution = ?, specs = ?, image_url = ?, symbol = ?, badge = ?, job_type = ? 
				WHERE id = ?`,
				title, slug, category, location, desc, challenge, solution, specs, imgURL, symbol, badge, jobType, id)
		} else if removeImage {
			_, err = database.DB.Exec(`UPDATE portfolio_items 
				SET title = ?, slug = ?, category = ?, location = ?, description = ?, challenge = ?, 
				solution = ?, specs = ?, image_url = '', symbol = ?, badge = ?, job_type = ? 
				WHERE id = ?`,
				title, slug, category, location, desc, challenge, solution, specs, symbol, badge, jobType, id)
		} else {
			_, err = database.DB.Exec(`UPDATE portfolio_items 
				SET title = ?, slug = ?, category = ?, location = ?, description = ?, challenge = ?, 
				solution = ?, specs = ?, symbol = ?, badge = ?, job_type = ? 
				WHERE id = ?`,
				title, slug, category, location, desc, challenge, solution, specs, symbol, badge, jobType, id)
		}
		if err != nil {
			http.Error(w, "Failed to update project: "+err.Error(), http.StatusInternalServerError)
			return
		}
	} else {
		_, err := database.DB.Exec(`INSERT INTO portfolio_items 
			(title, slug, category, location, description, challenge, solution, specs, image_url, symbol, badge, job_type) 
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			title, slug, category, location, desc, challenge, solution, specs, imgURL, symbol, badge, jobType)
		if err != nil {
			http.Error(w, "Failed to insert project: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}

	items, _, _ := GetPortfolioItems("")
	RenderPartial(w, "admin_portfolio_table.html", items)
}

func HandleAdminDeletePortfolio(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	id := ParseInt(r.FormValue("id"), 0)
	_, _ = database.DB.Exec("DELETE FROM portfolio_items WHERE id = ?", id)

	items, _, _ := GetPortfolioItems("")
	RenderPartial(w, "admin_portfolio_table.html", items)
}
