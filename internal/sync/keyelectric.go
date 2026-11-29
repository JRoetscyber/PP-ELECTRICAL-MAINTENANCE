package sync

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	stdsync "sync"
	"time"

	"p3_website/internal/database"
)

const (
	defaultBaseURL   = "https://keyelectric.co.za"
	defaultUserAgent = "PPElectricalCatalogSync/1.0 (+https://ppelectrical.co.za)"
	defaultMarkup    = 1.20
	defaultDelayMS   = 2000 // 0.5 RPS default
	minDelayMS       = 1000 // never faster than 1 RPS
	perPage          = 50
	maxImageBytes    = 5 * 1024 * 1024
	imageRelDir      = "uploads/products/keyelectric"
)

type SyncStatus struct {
	Running         bool
	LastStartedAt   time.Time
	LastCompletedAt time.Time
	TotalPages      int
	CurrentPage     int
	ProductsSynced  int
	ImagesSaved     int
	LastError       string
}

var (
	statusMu syncStatusState
)

type syncStatusState struct {
	mu     stdsync.Mutex
	status SyncStatus
}

func GetSyncStatus() SyncStatus {
	statusMu.mu.Lock()
	defer statusMu.mu.Unlock()
	return statusMu.status
}

func setSyncRunning(running bool) bool {
	statusMu.mu.Lock()
	defer statusMu.mu.Unlock()
	if running && statusMu.status.Running {
		return false
	}
	statusMu.status.Running = running
	if running {
		statusMu.status.LastStartedAt = time.Now()
		statusMu.status.CurrentPage = 0
		statusMu.status.TotalPages = 0
		statusMu.status.ProductsSynced = 0
		statusMu.status.ImagesSaved = 0
		statusMu.status.LastError = ""
	} else {
		statusMu.status.LastCompletedAt = time.Now()
	}
	return true
}

func updateSyncProgress(page, totalPages, synced, images int) {
	statusMu.mu.Lock()
	defer statusMu.mu.Unlock()
	statusMu.status.CurrentPage = page
	statusMu.status.TotalPages = totalPages
	statusMu.status.ProductsSynced = synced
	statusMu.status.ImagesSaved = images
}

func setSyncError(err error) {
	statusMu.mu.Lock()
	defer statusMu.mu.Unlock()
	if err != nil {
		statusMu.status.LastError = err.Error()
	}
}

type wcProduct struct {
	ID                int          `json:"id"`
	Name              string       `json:"name"`
	Slug              string       `json:"slug"`
	SKU               string       `json:"sku"`
	ShortDescription  string       `json:"short_description"`
	Description       string       `json:"description"`
	IsInStock         bool         `json:"is_in_stock"`
	LowStockRemaining *int         `json:"low_stock_remaining"`
	StockAvailability wcStockAvail `json:"stock_availability"`
	Prices            wcPrices     `json:"prices"`
	Images            []wcImage    `json:"images"`
	Categories        []wcCategory `json:"categories"`
}

type wcStockAvail struct {
	Text string `json:"text"`
}

type wcPrices struct {
	Price             string `json:"price"`
	RegularPrice      string `json:"regular_price"`
	CurrencyMinorUnit int    `json:"currency_minor_unit"`
}

type wcImage struct {
	Src string `json:"src"`
}

type wcCategory struct {
	Name string `json:"name"`
}

var (
	reScriptStyle = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	reKeyPdfPara  = regexp.MustCompile(`(?is)<p[^>]*>\s*<a[^>]+keyelectric\.co\.za[^>]*\.pdf[^>]*>.*?</a>\s*</p>`)
	reBlockEnd    = regexp.MustCompile(`(?is)</(p|div|li|h[1-6]|tr)>|<br\s*/?>`)
	reListItem    = regexp.MustCompile(`(?is)<li[^>]*>`)
	reHTMLTag     = regexp.MustCompile(`<[^>]+>`)
	reMultiSpace  = regexp.MustCompile(`[ \t]+`)
	reMultiNL     = regexp.MustCompile(`\n{3,}`)
	reDigits      = regexp.MustCompile(`\d+`)
)

func getEnvFloat(key string, fallback float64) float64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f <= 0 {
		return fallback
	}
	return f
}

func getEnvInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func nextSunday2300SAST(now time.Time) time.Time {
	sast := time.FixedZone("SAST", 2*60*60) // UTC+2
	local := now.In(sast)
	daysUntilSunday := (int(time.Sunday) - int(local.Weekday()) + 7) % 7
	target := time.Date(local.Year(), local.Month(), local.Day()+daysUntilSunday, 23, 0, 0, 0, sast)
	if !target.After(local) {
		target = target.AddDate(0, 0, 7)
	}
	return target
}

func StartDailyScheduler(ctx context.Context) {
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("KEY_ELECTRIC_SYNC_ENABLED")), "true") {
		return
	}

	nextRun := nextSunday2300SAST(time.Now())
	log.Printf("Key Electrical weekly catalog sync enabled (next run: %s)", nextRun.Format("2006-01-02 15:04 MST"))
	go func() {
		for {
			wait := time.Until(nextRun)
			if wait < time.Second {
				wait = time.Second
			}
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				if err := RunKeyElectricSync(ctx); err != nil {
					log.Printf("Key Electrical scheduled sync error: %v", err)
				}
				nextRun = nextSunday2300SAST(time.Now())
				log.Printf("Key Electrical next scheduled sync: %s", nextRun.Format("2006-01-02 15:04 MST"))
			}
		}
	}()
}

// TriggerAsyncSync starts a sync in the background if one isn't already running.
func TriggerAsyncSync() bool {
	if !setSyncRunning(true) {
		return false
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Hour)
		defer cancel()
		if err := runSyncInternal(ctx, true); err != nil {
			log.Printf("Key Electrical manual sync error: %v", err)
			setSyncError(err)
		}
		setSyncRunning(false)
	}()
	return true
}

// StartImageURLBackfill fills in missing supplier image URLs shortly after startup by running a
// catalog-only sync (no image downloads, ~122 API requests at the normal rate limit).
// This lets the shop show supplier images immediately after a deploy.
func StartImageURLBackfill(ctx context.Context) {
	go func() {
		t := time.NewTimer(20 * time.Second)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}

		var missing int
		if err := database.DB.QueryRow(
			"SELECT COUNT(*) FROM products WHERE source = 'keyelectric' AND (image_url IS NULL OR image_url = '')",
		).Scan(&missing); err != nil {
			return
		}

		var total int
		_ = database.DB.QueryRow("SELECT COUNT(*) FROM products WHERE source = 'keyelectric'").Scan(&total)
		// Run when there are no synced products yet with URLs, or any existing ones are missing a URL
		if missing == 0 && total > 0 {
			return
		}
		if !strings.EqualFold(strings.TrimSpace(os.Getenv("KEY_ELECTRIC_SYNC_ENABLED")), "true") && total == 0 {
			return
		}

		if !setSyncRunning(true) {
			return
		}
		defer setSyncRunning(false)
		log.Printf("Key Electrical image URL backfill starting (%d products missing image URLs)", missing)
		if err := runSyncInternal(ctx, false); err != nil {
			log.Printf("Key Electrical image URL backfill error: %v", err)
			setSyncError(err)
		}
	}()
}

// RunKeyElectricSync runs a full rate-limited sync synchronously.
func RunKeyElectricSync(ctx context.Context) error {
	if !setSyncRunning(true) {
		return errors.New("sync already running")
	}
	defer setSyncRunning(false)

	err := runSyncInternal(ctx, true)
	if err != nil {
		setSyncError(err)
	}
	return err
}

