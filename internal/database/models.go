package database

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

type User struct {
	ID           int       `json:"id"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"`
	FullName     string    `json:"full_name"`
	Role         string    `json:"role"`
	CreatedAt    time.Time `json:"created_at"`
}

type Product struct {
	ID          int       `json:"id"`
	Slug        string    `json:"slug"`
	Name        string    `json:"name"`
	Category    string    `json:"category"`
	Price       float64   `json:"price"`
	Stock       int       `json:"stock"`
	Description string    `json:"description"`
	Symbol      string    `json:"symbol"`
	ImagePath   string    `json:"image_path"`
	CreatedAt   time.Time `json:"created_at"`
}

func (p Product) FormattedPrice() string {
	if p.Price <= 0 {
		return "Request quote"
	}
	return FormatZAR(p.Price)
}

func (p Product) DetailURL() string {
	if p.Slug != "" {
		return "/product/" + p.Slug
	}
	return fmt.Sprintf("/product/%d", p.ID)
}

type PortfolioItem struct {
	ID          int       `json:"id"`
	Title       string    `json:"title"`
	Slug        string    `json:"slug"`
	Category    string    `json:"category"`
	Location    string    `json:"location"`
	Description string    `json:"description"`
	Challenge   string    `json:"challenge"`
	Solution    string    `json:"solution"`
	Specs       string    `json:"specs"`
	ImageURL    string    `json:"image_url"`
	Symbol      string    `json:"symbol"`
	Badge       string    `json:"badge"`
	JobType     string    `json:"job_type"`
	CreatedAt   time.Time `json:"created_at"`
}

func (pi PortfolioItem) DetailURL() string {
	if pi.Slug != "" {
		return "/portfolio/" + pi.Slug
	}
	return fmt.Sprintf("/portfolio/%d", pi.ID)
}

type SiteContent struct {
	ID        int       `json:"id"`
	Key       string    `json:"key"`
	Title     string    `json:"title"`
	Value     string    `json:"value"`
	UpdatedAt time.Time `json:"updated_at"`
}

type QuoteItem struct {
	ID          int     `json:"id"`
	QuoteID     int     `json:"quote_id"`
	Description string  `json:"description"`
	Qty         int     `json:"qty"`
	UnitPrice   float64 `json:"unit_price"`
	TotalPrice  float64 `json:"total_price"`
}

func (qi QuoteItem) FormattedUnitPrice() string {
	return FormatZAR(qi.UnitPrice)
}

func (qi QuoteItem) FormattedTotalPrice() string {
	return FormatZAR(qi.TotalPrice)
}

type Quote struct {
	ID        int         `json:"id"`
	Number    string      `json:"number"`
	Customer  string      `json:"customer"`
	Email     string      `json:"email"`
	Phone     string      `json:"phone"`
	Address   string      `json:"address"`
	JobType   string      `json:"job_type"`
	Notes     string      `json:"notes"`
	VATRate   float64     `json:"vat_rate"`
	Subtotal  float64     `json:"subtotal"`
	VATAmount float64     `json:"vat_amount"`
	Total     float64     `json:"total"`
	Status    string      `json:"status"`
	CreatedAt time.Time   `json:"created_at"`
	Items     []QuoteItem `json:"items"`
}

func (q Quote) FormattedSubtotal() string {
	return FormatZAR(q.Subtotal)
}

func (q Quote) FormattedVAT() string {
	return FormatZAR(q.VATAmount)
}

func (q Quote) FormattedTotal() string {
	return FormatZAR(q.Total)
}

func (q Quote) CreatedDateFormatted() string {
	return q.CreatedAt.Format("2006-01-02")
}

type InvoiceItem struct {
	ID          int     `json:"id"`
	InvoiceID   int     `json:"invoice_id"`
	Description string  `json:"description"`
	Qty         int     `json:"qty"`
	UnitPrice   float64 `json:"unit_price"`
	TotalPrice  float64 `json:"total_price"`
}

func (ii InvoiceItem) FormattedUnitPrice() string {
	return FormatZAR(ii.UnitPrice)
}

func (ii InvoiceItem) FormattedTotalPrice() string {
	return FormatZAR(ii.TotalPrice)
}

type Invoice struct {
	ID               int           `json:"id"`
	Number           string        `json:"number"`
	QuoteID          *int          `json:"quote_id"`
	QuoteNumber      string        `json:"quote_number"`
	Customer         string        `json:"customer"`
	Email            string        `json:"email"`
	Phone            string        `json:"phone"`
	Address          string        `json:"address"`
	JobType          string        `json:"job_type"`
	VATRate          float64       `json:"vat_rate"`
	Subtotal         float64       `json:"subtotal"`
	VATAmount        float64       `json:"vat_amount"`
	Total            float64       `json:"total"`
	Status           string        `json:"status"` // Unpaid, Paid, Overdue
	DueDate          string        `json:"due_date"`
	PaidDate         string        `json:"paid_date"`
	PaymentReference string        `json:"payment_reference"`
	Notes            string        `json:"notes"`
	CreatedAt        time.Time     `json:"created_at"`
	Items            []InvoiceItem `json:"items"`
}

