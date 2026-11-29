package handlers

import (
	"database/sql"
	"net/http"
	"strings"

	"p3_website/internal/database"
)

type ShopViewData struct {
	Categories     []string
	Products       []database.Product
	SelectedCat    string
	SearchQuery    string
	AvailableStock int
	Page           int
	TotalPages     int
	TotalCount     int
	PrevPage       int
	NextPage       int
}

const shopPerPage = 24

func GetShopProductsPaged(category, search string, page, perPage int) ([]database.Product, []string, int, error) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = shopPerPage
	}

	// Query distinct categories
	catRows, err := database.DB.Query("SELECT DISTINCT category FROM products WHERE category != '' ORDER BY category ASC")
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

	whereClause := " WHERE 1=1"
	var args []interface{}

	if strings.TrimSpace(category) != "" {
		whereClause += " AND category = ?"
		args = append(args, category)
	}

	if strings.TrimSpace(search) != "" {
		whereClause += " AND (name LIKE ? OR description LIKE ?)"
		searchParam := "%" + search + "%"
		args = append(args, searchParam, searchParam)
	}

	var totalCount int
	_ = database.DB.QueryRow("SELECT COUNT(*) FROM products"+whereClause, args...).Scan(&totalCount)

	offset := (page - 1) * perPage
	queryArgs := append(append([]interface{}{}, args...), perPage, offset)
	baseQuery := "SELECT id, COALESCE(slug, ''), name, category, price, stock, description, symbol, COALESCE(image_path, '') FROM products" +
		whereClause + " ORDER BY (stock > 0) DESC, id DESC LIMIT ? OFFSET ?"

	rows, err := database.DB.Query(baseQuery, queryArgs...)
	if err != nil {
		return nil, categories, totalCount, err
	}
	defer rows.Close()

	var products []database.Product
	for rows.Next() {
		var p database.Product
		var img, slugStr sql.NullString
		if err := rows.Scan(&p.ID, &slugStr, &p.Name, &p.Category, &p.Price, &p.Stock, &p.Description, &p.Symbol, &img); err == nil {
			if slugStr.Valid && slugStr.String != "" {
				p.Slug = slugStr.String
			} else {
				p.Slug = database.Slugify(p.Name)
			}
			if img.Valid {
				p.ImagePath = img.String
			}
			products = append(products, p)
		}
	}

	return products, categories, totalCount, nil
}

func GetShopProducts(category, search string) ([]database.Product, []string, error) {
	products, categories, _, err := GetShopProductsPaged(category, search, 1, 120)
	return products, categories, err
}

func HandleShop(w http.ResponseWriter, r *http.Request) {
	cat := r.URL.Query().Get("cat")
	q := r.URL.Query().Get("q")
	page := ParseInt(r.URL.Query().Get("page"), 1)
	if page < 1 {
		page = 1
	}

	products, categories, totalCount, err := GetShopProductsPaged(cat, q, page, shopPerPage)
	if err != nil {
		http.Error(w, "Failed to load products: "+err.Error(), http.StatusInternalServerError)
		return
	}

	totalPages := (totalCount + shopPerPage - 1) / shopPerPage
	if totalPages < 1 {
		totalPages = 1
	}
	if page > totalPages {
		page = totalPages
	}

	data := ShopViewData{
		Categories:  categories,
		Products:    products,
		SelectedCat: cat,
		SearchQuery: q,
		Page:        page,
		TotalPages:  totalPages,
		TotalCount:  totalCount,
		PrevPage:    page - 1,
		NextPage:    page + 1,
	}

	Render(w, r, "shop.html", data, "shop", "Electrical Shop — PP Electrical & Maintenance")
}

func HandleShopProductsPartial(w http.ResponseWriter, r *http.Request) {
	cat := r.URL.Query().Get("cat")
	q := r.URL.Query().Get("q")
	page := ParseInt(r.URL.Query().Get("page"), 1)
	if page < 1 {
		page = 1
	}

	products, _, _, err := GetShopProductsPaged(cat, q, page, shopPerPage)
	if err != nil {
		http.Error(w, "Failed to load products: "+err.Error(), http.StatusInternalServerError)
		return
	}

	RenderPartial(w, "product_cards.html", products)
}

type ProductDetailData struct {
	Product  database.Product
	Related  []database.Product
}

func HandleProductDetail(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimPrefix(r.URL.Path, "/product/")
	slug = strings.Trim(slug, "/")
	if slug == "" {
		http.Redirect(w, r, "/shop", http.StatusSeeOther)
		return
	}

	var p database.Product
	var img, slugStr sql.NullString
	query := `SELECT id, COALESCE(slug, ''), name, category, price, stock, description, symbol, COALESCE(image_path, '') 
	          FROM products WHERE slug = ? OR id = ? LIMIT 1`
	id := ParseInt(slug, 0)
	err := database.DB.QueryRow(query, slug, id).Scan(
		&p.ID, &slugStr, &p.Name, &p.Category, &p.Price, &p.Stock, &p.Description, &p.Symbol, &img,
	)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if slugStr.Valid && slugStr.String != "" {
		p.Slug = slugStr.String
	} else {
		p.Slug = database.Slugify(p.Name)
	}
	if img.Valid {
		p.ImagePath = img.String
	}

	// Fetch related products in the same category
	relRows, err := database.DB.Query(`SELECT id, COALESCE(slug, ''), name, category, price, stock, description, symbol, COALESCE(image_path, '') 
		FROM products WHERE category = ? AND id != ? LIMIT 3`, p.Category, p.ID)
	var related []database.Product
	if err == nil {
		defer relRows.Close()
		for relRows.Next() {
			var rp database.Product
			var rImg, rSlug sql.NullString
			if err := relRows.Scan(&rp.ID, &rSlug, &rp.Name, &rp.Category, &rp.Price, &rp.Stock, &rp.Description, &rp.Symbol, &rImg); err == nil {
				if rSlug.Valid && rSlug.String != "" {
					rp.Slug = rSlug.String
				} else {
					rp.Slug = database.Slugify(rp.Name)
				}
				if rImg.Valid {
					rp.ImagePath = rImg.String
				}
				related = append(related, rp)
			}
		}
	}

	data := ProductDetailData{
		Product: p,
		Related: related,
	}

	Render(w, r, "product_detail.html", data, "shop", p.Name+" — PP Electrical & Maintenance")
}
