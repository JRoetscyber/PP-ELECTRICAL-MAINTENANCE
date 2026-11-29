package handlers

import (
	"database/sql"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"p3_website/internal/database"
)

type ShopViewData struct {
	Categories     []string
	Products       []database.Product
	SelectedCat    string
	SearchQuery    string
	MinPrice       string
	MaxPrice       string
	SortBy         string
	InStockOnly    bool
	AvailableStock int
	Page           int
	TotalPages     int
	TotalCount     int
	PrevPage       int
	NextPage       int
}

type ShopFilter struct {
	Category    string
	Search      string
	MinPrice    float64
	MaxPrice    float64
	SortBy      string
	InStockOnly bool
}

const shopPerPage = 24

func parseOptionalFloat(raw string) float64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

func shopFilterFromRequest(r *http.Request) (ShopFilter, string, string) {
	q := r.URL.Query()
	minStr := strings.TrimSpace(q.Get("min_price"))
	maxStr := strings.TrimSpace(q.Get("max_price"))
	inStockRaw := strings.TrimSpace(q.Get("in_stock"))
	return ShopFilter{
		Category:    strings.TrimSpace(q.Get("cat")),
		Search:      strings.TrimSpace(q.Get("q")),
		MinPrice:    parseOptionalFloat(minStr),
		MaxPrice:    parseOptionalFloat(maxStr),
		SortBy:      strings.TrimSpace(q.Get("sort")),
		InStockOnly: inStockRaw == "1" || strings.EqualFold(inStockRaw, "true") || strings.EqualFold(inStockRaw, "on"),
	}, minStr, maxStr
}

func GetShopProductsFiltered(f ShopFilter, page, perPage int) ([]database.Product, []string, int, error) {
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

	if f.Category != "" {
		whereClause += " AND category = ?"
		args = append(args, f.Category)
	}

	if f.Search != "" {
		whereClause += " AND (name LIKE ? OR description LIKE ? OR category LIKE ?)"
		searchParam := "%" + f.Search + "%"
		args = append(args, searchParam, searchParam, searchParam)
	}

	if f.MinPrice > 0 {
		whereClause += " AND price >= ?"
		args = append(args, f.MinPrice)
	}

	if f.MaxPrice > 0 {
		whereClause += " AND price > 0 AND price <= ?"
		args = append(args, f.MaxPrice)
	}

	if f.InStockOnly {
		whereClause += " AND stock > 0"
	}

	var totalCount int
	_ = database.DB.QueryRow("SELECT COUNT(*) FROM products"+whereClause, args...).Scan(&totalCount)

	orderBy := " ORDER BY (stock > 0) DESC, id DESC"
	switch f.SortBy {
	case "price_asc":
		orderBy = " ORDER BY (price > 0) DESC, price ASC, id DESC"
	case "price_desc":
		orderBy = " ORDER BY price DESC, id DESC"
	case "newest":
		orderBy = " ORDER BY id DESC"
	}

	offset := (page - 1) * perPage
	queryArgs := append(append([]interface{}{}, args...), perPage, offset)
	baseQuery := "SELECT id, COALESCE(slug, ''), name, category, price, stock, description, symbol, COALESCE(image_path, ''), COALESCE(image_url, '') FROM products" +
		whereClause + orderBy + " LIMIT ? OFFSET ?"

	rows, err := database.DB.Query(baseQuery, queryArgs...)
	if err != nil {
		return nil, categories, totalCount, err
	}
	defer rows.Close()

	var products []database.Product
	for rows.Next() {
		var p database.Product
		var img, imgURL, slugStr sql.NullString
		if err := rows.Scan(&p.ID, &slugStr, &p.Name, &p.Category, &p.Price, &p.Stock, &p.Description, &p.Symbol, &img, &imgURL); err == nil {
			if slugStr.Valid && slugStr.String != "" {
				p.Slug = slugStr.String
			} else {
				p.Slug = database.Slugify(p.Name)
			}
			p.ImagePath = resolveProductImage(img.String, imgURL.String)
			products = append(products, p)
		}
	}

	return products, categories, totalCount, nil
}