func (inv Invoice) FormattedSubtotal() string {
	return FormatZAR(inv.Subtotal)
}

func (inv Invoice) FormattedVAT() string {
	return FormatZAR(inv.VATAmount)
}

func (inv Invoice) FormattedTotal() string {
	return FormatZAR(inv.Total)
}

func (inv Invoice) IsOverdue() bool {
	if inv.Status == "Paid" || inv.DueDate == "" {
		return false
	}
	t, err := time.Parse("2006-01-02", inv.DueDate)
	if err != nil {
		return false
	}
	// End of due date
	t = t.Add(23*time.Hour + 59*time.Minute)
	return time.Now().After(t)
}

type OrderItem struct {
	ID          int     `json:"id"`
	OrderID     int     `json:"order_id"`
	ProductID   *int    `json:"product_id"`
	ProductName string  `json:"product_name"`
	UnitPrice   float64 `json:"unit_price"`
	Qty         int     `json:"qty"`
	TotalPrice  float64 `json:"total_price"`
}

type Order struct {
	ID               int         `json:"id"`
	OrderNumber      string      `json:"order_number"`
	CustomerName     string      `json:"customer_name"`
	Phone            string      `json:"phone"`
	Email            string      `json:"email"`
	DeliveryAddress  string      `json:"delivery_address"`
	TotalAmount      float64     `json:"total_amount"`
	Status           string      `json:"status"`
	PaymentReference string      `json:"payment_reference"`
	Notes            string      `json:"notes"`
	CreatedAt        time.Time   `json:"created_at"`
	Items            []OrderItem `json:"items"`
}

func (o Order) FormattedTotal() string {
	return FormatZAR(o.TotalAmount)
}

type DBRequest struct {
	ID                  int       `json:"id"`
	Reference           string    `json:"reference"`
	Customer            string    `json:"customer"`
	Phone               string    `json:"phone"`
	Email               string    `json:"email"`
	Application         string    `json:"application"`
	Supply              string    `json:"supply"`
	BoardSize           string    `json:"board_size"`
	BoardType           string    `json:"board_type"`
	Circuits            string    `json:"circuits"`
	Protection          string    `json:"protection"`
	Automation          string    `json:"automation"`
	SpecialRequirements string    `json:"special_requirements"`
	FileName            string    `json:"file_name"`
	FilePath            string    `json:"file_path"`
	Status              string    `json:"status"`
	CreatedAt           time.Time `json:"created_at"`
}

type Booking struct {
	ID            int       `json:"id"`
	Number        string    `json:"number"`
	Customer      string    `json:"customer"`
	Phone         string    `json:"phone"`
	Email         string    `json:"email"`
	Service       string    `json:"service"`
	PreferredDate string    `json:"preferred_date"`
	PreferredTime string    `json:"preferred_time"`
	Address       string    `json:"address"`
	Notes         string    `json:"notes"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
}

type COC struct {
	ID        int       `json:"id"`
	Code      string    `json:"code"`
	COCNumber string    `json:"coc_number"`
	Customer  string    `json:"customer"`
	Email     string    `json:"email"`
	Job       string    `json:"job"`
	IssueDate string    `json:"issue_date"`
	IssuedBy  string    `json:"issued_by"`
	Notes     string    `json:"notes"`
	FileName  string    `json:"file_name"`
	FilePath  string    `json:"file_path"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

// CartSession holds in-memory or cookie-based items for shopping cart
type CartItem struct {
	ProductID int     `json:"product_id"`
	Name      string  `json:"name"`
	Price     float64 `json:"price"`
	Qty       int     `json:"qty"`
	Symbol    string  `json:"symbol"`
}

func (ci CartItem) FormattedPrice() string {
	return FormatZAR(ci.Price)
}

func (ci CartItem) LineTotal() float64 {
	return ci.Price * float64(ci.Qty)
}

func (ci CartItem) FormattedLineTotal() string {
	return FormatZAR(ci.LineTotal())
}

// Helpers
func HashPassword(raw string) string {
	hasher := sha256.New()
	hasher.Write([]byte("pp_salt_2026_" + raw))
	return hex.EncodeToString(hasher.Sum(nil))
}

func CheckPassword(raw, hash string) bool {
	return HashPassword(raw) == hash
}

func FormatZAR(amount float64) string {
	parts := strings.Split(fmt.Sprintf("%.2f", amount), ".")
	intPart := parts[0]
	decPart := parts[1]

	var result []rune
	runes := []rune(intPart)
	length := len(runes)

	for i := 0; i < length; i++ {
		if i > 0 && (length-i)%3 == 0 {
			result = append(result, ' ')
		}
		result = append(result, runes[i])
	}

	return fmt.Sprintf("R %s.%s", string(result), decPart)
}

func Slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if r == ' ' || r == '-' || r == '_' || r == '/' || r == '.' {
			if !lastDash && b.Len() > 0 {
				b.WriteRune('-')
				lastDash = true
			}
		}
	}
	res := strings.Trim(b.String(), "-")
	if res == "" {
		return "item"
	}
	return res
}