func runSyncInternal(ctx context.Context, withImages bool) error {
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("KEY_ELECTRIC_BASE_URL")), "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}

	parsedBase, err := url.Parse(baseURL)
	if err != nil || parsedBase.Scheme != "https" || parsedBase.Host == "" {
		return fmt.Errorf("invalid KEY_ELECTRIC_BASE_URL: %q", baseURL)
	}

	markup := getEnvFloat("KEY_ELECTRIC_MARKUP", defaultMarkup)
	delayMS := getEnvInt("KEY_ELECTRIC_DELAY_MS", defaultDelayMS)
	if delayMS < minDelayMS {
		delayMS = minDelayMS
	}
	delay := time.Duration(delayMS) * time.Millisecond
	maxPages := getEnvInt("KEY_ELECTRIC_MAX_PAGES", 0)

	if err := os.MkdirAll(imageRelDir, 0750); err != nil {
		return fmt.Errorf("create image dir: %w", err)
	}

	client := &http.Client{Timeout: 30 * time.Second}
	var lastReq time.Time

	waitSlot := func() error {
		if !lastReq.IsZero() {
			elapsed := time.Since(lastReq)
			if elapsed < delay {
				t := time.NewTimer(delay - elapsed)
				select {
				case <-ctx.Done():
					t.Stop()
					return ctx.Err()
				case <-t.C:
				}
			}
		}
		lastReq = time.Now()
		return nil
	}

	fetchWithBackoff := func(rawURL string) (*http.Response, error) {
		u, err := url.Parse(rawURL)
		if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, parsedBase.Host) {
			return nil, fmt.Errorf("disallowed URL host: %s", rawURL)
		}

		for attempt := 0; attempt < 3; attempt++ {
			if err := waitSlot(); err != nil {
				return nil, err
			}
			// #nosec G704 -- URL scheme and host are strictly validated against parsedBase.Host above
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
			if err != nil {
				return nil, err
			}
			req.Header.Set("User-Agent", defaultUserAgent)
			req.Header.Set("Accept", "application/json,image/*;q=0.9,*/*;q=0.8")

			// #nosec G107,G704 -- URL host is strictly validated against parsedBase.Host above
			resp, err := client.Do(req)
			if err != nil {
				if attempt == 2 {
					return nil, err
				}
				time.Sleep(time.Duration(attempt+1) * 5 * time.Second)
				continue
			}

			if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
				retrySec := (attempt + 1) * 10
				if ra := resp.Header.Get("Retry-After"); ra != "" {
					if parsed, perr := strconv.Atoi(strings.TrimSpace(ra)); perr == nil && parsed > 0 && parsed <= 120 {
						retrySec = parsed
					}
				}
				_ = resp.Body.Close()
				// #nosec G706 -- numeric status code and bounded integer backoff
				log.Printf("Key Electrical rate limit (%d), backing off %ds", resp.StatusCode, retrySec)
				t := time.NewTimer(time.Duration(retrySec) * time.Second)
				select {
				case <-ctx.Done():
					t.Stop()
					return nil, ctx.Err()
				case <-t.C:
				}
				continue
			}

			return resp, nil
		}
		return nil, errors.New("exhausted retries")
	}

	syncStart := time.Now().UTC()
	totalPages := 1
	syncedCount := 0
	imagesSaved := 0

	type pendingImage struct {
		id   int
		slug string
		src  string
	}
	var pendingImages []pendingImage

	log.Printf("Starting Key Electrical catalog sync (markup=%.2fx, delay=%s)", markup, delay)

	for page := 1; page <= totalPages; page++ {
		if maxPages > 0 && page > maxPages {
			break
		}

		apiURL := fmt.Sprintf("%s/wp-json/wc/store/v1/products?per_page=%d&page=%d", baseURL, perPage, page)
		resp, err := fetchWithBackoff(apiURL)
		if err != nil {
			return fmt.Errorf("fetch page %d: %w", page, err)
		}

		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			return fmt.Errorf("unexpected status %d on page %d", resp.StatusCode, page)
		}

		if tp := resp.Header.Get("X-WP-TotalPages"); tp != "" {
			if n, convErr := strconv.Atoi(tp); convErr == nil && n > 0 {
				totalPages = n
			}
		}

		var items []wcProduct
		decErr := json.NewDecoder(io.LimitReader(resp.Body, 10*1024*1024)).Decode(&items)
		_ = resp.Body.Close()
		if decErr != nil {
			return fmt.Errorf("decode page %d: %w", page, decErr)
		}

		if len(items) == 0 {
			break
		}

		for _, item := range items {
			if ctx.Err() != nil {
				return ctx.Err()
			}

			srcImg := ""
			if len(item.Images) > 0 {
				srcImg = strings.TrimSpace(item.Images[0].Src)
			}

			// Phase 1: upsert product data immediately (keeps any existing local image path)
			if err := upsertSyncedProduct(item, markup, "", srcImg, syncStart); err != nil {
				log.Printf("Key Electrical upsert error (id=%d): %v", item.ID, err)
				continue
			}
			syncedCount++

			if srcImg != "" {
				pendingImages = append(pendingImages, pendingImage{id: item.ID, slug: item.Slug, src: srcImg})
			}
		}

		updateSyncProgress(page, totalPages, syncedCount, imagesSaved)
		log.Printf("Key Electrical sync progress: page %d/%d (%d products)", page, totalPages, syncedCount)
	}

	// Mark missing Key Electrical items as out-of-stock only if we completed a full sync
	if maxPages == 0 && syncedCount > 0 {
		_, _ = database.DB.Exec(
			"UPDATE products SET stock = 0 WHERE source = 'keyelectric' AND (synced_at IS NULL OR synced_at < ?)",
			syncStart,
		)
	}

	// Phase 2: download images into the persistent uploads volume (skips files already on disk)
	if !withImages {
		pendingImages = nil
	}
	for i, pi := range pendingImages {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		localWebPath, downloaded, imgErr := ensureProductImage(pi.id, pi.slug, pi.src, fetchWithBackoff)
		if imgErr != nil {
			log.Printf("Key Electrical image skip (id=%d): %v", pi.id, imgErr)
			continue
		}
		if downloaded {
			imagesSaved++
		}
		_, _ = database.DB.Exec(
			"UPDATE products SET image_path = ? WHERE source = 'keyelectric' AND external_id = ?",
			localWebPath, fmt.Sprintf("ke-%d", pi.id),
		)
		if i%25 == 0 {
			updateSyncProgress(totalPages, totalPages, syncedCount, imagesSaved)
		}
	}
	updateSyncProgress(totalPages, totalPages, syncedCount, imagesSaved)

	log.Printf("Key Electrical catalog sync finished: %d products synced, %d new images saved", syncedCount, imagesSaved)
	return nil
}

