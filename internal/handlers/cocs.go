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

type COCViewData struct {
	COCs []database.COC
}

func GetCOCsList() ([]database.COC, error) {
	rows, err := database.DB.Query(`SELECT id, code, coc_number, customer, email, job, 
		issue_date, issued_by, COALESCE(notes, ''), COALESCE(file_name, ''), COALESCE(file_path, ''), 
		status, created_at FROM cocs ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []database.COC
	for rows.Next() {
		var c database.COC
		var notes, fn, fp sql.NullString
		if err := rows.Scan(&c.ID, &c.Code, &c.COCNumber, &c.Customer, &c.Email, &c.Job,
			&c.IssueDate, &c.IssuedBy, &notes, &fn, &fp, &c.Status, &c.CreatedAt); err == nil {
			if notes.Valid {
				c.Notes = notes.String
			}
			if fn.Valid {
				c.FileName = fn.String
			}
			if fp.Valid {
				c.FilePath = fp.String
			}
			list = append(list, c)
		}
	}
	return list, nil
}

func HandleCOCs(w http.ResponseWriter, r *http.Request) {
	cocs, err := GetCOCsList()
	if err != nil {
		http.Error(w, "Database error: "+err.Error(), http.StatusInternalServerError)
		return
	}

	data := COCViewData{COCs: cocs}

	if r.Header.Get("HX-Request") == "true" && r.URL.Query().Get("partial") == "true" {
		RenderPartial(w, "admin_cocs_partial.html", data)
		return
	}

	Render(w, r, "cocs.html", data, "cocs", "Certificates of Compliance (COCs) — PP Electrical")
}

func HandleSaveCOC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 25<<20)
	// #nosec G120 -- request body size bounded by http.MaxBytesReader
	if err := r.ParseMultipartForm(25 << 20); err != nil {
		http.Error(w, "File upload error: "+err.Error(), http.StatusBadRequest)
		return
	}

	customer := r.FormValue("customer")
	email := r.FormValue("email")
	job := r.FormValue("job")
	cocNum := r.FormValue("coc_number")
	issueDate := r.FormValue("issue_date")
	issuedBy := r.FormValue("issued_by")
	notes := r.FormValue("notes")

	if customer == "" || email == "" || job == "" || cocNum == "" || issueDate == "" {
		http.Error(w, "Please complete customer, email, job, COC number and issue date.", http.StatusBadRequest)
		return
	}

	fileName, filePath, _ := SaveUploadedFile(r, "file", "uploads/cocs")
	code := fmt.Sprintf("COC-%d", time.Now().UnixNano()%100000000)

	_, err := database.DB.Exec(`INSERT INTO cocs 
		(code, coc_number, customer, email, job, issue_date, issued_by, notes, file_name, file_path, status)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'Issued')`,
		code, cocNum, customer, email, job, issueDate, issuedBy, notes, fileName, filePath)
	if err != nil {
		http.Error(w, "Database error: "+err.Error(), http.StatusInternalServerError)
		return
	}

	cocs, _ := GetCOCsList()
	RenderPartial(w, "admin_cocs_partial.html", COCViewData{COCs: cocs})
}

func HandleDownloadCOCFile(w http.ResponseWriter, r *http.Request) {
	id := ParseInt(r.URL.Query().Get("id"), 0)
	var filePath, fileName string
	err := database.DB.QueryRow("SELECT file_path, file_name FROM cocs WHERE id = ?", id).Scan(&filePath, &fileName)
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

func HandleDeleteCOC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	id := ParseInt(r.FormValue("id"), 0)
	_, _ = database.DB.Exec("DELETE FROM cocs WHERE id = ?", id)

	cocs, _ := GetCOCsList()
	RenderPartial(w, "admin_cocs_partial.html", COCViewData{COCs: cocs})
}
