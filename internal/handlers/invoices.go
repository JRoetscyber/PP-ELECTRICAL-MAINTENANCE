package handlers

import (
	"database/sql"
	"net/http"
	"time"

	"p3_website/internal/config"
	"p3_website/internal/database"
)

type InvoiceViewData struct {
	Invoices    []database.Invoice
	Business    config.BusinessInfo
	TotalCount  int
	Outstanding float64
	Paid        float64
	Overdue     int
}

func GetInvoicesList() ([]database.Invoice, float64, float64, int, error) {
	rows, err := database.DB.Query(`SELECT id, number, quote_id, COALESCE(quote_number, ''), customer, email, phone, 
		COALESCE(address, ''), COALESCE(job_type, ''), vat_rate, subtotal, vat_amount, total, 
		status, COALESCE(due_date, ''), COALESCE(paid_date, ''), COALESCE(payment_reference, ''), 
		COALESCE(notes, ''), created_at 
		FROM invoices ORDER BY id DESC`)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	defer rows.Close()

	var list []database.Invoice
	var outstanding, paid float64
	var overdue int

	for rows.Next() {
		var inv database.Invoice
		var qID sql.NullInt64
		if err := rows.Scan(&inv.ID, &inv.Number, &qID, &inv.QuoteNumber, &inv.Customer, &inv.Email, &inv.Phone,
			&inv.Address, &inv.JobType, &inv.VATRate, &inv.Subtotal, &inv.VATAmount, &inv.Total,
			&inv.Status, &inv.DueDate, &inv.PaidDate, &inv.PaymentReference, &inv.Notes, &inv.CreatedAt); err == nil {
			if qID.Valid {
				idVal := int(qID.Int64)
				inv.QuoteID = &idVal
			}

			if inv.Status == "Paid" {
				paid += inv.Total
			} else {
				outstanding += inv.Total
				if inv.IsOverdue() {
					overdue++
				}
			}

			list = append(list, inv)
		}
	}

	return list, outstanding, paid, overdue, nil
}

func GetInvoiceByID(id int) (*database.Invoice, error) {
	var inv database.Invoice
	var qID sql.NullInt64
	err := database.DB.QueryRow(`SELECT id, number, quote_id, COALESCE(quote_number, ''), customer, email, phone, 
		COALESCE(address, ''), COALESCE(job_type, ''), vat_rate, subtotal, vat_amount, total, 
		status, COALESCE(due_date, ''), COALESCE(paid_date, ''), COALESCE(payment_reference, ''), 
		COALESCE(notes, ''), created_at 
		FROM invoices WHERE id = ?`, id).Scan(
		&inv.ID, &inv.Number, &qID, &inv.QuoteNumber, &inv.Customer, &inv.Email, &inv.Phone,
		&inv.Address, &inv.JobType, &inv.VATRate, &inv.Subtotal, &inv.VATAmount, &inv.Total,
		&inv.Status, &inv.DueDate, &inv.PaidDate, &inv.PaymentReference, &inv.Notes, &inv.CreatedAt)
	if err != nil {
		return nil, err
	}
	if qID.Valid {
		idVal := int(qID.Int64)
		inv.QuoteID = &idVal
	}

	iRows, err := database.DB.Query("SELECT id, invoice_id, description, qty, unit_price, total_price FROM invoice_items WHERE invoice_id = ?", id)
	if err == nil {
		defer iRows.Close()
		for iRows.Next() {
			var it database.InvoiceItem
			if err := iRows.Scan(&it.ID, &it.InvoiceID, &it.Description, &it.Qty, &it.UnitPrice, &it.TotalPrice); err == nil {
				inv.Items = append(inv.Items, it)
			}
		}
	}

	return &inv, nil
}

func HandleInvoices(w http.ResponseWriter, r *http.Request) {
	invoices, out, paid, overdue, err := GetInvoicesList()
	if err != nil {
		http.Error(w, "Failed to load invoices: "+err.Error(), http.StatusInternalServerError)
		return
	}

	data := InvoiceViewData{
		Invoices:    invoices,
		Business:    config.Business,
		TotalCount:  len(invoices),
		Outstanding: out,
		Paid:        paid,
		Overdue:     overdue,
	}

	Render(w, r, "invoices.html", data, "invoices", "Invoices & Payments — PP Electrical")
}

func HandlePreviewInvoice(w http.ResponseWriter, r *http.Request) {
	id := ParseInt(r.URL.Query().Get("id"), 0)
	inv, err := GetInvoiceByID(id)
	if err != nil {
		http.Error(w, "Invoice not found: "+err.Error(), http.StatusNotFound)
		return
	}

	data := struct {
		Invoice  *database.Invoice
		Business config.BusinessInfo
	}{
		Invoice:  inv,
		Business: config.Business,
	}

	RenderPartial(w, "invoice_preview_modal.html", data)
}

func HandleRecordPayment(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	id := ParseInt(r.FormValue("id"), 0)
	ref := r.FormValue("reference")
	if id <= 0 {
		http.Error(w, "Invalid invoice ID", http.StatusBadRequest)
		return
	}

	paidDate := time.Now().Format("2006-01-02")
	_, err := database.DB.Exec("UPDATE invoices SET status = 'Paid', paid_date = ?, payment_reference = ? WHERE id = ?", paidDate, ref, id)
	if err != nil {
		http.Error(w, "Database error: "+err.Error(), http.StatusInternalServerError)
		return
	}

	invoices, out, paid, overdue, _ := GetInvoicesList()
	data := InvoiceViewData{
		Invoices:    invoices,
		Business:    config.Business,
		TotalCount:  len(invoices),
		Outstanding: out,
		Paid:        paid,
		Overdue:     overdue,
	}

	RenderPartial(w, "invoice_table_partial.html", data)
}

func HandleSetInvoiceDueDate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	id := ParseInt(r.FormValue("id"), 0)
	dueDate := r.FormValue("due_date")
	if id <= 0 || dueDate == "" {
		http.Error(w, "Invalid input", http.StatusBadRequest)
		return
	}

	_, _ = database.DB.Exec("UPDATE invoices SET due_date = ? WHERE id = ?", dueDate, id)

	invoices, out, paid, overdue, _ := GetInvoicesList()
	data := InvoiceViewData{
		Invoices:    invoices,
		Business:    config.Business,
		TotalCount:  len(invoices),
		Outstanding: out,
		Paid:        paid,
		Overdue:     overdue,
	}

	RenderPartial(w, "invoice_table_partial.html", data)
}