func ensureProductImage(id int, slug, srcURL string, fetchFn func(string) (*http.Response, error)) (string, bool, error) {
	u, err := url.Parse(strings.TrimSpace(srcURL))
	if err != nil {
		return "", false, err
	}
	ext := strings.ToLower(filepath.Ext(u.Path))
	switch ext {
	case ".webp", ".jpg", ".jpeg", ".png":
	default:
		ext = ".jpg"
	}

	safeSlug := database.Slugify(slug)
	if safeSlug == "" {
		safeSlug = "item"
	}
	if len(safeSlug) > 60 {
		safeSlug = safeSlug[:60]
	}

	filename := fmt.Sprintf("ke-%d-%s%s", id, safeSlug, ext)
	diskPath := filepath.Clean(filepath.Join(imageRelDir, filename))
	absBase, _ := filepath.Abs(imageRelDir)
	absTarget, _ := filepath.Abs(diskPath)
	if !strings.HasPrefix(absTarget, absBase+string(filepath.Separator)) {
		return "", false, errors.New("invalid image path")
	}

	webPath := "/" + filepath.ToSlash(diskPath)

	if info, statErr := os.Stat(diskPath); statErr == nil && info.Size() > 0 {
		return webPath, false, nil
	}

	resp, err := fetchFn(srcURL)
	if err != nil {
		return "", false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("image status %d", resp.StatusCode)
	}

	// #nosec G304 -- diskPath is sanitized and prefix-checked against imageRelDir above
	out, err := os.Create(diskPath)
	if err != nil {
		return "", false, err
	}

	written, copyErr := io.Copy(out, io.LimitReader(resp.Body, maxImageBytes))
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil || written == 0 {
		_ = os.Remove(diskPath)
		if copyErr != nil {
			return "", false, copyErr
		}
		if closeErr != nil {
			return "", false, closeErr
		}
		return "", false, errors.New("empty image")
	}

	return webPath, true, nil
}

func upsertSyncedProduct(item wcProduct, markup float64, imgPath, imageURL string, syncTime time.Time) error {
	name := strings.TrimSpace(html.UnescapeString(item.Name))
	if name == "" {
		return errors.New("empty product name")
	}

	extID := fmt.Sprintf("ke-%d", item.ID)
	baseSlug := database.Slugify(item.Slug)
	if baseSlug == "" {
		baseSlug = database.Slugify(name)
	}
	slug := fmt.Sprintf("%s-ke-%d", baseSlug, item.ID)

	category := pickCategory(item.Categories)
	supplierPrice := parseWCPrice(item.Prices)
	retailPrice := 0.0
	if supplierPrice > 0 {
		retailPrice = math.Round(supplierPrice*markup*100) / 100
	}

	stock := parseWCStock(item.IsInStock, item.LowStockRemaining, item.StockAvailability.Text)
	desc := cleanWCDescription(item.Description, item.ShortDescription)
	symbol := pickSymbol(category, name)

	var existingID int
	var existingImg sql.NullString
	err := database.DB.QueryRow(
		"SELECT id, COALESCE(image_path, '') FROM products WHERE source = 'keyelectric' AND external_id = ?",
		extID,
	).Scan(&existingID, &existingImg)

	if err == nil {
		if imgPath == "" && existingImg.Valid {
			imgPath = existingImg.String
		}
		_, err = database.DB.Exec(
			`UPDATE products
			 SET name = ?, category = ?, price = ?, supplier_price = ?, stock = ?,
			     description = ?, symbol = ?, image_path = ?, image_url = ?, sku = ?, synced_at = ?
			 WHERE id = ?`,
			name, category, retailPrice, supplierPrice, stock,
			desc, symbol, imgPath, imageURL, strings.TrimSpace(item.SKU), syncTime, existingID,
		)
		return err
	}

	_, err = database.DB.Exec(
		`INSERT INTO products (slug, name, category, price, supplier_price, stock, description, symbol, image_path, image_url, source, external_id, sku, synced_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'keyelectric', ?, ?, ?)`,
		slug, name, category, retailPrice, supplierPrice, stock, desc, symbol, imgPath, imageURL, extID, strings.TrimSpace(item.SKU), syncTime,
	)
	return err
}

