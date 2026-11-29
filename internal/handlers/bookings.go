package handlers

import (
	"database/sql"
	"fmt"
	"net/http"
	"time"

	"p3_website/internal/database"
)

type BookingViewData struct {
	Bookings  []database.Booking
	Booking   *database.Booking
	Total     int
	Requested int
	Confirmed int
	Completed int
}

func GetBookingsList() ([]database.Booking, int, int, int, error) {
	rows, err := database.DB.Query(`SELECT id, number, customer, phone, email, service, 
		preferred_date, preferred_time, COALESCE(address, ''), COALESCE(notes, ''), status, created_at 
		FROM bookings ORDER BY id DESC`)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	defer rows.Close()

	var list []database.Booking
	var requested, confirmed, completed int

	for rows.Next() {
		var b database.Booking
		var addr, notes sql.NullString
		if err := rows.Scan(&b.ID, &b.Number, &b.Customer, &b.Phone, &b.Email, &b.Service,
			&b.PreferredDate, &b.PreferredTime, &addr, &notes, &b.Status, &b.CreatedAt); err == nil {
			if addr.Valid {
				b.Address = addr.String
			}
			if notes.Valid {
				b.Notes = notes.String
			}
			list = append(list, b)

			switch b.Status {
			case "Requested":
				requested++
			case "Confirmed":
				confirmed++
			case "Completed":
				completed++
			}
		}
	}

	return list, requested, confirmed, completed, nil
}

func HandleBookings(w http.ResponseWriter, r *http.Request) {
	Render(w, r, "bookings.html", nil, "bookings", "Bookings & Appointments — PP Electrical")
}

func HandleCreateBooking(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if !VerifyTurnstile(r) {
		http.Error(w, "Please complete the human verification check and try again.", http.StatusBadRequest)
		return
	}

	customer := r.FormValue("customer")
	phone := r.FormValue("phone")
	email := r.FormValue("email")
	service := r.FormValue("service")
	date := r.FormValue("preferred_date")
	timeStr := r.FormValue("preferred_time")
	address := r.FormValue("address")
	notes := r.FormValue("notes")

	if customer == "" || phone == "" || email == "" || date == "" || timeStr == "" {
		http.Error(w, "Please complete your name, phone, email, preferred date, and time.", http.StatusBadRequest)
		return
	}

	bookNum := fmt.Sprintf("BK-%d", time.Now().UnixNano()%100000000)

	res, err := database.DB.Exec(`INSERT INTO bookings 
		(number, customer, phone, email, service, preferred_date, preferred_time, address, notes, status)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'Requested')`,
		bookNum, customer, phone, email, service, date, timeStr, address, notes)
	if err != nil {
		http.Error(w, "Failed to create booking: "+err.Error(), http.StatusInternalServerError)
		return
	}

	id, _ := res.LastInsertId()

	booking := &database.Booking{
		ID:            int(id),
		Number:        bookNum,
		Customer:      customer,
		Phone:         phone,
		Email:         email,
		Service:       service,
		PreferredDate: date,
		PreferredTime: timeStr,
		Address:       address,
		Notes:         notes,
		Status:        "Requested",
		CreatedAt:     time.Now(),
	}

	RenderPartial(w, "booking_success.html", booking)
	NotifyBookingCreated(booking)
}

func HandleAdminBookings(w http.ResponseWriter, r *http.Request) {
	bookings, req, conf, comp, err := GetBookingsList()
	if err != nil {
		http.Error(w, "Database error: "+err.Error(), http.StatusInternalServerError)
		return
	}

	data := BookingViewData{
		Bookings:  bookings,
		Total:     len(bookings),
		Requested: req,
		Confirmed: conf,
		Completed: comp,
	}

	if r.Header.Get("HX-Request") == "true" && r.URL.Query().Get("partial") == "true" {
		RenderPartial(w, "admin_bookings_partial.html", data)
		return
	}

	Render(w, r, "admin_bookings.html", data, "admin-bookings", "Bookings Register — Admin")
}

func HandleUpdateBookingStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	id := ParseInt(r.FormValue("id"), 0)
	status := r.FormValue("status")
	if id <= 0 || status == "" {
		http.Error(w, "Invalid parameters", http.StatusBadRequest)
		return
	}

	_, _ = database.DB.Exec("UPDATE bookings SET status = ? WHERE id = ?", status, id)

	bookings, req, conf, comp, _ := GetBookingsList()
	data := BookingViewData{
		Bookings:  bookings,
		Total:     len(bookings),
		Requested: req,
		Confirmed: conf,
		Completed: comp,
	}

	RenderPartial(w, "admin_bookings_partial.html", data)
}

func HandleDeleteBooking(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	id := ParseInt(r.FormValue("id"), 0)
	_, _ = database.DB.Exec("DELETE FROM bookings WHERE id = ?", id)

	bookings, req, conf, comp, _ := GetBookingsList()
	data := BookingViewData{
		Bookings:  bookings,
		Total:     len(bookings),
		Requested: req,
		Confirmed: conf,
		Completed: comp,
	}

	RenderPartial(w, "admin_bookings_partial.html", data)
}
