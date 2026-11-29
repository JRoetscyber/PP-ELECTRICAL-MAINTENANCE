package handlers

import (
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"p3_website/internal/database"
	catalogsync "p3_website/internal/sync"
)

type AdminDashboardData struct {
	Products      []database.Product
	Categories    []string
	StatProducts  int
	StatCats      int
	StatStock     int
	StatQuotes    int
	StatInvoices  int
	StatDB        int
	StatBookings  int
	StatCOCs      int
	StatOrders    int
	StatPortfolio int
	SyncStatus    catalogsync.SyncStatus
}

func HandleAdminDashboard(w http.ResponseWriter, r *http.Request) {
	products, categories, err := GetShopProducts("", "")
	if err != nil {
		http.Error(w, "Database error: "+err.Error(), http.StatusInternalServerError)
		return
	}

	data := AdminDashboardData{
		Products:   products,
		Categories: categories,
		StatCats:   len(categories),
		SyncStatus: catalogsync.GetSyncStatus(),
	}

	_ = database.DB.QueryRow("SELECT COUNT(*), COALESCE(SUM(stock), 0) FROM products").Scan(&data.StatProducts, &data.StatStock)

	_ = database.DB.QueryRow("SELECT COUNT(*) FROM quotes").Scan(&data.StatQuotes)
	_ = database.DB.QueryRow("SELECT COUNT(*) FROM invoices").Scan(&data.StatInvoices)
	_ = database.DB.QueryRow("SELECT COUNT(*) FROM db_requests").Scan(&data.StatDB)
	_ = database.DB.QueryRow("SELECT COUNT(*) FROM bookings").Scan(&data.StatBookings)
	_ = database.DB.QueryRow("SELECT COUNT(*) FROM cocs").Scan(&data.StatCOCs)
	_ = database.DB.QueryRow("SELECT COUNT(*) FROM orders").Scan(&data.StatOrders)
	_ = database.DB.QueryRow("SELECT COUNT(*) FROM portfolio_items").Scan(&data.StatPortfolio)

	if r.Header.Get("HX-Request") == "true" && r.URL.Query().Get("partial") == "true" {
		RenderPartial(w, "admin_products_table.html", data.Products)
		return
	}

	Render(w, r, "admin_dashboard.html", data, "admin", "Store Manager — PP Electrical & Maintenance")
}

func HandleAdminSaveProduct(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	imgPath, err := SaveUploadedImage(r, "image", "products")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	id := ParseInt(r.FormValue("id"), 0)
	name := strings.TrimSpace(r.FormValue("name"))
	slug := strings.TrimSpace(r.FormValue("slug"))
	category := strings.TrimSpace(r.FormValue("category"))
	price := ParseFloat(r.FormValue("price"), 0.0)
	stock := ParseInt(r.FormValue("stock"), 0)
	description := strings.TrimSpace(r.FormValue("description"))
	symbol := strings.TrimSpace(r.FormValue("symbol"))
	removeImage := r.FormValue("remove_image") == "1"

	if name == "" {
		http.Error(w, "Product name is required", http.StatusBadRequest)
		return
	}
	if slug == "" {
		slug = database.Slugify(name)
	} else {
		slug = database.Slugify(slug)
	}
	if symbol == "" {
		symbol = "bolt"
	}

	if id > 0 {
		if imgPath != "" {
			_, err = database.DB.Exec(`UPDATE products 
				SET slug = ?, name = ?, category = ?, price = ?, stock = ?, description = ?, symbol = ?, image_path = ? 
				WHERE id = ?`,
				slug, name, category, price, stock, description, symbol, imgPath, id)
		} else if removeImage {
			_, err = database.DB.Exec(`UPDATE products 
				SET slug = ?, name = ?, category = ?, price = ?, stock = ?, description = ?, symbol = ?, image_path = '' 
				WHERE id = ?`,
				slug, name, category, price, stock, description, symbol, id)
		} else {
			_, err = database.DB.Exec(`UPDATE products 
				SET slug = ?, name = ?, category = ?, price = ?, stock = ?, description = ?, symbol = ? 
				WHERE id = ?`,
				slug, name, category, price, stock, description, symbol, id)
		}
		if err != nil {
			http.Error(w, "Failed to update product: "+err.Error(), http.StatusInternalServerError)
			return
		}
	} else {
		_, err := database.DB.Exec(`INSERT INTO products 
			(slug, name, category, price, stock, description, symbol, image_path) 
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			slug, name, category, price, stock, description, symbol, imgPath)
		if err != nil {
			http.Error(w, "Failed to insert product: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}

	products, _, _ := GetShopProducts("", "")
	RenderPartial(w, "admin_products_table.html", products)
}

func HandleAdminDeleteProduct(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	id := ParseInt(r.FormValue("id"), 0)
	_, _ = database.DB.Exec("DELETE FROM products WHERE id = ?", id)

	products, _, _ := GetShopProducts("", "")
	RenderPartial(w, "admin_products_table.html", products)
}

func HandleAdminOrders(w http.ResponseWriter, r *http.Request) {
	rows, err := database.DB.Query(`SELECT id, order_number, customer_name, phone, email, 
		delivery_address, total_amount, status, COALESCE(payment_reference, ''), 
		COALESCE(notes, ''), created_at FROM orders ORDER BY id DESC`)
	if err != nil {
		http.Error(w, "Database error: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var orders []database.Order
	for rows.Next() {
		var o database.Order
		var ref, notes sql.NullString
		if err := rows.Scan(&o.ID, &o.OrderNumber, &o.CustomerName, &o.Phone, &o.Email,
			&o.DeliveryAddress, &o.TotalAmount, &o.Status, &ref, &notes, &o.CreatedAt); err == nil {
			if ref.Valid {
				o.PaymentReference = ref.String
			}
			if notes.Valid {
				o.Notes = notes.String
			}
			orders = append(orders, o)
		}
	}

	if r.Header.Get("HX-Request") == "true" && r.URL.Query().Get("partial") == "true" {
		RenderPartial(w, "admin_orders_partial.html", orders)
		return
	}

	Render(w, r, "admin_orders.html", orders, "admin-orders", "EFT Orders — Store Manager")
}

func HandleAdminUpdateOrderStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	id := ParseInt(r.FormValue("id"), 0)
	status := r.FormValue("status")
	ref := r.FormValue("reference")

	if id <= 0 || status == "" {
		http.Error(w, "Invalid parameters", http.StatusBadRequest)
		return
	}

	if ref != "" {
		_, _ = database.DB.Exec("UPDATE orders SET status = ?, payment_reference = ? WHERE id = ?", status, ref, id)
	} else {
		_, _ = database.DB.Exec("UPDATE orders SET status = ? WHERE id = ?", status, id)
	}

	// Fetch updated orders
	rows, err := database.DB.Query(`SELECT id, order_number, customer_name, phone, email, 
		delivery_address, total_amount, status, COALESCE(payment_reference, ''), 
		COALESCE(notes, ''), created_at FROM orders ORDER BY id DESC`)
	if err != nil {
		http.Error(w, "Database error: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var orders []database.Order
	for rows.Next() {
		var o database.Order
		var rRef, notes sql.NullString
		if err := rows.Scan(&o.ID, &o.OrderNumber, &o.CustomerName, &o.Phone, &o.Email,
			&o.DeliveryAddress, &o.TotalAmount, &o.Status, &rRef, &notes, &o.CreatedAt); err == nil {
			if rRef.Valid {
				o.PaymentReference = rRef.String
			}
			if notes.Valid {
				o.Notes = notes.String
			}
			orders = append(orders, o)
		}
	}

	RenderPartial(w, "admin_orders_partial.html", orders)
}

func writeLoginError(w http.ResponseWriter, r *http.Request, msg string) {
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("HX-Trigger", "turnstileReset")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<div class="notice" style="background:#3a1717;border-color:#713131;color:#ff9b9b;margin-bottom:14px;">` + msg + `</div>`))
		return
	}
	Render(w, r, "login.html", msg, "login", "Admin Sign In — PP Electrical")
}

func HandleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		Render(w, r, "login.html", nil, "login", "Admin Sign In — PP Electrical")
		return
	}

	if !VerifyTurnstile(r) {
		log.Println("Admin login blocked: Turnstile verification failed")
		writeLoginError(w, r, "Please complete the human verification check and try again.")
		return
	}

	email := strings.TrimSpace(strings.ToLower(r.FormValue("email")))
	password := r.FormValue("password")

	var user database.User
	err := database.DB.QueryRow("SELECT id, email, password_hash, full_name, role FROM users WHERE LOWER(email) = ?", email).
		Scan(&user.ID, &user.Email, &user.PasswordHash, &user.FullName, &user.Role)
	if err != nil {
		log.Println("Admin login failed: no matching user email")
		writeLoginError(w, r, "Invalid email or password. Please try again.")
		return
	}
	if !database.CheckPassword(password, user.PasswordHash) {
		log.Println("Admin login failed: password hash mismatch")
		writeLoginError(w, r, "Invalid email or password. Please try again.")
		return
	}

	token := GenerateToken()
	expires := time.Now().Add(7 * 24 * time.Hour)
	_, _ = database.DB.Exec("INSERT INTO sessions (token, user_id, expires_at) VALUES (?, ?, ?)", token, user.ID, expires)

	SetSessionCookie(w, r, token, expires)

	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", "/admin")
		w.WriteHeader(http.StatusOK)
		return
	}

	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

func HandleLogout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie("pp_session")
	if err == nil && cookie.Value != "" {
		_, _ = database.DB.Exec("DELETE FROM sessions WHERE token = ?", cookie.Value)
	}
	ClearSessionCookie(w, r)
	http.Redirect(w, r, "/shop", http.StatusSeeOther)
}

func HandleAdminSyncKeyElectric(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		started := catalogsync.TriggerAsyncSync()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if started {
			_, _ = w.Write([]byte(`<span style="color:#65c466;font-weight:700;">Sync started in background (0.5 RPS, +20% markup)...</span>`))
		} else {
			st := catalogsync.GetSyncStatus()
			_, _ = fmt.Fprintf(w, `<span style="color:#fbbf24;font-weight:700;">Sync already running (page %d/%d, %d products)...</span>`, st.CurrentPage, st.TotalPages, st.ProductsSynced)
		}
		return
	}

	st := catalogsync.GetSyncStatus()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if st.Running {
		_, _ = fmt.Fprintf(w, `<span style="color:#fbbf24;font-weight:700;">Running: page %d/%d (%d products, %d new images)</span>`, st.CurrentPage, st.TotalPages, st.ProductsSynced, st.ImagesSaved)
		return
	}
	if st.LastError != "" {
		_, _ = fmt.Fprintf(w, `<span style="color:#ff9b9b;">Last error: %s</span>`, st.LastError)
		return
	}
	if !st.LastCompletedAt.IsZero() {
		_, _ = fmt.Fprintf(w, `<span style="color:#65c466;">Last synced %s (%d products, %d new images)</span>`, st.LastCompletedAt.Format("2006-01-02 15:04"), st.ProductsSynced, st.ImagesSaved)
		return
	}
	_, _ = w.Write([]byte(`<span style="color:var(--muted);">Idle — weekly sync runs every Sunday at 23:00 (UTC+2) when KEY_ELECTRIC_SYNC_ENABLED=true</span>`))
}