func parseWCPrice(p wcPrices) float64 {
	raw := strings.TrimSpace(p.Price)
	if raw == "" {
		raw = strings.TrimSpace(p.RegularPrice)
	}
	if raw == "" {
		return 0
	}
	val, err := strconv.ParseFloat(raw, 64)
	if err != nil || val <= 0 {
		return 0
	}
	minor := p.CurrencyMinorUnit
	if minor < 0 || minor > 4 {
		minor = 2
	}
	return val / math.Pow10(minor)
}

func parseWCStock(inStock bool, lowStock *int, availText string) int {
	if !inStock {
		return 0
	}
	if m := reDigits.FindString(availText); m != "" {
		if n, err := strconv.Atoi(m); err == nil && n > 0 {
			return n
		}
	}
	if lowStock != nil && *lowStock > 0 {
		return *lowStock
	}
	return 10
}

func pickCategory(cats []wcCategory) string {
	best := ""
	for _, c := range cats {
		name := strings.TrimSpace(html.UnescapeString(c.Name))
		if name == "" || strings.EqualFold(name, "Uncategorized") {
			continue
		}
		// Prefer the most specific (usually last or non-top-level) category
		best = name
	}
	if best == "" {
		return "Electrical Supplies"
	}
	return best
}

func cleanWCDescription(desc, shortDesc string) string {
	raw := strings.TrimSpace(desc)
	if raw == "" {
		raw = strings.TrimSpace(shortDesc)
	}
	if raw == "" {
		return ""
	}
	s := reScriptStyle.ReplaceAllString(raw, "")
	s = reKeyPdfPara.ReplaceAllString(s, "")
	s = reListItem.ReplaceAllString(s, "• ")
	s = reBlockEnd.ReplaceAllString(s, "\n")
	s = reHTMLTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\r\n", "\n")

	lines := strings.Split(s, "\n")
	var cleaned []string
	for _, line := range lines {
		line = strings.TrimSpace(reMultiSpace.ReplaceAllString(line, " "))
		if line != "" {
			cleaned = append(cleaned, line)
		}
	}
	out := strings.Join(cleaned, "\n")
	out = reMultiNL.ReplaceAllString(out, "\n\n")
	if len(out) > 4000 {
		out = out[:4000] + "..."
	}
	return out
}

func pickSymbol(category, name string) string {
	text := strings.ToLower(category + " " + name)
	switch {
	case strings.Contains(text, "solar") || strings.Contains(text, "inverter") || strings.Contains(text, "pv"):
		return "sun"
	case strings.Contains(text, "battery") || strings.Contains(text, "lithium") || strings.Contains(text, "lifepo4"):
		return "battery"
	case strings.Contains(text, "distribution") || strings.Contains(text, "db ") || strings.Contains(text, "enclosure"):
		return "grid"
	case strings.Contains(text, "surge") || strings.Contains(text, "spd") || strings.Contains(text, "protection"):
		return "shield"
	case strings.Contains(text, "cable") || strings.Contains(text, "wire") || strings.Contains(text, "conduit"):
		return "cable"
	case strings.Contains(text, "plc") || strings.Contains(text, "relay") || strings.Contains(text, "contactor"):
		return "cpu"
	case strings.Contains(text, "hmi") || strings.Contains(text, "meter") || strings.Contains(text, "monitor"):
		return "monitor"
	default:
		return "bolt"
	}
}
