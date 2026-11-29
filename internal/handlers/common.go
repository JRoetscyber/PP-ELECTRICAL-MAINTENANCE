package handlers

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"p3_website/internal/config"
	"p3_website/internal/database"
	"p3_website/internal/templates"
)

var assetVersion = strconv.FormatInt(time.Now().Unix(), 10)

// BaseData holds common template variables
type BaseData struct {
	Title            string
	ActiveNav        string
	AssetVersion     string
	Business         config.BusinessInfo
	CMS              map[string]database.SiteContent
	TurnstileSiteKey string
	CartCount        int
	User             *database.User
	IsAdmin          bool
	FlashMessage     string
	FlashError       string
	Data             interface{}
}

func Render(w http.ResponseWriter, r *http.Request, tmplName string, data interface{}, activeNav string, title string) {
	cart := GetCartFromCookie(r)
	user := GetUserFromSession(r)

	baseData := BaseData{
		Title:            title,
		ActiveNav:        activeNav,
		AssetVersion:     assetVersion,
		Business:         config.Business,
		CMS:              GetSiteContentsMap(),
		TurnstileSiteKey: GetTurnstileSiteKey(),
		CartCount:        CartItemCount(cart),
		User:             user,
		IsAdmin:          user != nil,
		Data:             data,
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := templates.RenderPage(w, tmplName, baseData); err != nil {
		log.Printf("Template error [%s]: %v", tmplName, err)
		http.Error(w, "Rendering error: "+err.Error(), http.StatusInternalServerError)
	}
}

func RenderPartial(w http.ResponseWriter, tmplName string, data interface{}) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := templates.RenderPartial(w, tmplName, data); err != nil {
		log.Printf("Partial template error [%s]: %v", tmplName, err)
		http.Error(w, "Rendering error: "+err.Error(), http.StatusInternalServerError)
	}
}

// Session & Authentication
func GenerateToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.URLEncoding.EncodeToString(b)
}

func GetUserFromSession(r *http.Request) *database.User {
	cookie, err := r.Cookie("pp_session")
	if err != nil || cookie.Value == "" {
		return nil
	}

	var user database.User
	query := `SELECT u.id, u.email, u.full_name, u.role, u.created_at
		FROM users u
		JOIN sessions s ON u.id = s.user_id
		WHERE s.token = ? AND s.expires_at > ?`

	err = database.DB.QueryRow(query, cookie.Value, time.Now()).Scan(
		&user.ID, &user.Email, &user.FullName, &user.Role, &user.CreatedAt,
	)
	if err != nil {
		return nil
	}
	return &user
}

func isHTTPS(r *http.Request) bool {
	if r == nil {
		return false
	}
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func SetSessionCookie(w http.ResponseWriter, r *http.Request, token string, expires time.Time) {
	// #nosec G124 -- Secure is enabled dynamically for HTTPS/X-Forwarded-Proto while allowing local HTTP dev
	http.SetCookie(w, &http.Cookie{
		Name:     "pp_session",
		Value:    token,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func ClearSessionCookie(w http.ResponseWriter, r *http.Request) {
	// #nosec G124 -- Secure is enabled dynamically for HTTPS/X-Forwarded-Proto while allowing local HTTP dev
	http.SetCookie(w, &http.Cookie{
		Name:     "pp_session",
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func RequireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := GetUserFromSession(r)
		if user == nil {
			if r.Header.Get("HX-Request") == "true" {
				w.Header().Set("HX-Redirect", "/admin/login")
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

// Cart Cookies
func GetCartFromCookie(r *http.Request) []database.CartItem {
	cookie, err := r.Cookie("pp_cart")
	if err != nil || cookie.Value == "" {
		return []database.CartItem{}
	}

	decoded, err := url.QueryUnescape(cookie.Value)
	if err != nil {
		return []database.CartItem{}
	}

	var items []database.CartItem
	if err := json.Unmarshal([]byte(decoded), &items); err != nil {
		return []database.CartItem{}
	}
	return items
}

func SetCartCookie(w http.ResponseWriter, items []database.CartItem) {
	data, err := json.Marshal(items)
	if err != nil {
		return
	}
	// #nosec G124 -- Cart cookie is HttpOnly and SameSite=Lax; HTTPS enforcement handled at TLS/proxy layer
	http.SetCookie(w, &http.Cookie{
		Name:     "pp_cart",
		Value:    url.QueryEscape(string(data)),
		Path:     "/",
		Expires:  time.Now().Add(30 * 24 * time.Hour),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func CartItemCount(items []database.CartItem) int {
	count := 0
	for _, it := range items {
		count += it.Qty
	}
	return count
}

func CartTotal(items []database.CartItem) float64 {
	total := 0.0
	for _, it := range items {
		total += it.Price * float64(it.Qty)
	}
	return total
}

// File Upload helper
func SaveUploadedFile(r *http.Request, formKey string, destDir string) (string, string, error) {
	file, header, err := r.FormFile(formKey)
	if err != nil {
		if err == http.ErrMissingFile {
			return "", "", nil
		}
		return "", "", err
	}
	defer file.Close()

	if err := os.MkdirAll(destDir, 0750); err != nil {
		return "", "", err
	}

	baseName := filepath.Base(strings.ReplaceAll(header.Filename, " ", "_"))
	ext := filepath.Ext(baseName)
	stem := strings.TrimSuffix(baseName, ext)
	if stem == "" {
		stem = "upload"
	}
	safeName := fmt.Sprintf("%d_%s%s", time.Now().UnixNano(), stem, ext)
	targetPath := filepath.Join(destDir, safeName)

	root, err := os.OpenRoot(destDir)
	if err != nil {
		return "", "", err
	}
	defer root.Close()

	dst, err := root.Create(safeName)
	if err != nil {
		return "", "", err
	}
	defer dst.Close()

	if _, err := io.Copy(dst, file); err != nil {
		return "", "", err
	}

	return header.Filename, targetPath, nil
}

// Safe parsing helpers
func ParseFloat(s string, def float64) float64 {
	val, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return def
	}
	return val
}

func ParseInt(s string, def int) int {
	val, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return def
	}
	return val
}

func NullString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{Valid: false}
	}
	return sql.NullString{String: s, Valid: true}
}
