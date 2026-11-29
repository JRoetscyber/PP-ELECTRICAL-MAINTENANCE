package handlers

import (
	"fmt"
	"net/http"
	"time"

	"p3_website/internal/config"
	"p3_website/internal/database"
)

type CartViewData struct {
	Items            []database.CartItem
	CartCount        int
	Total            float64
	SubtotalZAR      string
	TotalZAR         string
	Shipping         PUDOShippingEstimate
	TurnstileSiteKey string
	Business         config.BusinessInfo
	OrderSaved       *database.Order
}

func HandleAddToCart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	productID := ParseInt(r.FormValue("id"), 0)
	if productID <= 0 {
		http.Error(w, "Invalid product", http.StatusBadRequest)
		return
	}

	var p database.Product
	err := database.DB.QueryRow("SELECT id, name, price, stock, symbol FROM products WHERE id = ?", productID).
		Scan(&p.ID, &p.Name, &p.Price, &p.Stock, &p.Symbol)
	if err != nil {
		http.Error(w, "Product not found", http.StatusNotFound)
		return
	}

	if p.Stock < 1 {
		http.Error(w, "Product is currently out of stock", http.StatusBadRequest)
		return
	}

	cart := GetCartFromCookie(r)
	found := false
	for i := range cart {
		if cart[i].ProductID == p.ID {
			if cart[i].Qty < p.Stock {
				cart[i].Qty++
			}
			found = true
			break
		}
	}

	if !found {
		cart = append(cart, database.CartItem{
			ProductID: p.ID,
			Name:      p.Name,
			Price:     p.Price,
			Qty:       1,
			Symbol:    p.Symbol,
		})
	}

	SetCartCookie(w, cart)

	count := CartItemCount(cart)

	// Return updated badge via HTMX OOB swap and button feedback
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<span id="cartCount" hx-swap-oob="true">%d</span>
<button class="btn green sm" style="background:var(--green);color:#061b11;">Added</button>`, count)
}

func HandleViewCart(w http.ResponseWriter, r *http.Request) {
	cart := GetCartFromCookie(r)

	est := CalculatePUDOShipping(cart, "pudo_locker_to_door", "Gauteng", "")

	data := CartViewData{
		Items:            cart,
		CartCount:        CartItemCount(cart),
		Total:            est.GrandTotal,
		SubtotalZAR:      est.SubtotalZAR,
		TotalZAR:         est.GrandTotalZAR,
		Shipping:         est,
		TurnstileSiteKey: GetTurnstileSiteKey(),
		Business:         config.Business,
	}

	Render(w, r, "cart.html", data, "cart", "Your Cart & EFT Order — PP Electrical")
}

func HandleUpdateCartQty(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	productID := ParseInt(r.FormValue("id"), 0)
	delta := ParseInt(r.FormValue("delta"), 0)
	cart := GetCartFromCookie(r)

	newCart := make([]database.CartItem, 0, len(cart))
	for _, it := range cart {
		if it.ProductID == productID {
			var stock int
			_ = database.DB.QueryRow("SELECT stock FROM products WHERE id = ?", productID).Scan(&stock)
			newQty := it.Qty + delta
			if newQty > 0 {
				if stock > 0 && newQty > stock {
					newQty = stock
				}
				it.Qty = newQty
				newCart = append(newCart, it)
			}
		} else {
			newCart = append(newCart, it)
		}
	}

	SetCartCookie(w, newCart)

	est := CalculatePUDOShipping(newCart, r.FormValue("shipping_method"), r.FormValue("province"), r.FormValue("pudo_locker"))
	data := CartViewData{
		Items:            newCart,
		CartCount:        CartItemCount(newCart),
		Total:            est.GrandTotal,
		SubtotalZAR:      est.SubtotalZAR,
		TotalZAR:         est.GrandTotalZAR,
		Shipping:         est,
		TurnstileSiteKey: GetTurnstileSiteKey(),
		Business:         config.Business,
	}

	RenderPartial(w, "cart_table.html", data)
}

func HandleRemoveFromCart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	productID := ParseInt(r.FormValue("id"), 0)
	cart := GetCartFromCookie(r)

	newCart := make([]database.CartItem, 0, len(cart))
	for _, it := range cart {
		if it.ProductID != productID {
			newCart = append(newCart, it)
		}
	}

	SetCartCookie(w, newCart)

	est := CalculatePUDOShipping(newCart, r.FormValue("shipping_method"), r.FormValue("province"), r.FormValue("pudo_locker"))
	data := CartViewData{
		Items:            newCart,
		CartCount:        CartItemCount(newCart),
		Total:            est.GrandTotal,
		SubtotalZAR:      est.SubtotalZAR,
		TotalZAR:         est.GrandTotalZAR,
		Shipping:         est,
		TurnstileSiteKey: GetTurnstileSiteKey(),
		Business:         config.Business,
	}

	RenderPartial(w, "cart_table.html", data)
}

func HandleCheckoutEFT(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if !VerifyTurnstile(r) {
		http.Error(w, "Please complete the human verification check and try again.", http.StatusBadRequest)
		return
	}

	cart := GetCartFromCookie(r)
	if len(cart) == 0 {
		http.Error(w, "Your cart is empty", http.StatusBadRequest)
		return
	}

	name := r.FormValue("name")
	phone := r.FormValue("phone")
	email := r.FormValue("email")
	address := r.FormValue("address")
	notes := r.FormValue("notes")
	shippingMethod := r.FormValue("shipping_method")
	province := r.FormValue("province")
	lockerName := r.FormValue("pudo_locker")

	if name == "" || phone == "" || email == "" || address == "" {
		http.Error(w, "Please complete your full name, phone number, email, and delivery address.", http.StatusBadRequest)
		return
	}

	est := CalculatePUDOShipping(cart, shippingMethod, province, lockerName)
	total := est.GrandTotal
	fullAddress := address
	if est.LockerName != "" && est.Method == "pudo_locker_to_locker" {
		fullAddress = fmt.Sprintf("%s | %s (%s, Locker: %s — %s)", address, est.MethodLabel, est.Province, est.LockerName, est.FormattedCost)
	} else {
		fullAddress = fmt.Sprintf("%s | %s (%s — %s)", address, est.MethodLabel, est.Province, est.FormattedCost)
	}

	orderNum := fmt.Sprintf("PP-%d", time.Now().UnixNano()%100000000)

	tx, err := database.DB.Begin()
	if err != nil {
		http.Error(w, "Database error: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	res, err := tx.Exec(`INSERT INTO orders 
		(order_number, customer_name, phone, email, delivery_address, total_amount, status, notes)
		VALUES (?, ?, ?, ?, ?, ?, 'Pending EFT', ?)`,
		orderNum, name, phone, email, fullAddress, total, notes)
	if err != nil {
		http.Error(w, "Failed to create order: "+err.Error(), http.StatusInternalServerError)
		return
	}

	orderID, _ := res.LastInsertId()

	for _, it := range cart {
		lineTotal := it.LineTotal()
		_, err := tx.Exec(`INSERT INTO order_items 
			(order_id, product_id, product_name, unit_price, qty, total_price)
			VALUES (?, ?, ?, ?, ?, ?)`,
			orderID, it.ProductID, it.Name, it.Price, it.Qty, lineTotal)
		if err != nil {
			http.Error(w, "Failed to record line item: "+err.Error(), http.StatusInternalServerError)
			return
		}

		// Decrement stock
		_, _ = tx.Exec("UPDATE products SET stock = MAX(0, stock - ?) WHERE id = ?", it.Qty, it.ProductID)
	}

	if err := tx.Commit(); err != nil {
		http.Error(w, "Transaction commit failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Clear cart cookie
	SetCartCookie(w, []database.CartItem{})

	savedOrder := &database.Order{
		ID:              int(orderID),
		OrderNumber:     orderNum,
		CustomerName:    name,
		Phone:           phone,
		Email:           email,
		DeliveryAddress: fullAddress,
		TotalAmount:     total,
		Status:          "Pending EFT",
		Notes:           notes,
		CreatedAt:       time.Now(),
	}

	data := CartViewData{
		Items:       cart,
		CartCount:   0,
		Total:       total,
		SubtotalZAR: est.SubtotalZAR,
		TotalZAR:    est.GrandTotalZAR,
		Shipping:    est,
		Business:    config.Business,
		OrderSaved:  savedOrder,
	}

	NotifyOrderPlaced(savedOrder, cart, est)

	RenderPartial(w, "order_success.html", data)
}