// resolveProductImage returns the local cached image when it exists on disk,
// otherwise falls back to the supplier image URL so the shop never shows broken images
// while the background image sync is still downloading files.
func resolveProductImage(localPath, remoteURL string) string {
	localPath = strings.TrimSpace(localPath)
	remoteURL = strings.TrimSpace(remoteURL)
	if localPath == "" {
		return remoteURL
	}
	if strings.HasPrefix(localPath, "/uploads/") {
		diskPath := filepath.FromSlash(strings.TrimPrefix(localPath, "/"))
		if info, err := os.Stat(diskPath); err != nil || info.Size() == 0 {
			if remoteURL != "" {
				return remoteURL
			}
		}
	}
	return localPath
}

func GetShopProducts(category, search string) ([]database.Product, []string, error) {
	products, categories, _, err := GetShopProductsFiltered(ShopFilter{Category: category, Search: search}, 1, 120)
	return products, categories, err
}

func HandleShop(w http.ResponseWriter, r *http.Request) {
	f, minStr, maxStr := shopFilterFromRequest(r)
	page := ParseInt(r.URL.Query().Get("page"), 1)
	if page < 1 {
		page = 1
	}

	products, categories, totalCount, err := GetShopProductsFiltered(f, page, shopPerPage)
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
		SelectedCat: f.Category,
		SearchQuery: f.Search,
		MinPrice:    minStr,
		MaxPrice:    maxStr,
		SortBy:      f.SortBy,
		InStockOnly: f.InStockOnly,
		Page:        page,
		TotalPages:  totalPages,
		TotalCount:  totalCount,
		PrevPage:    page - 1,
		NextPage:    page + 1,
	}

	Render(w, r, "shop.html", data, "shop", "Electrical Shop — PP Electrical & Maintenance")
}

func HandleShopProductsPartial(w http.ResponseWriter, r *http.Request) {
	f, _, _ := shopFilterFromRequest(r)
	page := ParseInt(r.URL.Query().Get("page"), 1)
	if page < 1 {
		page = 1
	}

	products, _, _, err := GetShopProductsFiltered(f, page, shopPerPage)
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
	var img, imgURL, slugStr sql.NullString
	query := `SELECT id, COALESCE(slug, ''), name, category, price, stock, description, symbol, COALESCE(image_path, ''), COALESCE(image_url, '') 
	          FROM products WHERE slug = ? OR id = ? LIMIT 1`
	id := ParseInt(slug, 0)
	err := database.DB.QueryRow(query, slug, id).Scan(
		&p.ID, &slugStr, &p.Name, &p.Category, &p.Price, &p.Stock, &p.Description, &p.Symbol, &img, &imgURL,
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
	p.ImagePath = resolveProductImage(img.String, imgURL.String)

	// Fetch related products in the same category
	relRows, err := database.DB.Query(`SELECT id, COALESCE(slug, ''), name, category, price, stock, description, symbol, COALESCE(image_path, ''), COALESCE(image_url, '') 
		FROM products WHERE category = ? AND id != ? LIMIT 3`, p.Category, p.ID)
	var related []database.Product
	if err == nil {
		defer relRows.Close()
		for relRows.Next() {
			var rp database.Product
			var rImg, rImgURL, rSlug sql.NullString
			if err := relRows.Scan(&rp.ID, &rSlug, &rp.Name, &rp.Category, &rp.Price, &rp.Stock, &rp.Description, &rp.Symbol, &rImg, &rImgURL); err == nil {
				if rSlug.Valid && rSlug.String != "" {
					rp.Slug = rSlug.String
				} else {
					rp.Slug = database.Slugify(rp.Name)
				}
				rp.ImagePath = resolveProductImage(rImg.String, rImgURL.String)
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
