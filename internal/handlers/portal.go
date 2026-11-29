package handlers

import (
	"database/sql"
	"net/http"
	"strings"

	"p3_website/internal/database"
)

type CustomerPortalData struct {
	Email    string
	Quotes   []database.Quote
	Invoices []database.Invoice
	Orders   []database.Order
	Bookings []database.Booking
	COCs     []database.COC
}

func HandlePortal(w http.ResponseWriter, r *http.Request) {
	email := strings.TrimSpace(r.URL.Query().Get("email"))
	var portalData *CustomerPortalData

	if email != "" {
		portalData = fetchCustomerData(email)
	}

	Render(w, r, "portal.html", portalData, "portal", "Customer Portal — PP Electrical")
}

func HandlePortalSearch(w http.ResponseWriter, r *http.Request) {
	email := strings.TrimSpace(r.FormValue("email"))
	if email == "" {
		email = strings.TrimSpace(r.URL.Query().Get("email"))
	}

	if email == "" {
		http.Error(w, "Please enter your email address.", http.StatusBadRequest)
		return
	}

	portalData := fetchCustomerData(email)
	RenderPartial(w, "portal_results.html", portalData)
}

func fetchCustomerData(email string) *CustomerPortalData {
	emailLower := strings.ToLower(email)
	data := &CustomerPortalData{Email: email}

	// 1. Quotes
	qRows, err := database.DB.Query(`SELECT id, number, customer, email, phone, job_type, subtotal, vat_amount, total, status, created_at 
		FROM quotes WHERE LOWER(email) = ? ORDER BY id DESC`, emailLower)
	if err == nil {
		defer qRows.Close()
		for qRows.Next() {
			var q database.Quote
			if err := qRows.Scan(&q.ID, &q.Number, &q.Customer, &q.Email, &q.Phone, &q.JobType, &q.Subtotal, &q.VATAmount, &q.Total, &q.Status, &q.CreatedAt); err == nil {
				data.Quotes = append(data.Quotes, q)
			}
		}
	}

	// 2. Invoices
	iRows, err := database.DB.Query(`SELECT id, number, customer, email, phone, job_type, subtotal, vat_amount, total, status, COALESCE(due_date,''), COALESCE(paid_date,''), created_at 
		FROM invoices WHERE LOWER(email) = ? ORDER BY id DESC`, emailLower)
	if err == nil {
		defer iRows.Close()
		for iRows.Next() {
			var inv database.Invoice
			if err := iRows.Scan(&inv.ID, &inv.Number, &inv.Customer, &inv.Email, &inv.Phone, &inv.JobType, &inv.Subtotal, &inv.VATAmount, &inv.Total, &inv.Status, &inv.DueDate, &inv.PaidDate, &inv.CreatedAt); err == nil {
				data.Invoices = append(data.Invoices, inv)
			}
		}
	}

	// 3. Orders
	oRows, err := database.DB.Query(`SELECT id, order_number, customer_name, phone, email, delivery_address, total_amount, status, created_at 
		FROM orders WHERE LOWER(email) = ? ORDER BY id DESC`, emailLower)
	if err == nil {
		defer oRows.Close()
		for oRows.Next() {
			var o database.Order
			if err := oRows.Scan(&o.ID, &o.OrderNumber, &o.CustomerName, &o.Phone, &o.Email, &o.DeliveryAddress, &o.TotalAmount, &o.Status, &o.CreatedAt); err == nil {
				data.Orders = append(data.Orders, o)
			}
		}
	}

	// 4. Bookings
	bRows, err := database.DB.Query(`SELECT id, number, customer, phone, email, service, preferred_date, preferred_time, status, created_at 
		FROM bookings WHERE LOWER(email) = ? ORDER BY id DESC`, emailLower)
	if err == nil {
		defer bRows.Close()
		for bRows.Next() {
			var b database.Booking
			if err := bRows.Scan(&b.ID, &b.Number, &b.Customer, &b.Phone, &b.Email, &b.Service, &b.PreferredDate, &b.PreferredTime, &b.Status, &b.CreatedAt); err == nil {
				data.Bookings = append(data.Bookings, b)
			}
		}
	}

	// 5. COCs
	cRows, err := database.DB.Query(`SELECT id, code, coc_number, customer, email, job, issue_date, issued_by, COALESCE(file_name,''), COALESCE(file_path,''), status, created_at 
		FROM cocs WHERE LOWER(email) = ? ORDER BY id DESC`, emailLower)
	if err == nil {
		defer cRows.Close()
		for cRows.Next() {
			var c database.COC
			var fn, fp sql.NullString
			if err := cRows.Scan(&c.ID, &c.Code, &c.COCNumber, &c.Customer, &c.Email, &c.Job, &c.IssueDate, &c.IssuedBy, &fn, &fp, &c.Status, &c.CreatedAt); err == nil {
				if fn.Valid {
					c.FileName = fn.String
				}
				if fp.Valid {
					c.FilePath = fp.String
				}
				data.COCs = append(data.COCs, c)
			}
		}
	}

	return data
}
