package handlers

import (
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"p3_website/internal/database"
)

type DBRequestViewData struct {
	Requests []database.DBRequest
	Request  *database.DBRequest
	Stats    struct {
		Total    int
		Received int
		Review   int
		Quoted   int
	}
}

func HandleCustomDB(w http.ResponseWriter, r *http.Request) {
	Render(w, r, "custom_db.html", nil, "db", "Custom Distribution Boards — PP Electrical")
}

func HandleSubmitCustomDB(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// 20 MB max file size
	r.Body = http.MaxBytesReader(w, r.Body, 20<<20)
	// #nosec G120 -- request body size bounded by http.MaxBytesReader
	if err := r.ParseMultipartForm(20 << 20); err != nil {
		http.Error(w, "Failed to parse form: "+err.Error(), http.StatusBadRequest)
		return
	}

	if !VerifyTurnstile(r) {
		http.Error(w, "Please complete the human verification check and try again.", http.StatusBadRequest)
		return
	}

	customer := r.FormValue("customer")
	phone := r.FormValue("phone")
	email := r.FormValue("email")
	application := r.FormValue("application")
	supply := r.FormValue("supply")
	boardSize := r.FormValue("board_size")
	boardType := r.FormValue("board_type")
	circuits := r.FormValue("circuits")
	protection := r.FormValue("protection")
	automation := r.FormValue("automation")
	special := r.FormValue("special")

	if customer == "" || phone == "" || email == "" || boardSize == "" {
		http.Error(w, "Please complete customer/company, phone, email, and board size.", http.StatusBadRequest)
		return
	}

	fileName, filePath, err := SaveUploadedFile(r, "file", "uploads/db_drawings")
	if err != nil {
		logError("Drawing upload failed: " + err.Error())
	}

	ref := fmt.Sprintf("DB-%d", time.Now().UnixNano()%100000000)

	res, err := database.DB.Exec(`INSERT INTO db_requests 
		(reference, customer, phone, email, application, supply, board_size, board_type, 
		 circuits, protection, automation, special_requirements, file_name, file_path, status)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'Received')`,
		ref, customer, phone, email, application, supply, boardSize, boardType,
		circuits, protection, automation, special, fileName, filePath)
	if err != nil {
		http.Error(w, "Failed to save request: "+err.Error(), http.StatusInternalServerError)
		return
	}

	id, _ := res.LastInsertId()

	req := &database.DBRequest{
		ID:                  int(id),
		Reference:           ref,
		Customer:            customer,
		Phone:               phone,
		Email:               email,
		Application:         application,
		Supply:              supply,
		BoardSize:           boardSize,
		BoardType:           boardType,
		Circuits:            circuits,
		Protection:          protection,
		Automation:          automation,
		SpecialRequirements: special,
		FileName:            fileName,
		FilePath:            filePath,
		Status:              "Received",
		CreatedAt:           time.Now(),
	}

	RenderPartial(w, "db_success.html", req)
	NotifyCustomDBCreated(req)
}

func HandleAdminDBRequests(w http.ResponseWriter, r *http.Request) {
	rows, err := database.DB.Query(`SELECT id, reference, customer, phone, email, application, supply, 
		board_size, board_type, circuits, protection, automation, special_requirements, 
		COALESCE(file_name, ''), COALESCE(file_path, ''), status, created_at 
		FROM db_requests ORDER BY id DESC`)
	if err != nil {
		http.Error(w, "Database error: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var list []database.DBRequest
	stats := struct {
		Total    int
		Received int
		Review   int
		Quoted   int
	}{}

	for rows.Next() {
		var req database.DBRequest
		var fn, fp sql.NullString
		if err := rows.Scan(&req.ID, &req.Reference, &req.Customer, &req.Phone, &req.Email, &req.Application,
			&req.Supply, &req.BoardSize, &req.BoardType, &req.Circuits, &req.Protection, &req.Automation,
			&req.SpecialRequirements, &fn, &fp, &req.Status, &req.CreatedAt); err == nil {
			if fn.Valid {
				req.FileName = fn.String
			}
			if fp.Valid {
				req.FilePath = fp.String
			}
			list = append(list, req)
			stats.Total++
			switch req.Status {
			case "Received":
				stats.Received++
			case "Under Review":
				stats.Review++
			case "Quoted":
				stats.Quoted++
			}
		}
	}

	data := DBRequestViewData{
		Requests: list,
		Stats:    stats,
	}

	if r.Header.Get("HX-Request") == "true" && r.URL.Query().Get("partial") == "true" {
		RenderPartial(w, "admin_dbrequests_partial.html", data)
		return
	}

	Render(w, r, "admin_dbrequests.html", data, "admin-db", "Custom DB Requests — Admin")
}

func HandleAdminDBRequestStatus(w http.ResponseWriter, r *http.Request) {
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

	_, _ = database.DB.Exec("UPDATE db_requests SET status = ? WHERE id = ?", status, id)

	HandleAdminDBRequests(w, r)
}

func HandleDownloadDBFile(w http.ResponseWriter, r *http.Request) {
	id := ParseInt(r.URL.Query().Get("id"), 0)
	var filePath, fileName string
	err := database.DB.QueryRow("SELECT file_path, file_name FROM db_requests WHERE id = ?", id).Scan(&filePath, &fileName)
	if err != nil || filePath == "" {
		http.Error(w, "File not found", http.StatusNotFound)
		return
	}

	cleanPath := filepath.Clean(filePath)
	if _, err := os.Stat(cleanPath); os.IsNotExist(err) {
		http.Error(w, "File does not exist on disk", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileName))
	http.ServeFile(w, r, cleanPath)
}

func logError(msg string) {
	// Simple logger
	fmt.Println("[ERROR]", msg)
}
