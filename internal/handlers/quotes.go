package handlers

import (
	"database/sql"
	"fmt"
	"net/http"
	"time"

	"p3_website/internal/config"
	"p3_website/internal/database"
)

type QuoteViewData struct {
	Quotes       []database.Quote
	Current      *database.Quote
	Business     config.BusinessInfo
	EditIndex    int
	PrefillType  string
	PrefillNotes string
	PrefillItem  string
	PrefillPrice string
	PrefillQty   int
}

func GetQuotesList() ([]database.Quote, error) {
	rows, err := database.DB.Query(`SELECT id, number, customer, email, phone, address, job_type, 
		notes, vat_rate, subtotal, vat_amount, total, status, created_at 
		FROM quotes ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []database.Quote
	for rows.Next() {
		var q database.Quote
		var addr, notes sql.NullString
		if err := rows.Scan(&q.ID, &q.Number, &q.Customer, &q.Email, &q.Phone, &addr,
			&q.JobType, &notes, &q.VATRate, &q.Subtotal, &q.VATAmount, &q.Total, &q.Status, &q.CreatedAt); err == nil {
			if addr.Valid {
				q.Address = addr.String
			}
			if notes.Valid {
				q.Notes = notes.String
			}
			list = append(list, q)
		}
	}
	return list, nil
}

func GetQuoteByID(id int) (*database.Quote, error) {
	var q database.Quote
	var addr, notes sql.NullString
	err := database.DB.QueryRow(`SELECT id, number, customer, email, phone, address, job_type, 
		notes, vat_rate, subtotal, vat_amount, total, status, created_at 
		FROM quotes WHERE id = ?`, id).Scan(
		&q.ID, &q.Number, &q.Customer, &q.Email, &q.Phone, &addr,
		&q.JobType, &notes, &q.VATRate, &q.Subtotal, &q.VATAmount, &q.Total, &q.Status, &q.CreatedAt)
	if err != nil {
		return nil, err
	}
	if addr.Valid {
		q.Address = addr.String
	}
	if notes.Valid {
		q.Notes = notes.String
	}

	// Load items
	iRows, err := database.DB.Query("SELECT id, quote_id, description, qty, unit_price, total_price FROM quote_items WHERE quote_id = ?", id)
	if err == nil {
		defer iRows.Close()
		for iRows.Next() {
			var item database.QuoteItem
			if err := iRows.Scan(&item.ID, &item.QuoteID, &item.Description, &item.Qty, &item.UnitPrice, &item.TotalPrice); err == nil {
				q.Items = append(q.Items, item)
			}
		}
	}

	return &q, nil
}

func HandleQuotes(w http.ResponseWriter, r *http.Request) {
	quotes, err := GetQuotesList()
	if err != nil {
		http.Error(w, "Failed to load quotes: "+err.Error(), http.StatusInternalServerError)
		return
	}

	prefillType := r.URL.Query().Get("job_type")
	if prefillType == "" {
		prefillType = r.URL.Query().Get("type")
	}
	prefillNotes := r.URL.Query().Get("notes")
	prefillItem := r.URL.Query().Get("item")
	prefillPrice := r.URL.Query().Get("price")
	prefillQty := ParseInt(r.URL.Query().Get("qty"), 1)

	data := QuoteViewData{
		Quotes:       quotes,
		Business:     config.Business,
		PrefillType:  prefillType,
		PrefillNotes: prefillNotes,
		PrefillItem:  prefillItem,
		PrefillPrice: prefillPrice,
		PrefillQty:   prefillQty,
	}

	Render(w, r, "quotes.html", data, "quotes", "Universal Quote Builder — PP Electrical")
}

func HandleSaveQuote(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if !VerifyTurnstile(r) {
		http.Error(w, "Please complete the human verification check and try again.", http.StatusBadRequest)
		return
	}

	customer := r.FormValue("customer")
	email := r.FormValue("email")
	phone := r.FormValue("phone")
	address := r.FormValue("address")
	jobType := r.FormValue("job_type")
	notes := r.FormValue("notes")
	vatRate := ParseFloat(r.FormValue("vat_rate"), 15.0)

	if customer == "" || email == "" || phone == "" {
		http.Error(w, "Please provide customer name, email, and phone number.", http.StatusBadRequest)
		return
	}

	// Parse items from form arrays
	descs := r.Form["item_desc[]"]
	qtys := r.Form["item_qty[]"]
	prices := r.Form["item_price[]"]

	if len(descs) == 0 {
		http.Error(w, "Please add at least one line item to the quote.", http.StatusBadRequest)
		return
	}

	var subtotal float64
	type itemTemp struct {
		desc  string
		qty   int
		price float64
		total float64
	}
	var items []itemTemp

	for i := range descs {
		desc := descs[i]
		if desc == "" {
			continue
		}
		qty := 1
		if i < len(qtys) {
			qty = ParseInt(qtys[i], 1)
			if qty < 1 {
				qty = 1
			}
		}
		var price float64
		if i < len(prices) {
			price = ParseFloat(prices[i], 0.0)
		}
		tot := price * float64(qty)
		subtotal += tot
		items = append(items, itemTemp{desc: desc, qty: qty, price: price, total: tot})
	}

	if len(items) == 0 {
		http.Error(w, "Please add valid line items.", http.StatusBadRequest)
		return
	}

	vatAmount := (subtotal * vatRate) / 100.0
	total := subtotal + vatAmount
	quoteNum := fmt.Sprintf("QT-%d", time.Now().UnixNano()%100000000)

	tx, err := database.DB.Begin()
	if err != nil {
		http.Error(w, "Database error: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	res, err := tx.Exec(`INSERT INTO quotes 
		(number, customer, email, phone, address, job_type, notes, vat_rate, subtotal, vat_amount, total, status)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'Draft')`,
		quoteNum, customer, email, phone, address, jobType, notes, vatRate, subtotal, vatAmount, total)
	if err != nil {
		http.Error(w, "Failed to save quote: "+err.Error(), http.StatusInternalServerError)
		return
	}

	quoteID, _ := res.LastInsertId()

	for _, it := range items {
		_, err := tx.Exec(`INSERT INTO quote_items 
			(quote_id, description, qty, unit_price, total_price)
			VALUES (?, ?, ?, ?, ?)`,
			quoteID, it.desc, it.qty, it.price, it.total)
		if err != nil {
			http.Error(w, "Failed to insert line item: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}

	if err := tx.Commit(); err != nil {
		http.Error(w, "Transaction error: "+err.Error(), http.StatusInternalServerError)
		return
	}

	NotifyQuoteCreated(quoteNum, customer, email, phone, address, jobType, notes, subtotal, vatAmount, total)

	// If HTMX request, return updated quotes table
	quotes, _ := GetQuotesList()
	RenderPartial(w, "quote_table_partial.html", quotes)
}

func HandlePreviewQuote(w http.ResponseWriter, r *http.Request) {
	id := ParseInt(r.URL.Query().Get("id"), 0)
	quote, err := GetQuoteByID(id)
	if err != nil {
		http.Error(w, "Quote not found: "+err.Error(), http.StatusNotFound)
		return
	}

	data := struct {
		Quote    *database.Quote
		Business config.BusinessInfo
	}{
		Quote:    quote,
		Business: config.Business,
	}

	RenderPartial(w, "quote_preview_modal.html", data)
}

func HandleAcceptQuote(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	id := ParseInt(r.FormValue("id"), 0)
	_, err := database.DB.Exec("UPDATE quotes SET status = 'Accepted' WHERE id = ?", id)
	if err != nil {
		http.Error(w, "Failed to accept quote: "+err.Error(), http.StatusInternalServerError)
		return
	}

	quotes, _ := GetQuotesList()
	RenderPartial(w, "quote_table_partial.html", quotes)
}

func HandleConvertQuoteToInvoice(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	id := ParseInt(r.FormValue("id"), 0)
	quote, err := GetQuoteByID(id)
	if err != nil {
		http.Error(w, "Quote not found", http.StatusNotFound)
		return
	}

	// Check if already converted
	var existingInv string
	err = database.DB.QueryRow("SELECT number FROM invoices WHERE quote_number = ?", quote.Number).Scan(&existingInv)
	if err == nil {
		http.Error(w, "An invoice already exists for this quote: "+existingInv, http.StatusBadRequest)
		return
	}

	invNum := fmt.Sprintf("INV-%d", time.Now().UnixNano()%100000000)
	dueDate := time.Now().AddDate(0, 0, 14).Format("2006-01-02") // 14 days payment terms

	tx, err := database.DB.Begin()
	if err != nil {
		http.Error(w, "Database error: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	res, err := tx.Exec(`INSERT INTO invoices 
		(number, quote_id, quote_number, customer, email, phone, address, job_type, 
		 vat_rate, subtotal, vat_amount, total, status, due_date, notes)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'Unpaid', ?, ?)`,
		invNum, quote.ID, quote.Number, quote.Customer, quote.Email, quote.Phone, quote.Address, quote.JobType,
		quote.VATRate, quote.Subtotal, quote.VATAmount, quote.Total, dueDate, "Generated from quote "+quote.Number)
	if err != nil {
		http.Error(w, "Failed to create invoice: "+err.Error(), http.StatusInternalServerError)
		return
	}

	invID, _ := res.LastInsertId()

	for _, it := range quote.Items {
		_, err := tx.Exec(`INSERT INTO invoice_items 
			(invoice_id, description, qty, unit_price, total_price)
			VALUES (?, ?, ?, ?, ?)`,
			invID, it.Description, it.Qty, it.UnitPrice, it.TotalPrice)
		if err != nil {
			http.Error(w, "Failed to record invoice item: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}

	// Mark quote as accepted
	_, _ = tx.Exec("UPDATE quotes SET status = 'Accepted' WHERE id = ?", quote.ID)

	if err := tx.Commit(); err != nil {
		http.Error(w, "Transaction commit failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Return updated quotes list with invoice notification
	quotes, _ := GetQuotesList()
	RenderPartial(w, "quote_table_partial.html", quotes)
}

func HandleDeleteQuote(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	id := ParseInt(r.FormValue("id"), 0)
	_, _ = database.DB.Exec("DELETE FROM quotes WHERE id = ?", id)

	quotes, _ := GetQuotesList()
	RenderPartial(w, "quote_table_partial.html", quotes)
}
