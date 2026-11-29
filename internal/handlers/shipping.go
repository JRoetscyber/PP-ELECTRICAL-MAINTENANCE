package handlers

import (
	"fmt"
	"net/http"
	"strings"

	"p3_website/internal/database"
)

type PUDOShippingEstimate struct {
	Method        string
	MethodLabel   string
	Province      string
	LockerName    string
	BoxSize       string
	EstimatedKg   float64
	Cost          float64
	FormattedCost string
	ETA           string
	Subtotal      float64
	SubtotalZAR   string
	GrandTotal    float64
	GrandTotalZAR string
}

// estimateCartWeightKg estimates parcel weight in kg from item names & quantities.
func estimateCartWeightKg(items []database.CartItem) float64 {
	totalKg := 0.0
	for _, it := range items {
		lower := strings.ToLower(it.Name)
		unitKg := 0.6 // default breaker / switch / sensor
		switch {
		case strings.Contains(lower, "battery") || strings.Contains(lower, "lithium") || strings.Contains(lower, "lifepo4"):
			unitKg = 18.0
		case strings.Contains(lower, "inverter") || strings.Contains(lower, "10kw") || strings.Contains(lower, "5kw"):
			unitKg = 15.0
		case strings.Contains(lower, "48-way") || strings.Contains(lower, "industrial db"):
			unitKg = 12.0
		case strings.Contains(lower, "distribution board") || strings.Contains(lower, "12-way"):
			unitKg = 4.2
		case strings.Contains(lower, "hmi") || strings.Contains(lower, "plc"):
			unitKg = 1.8
		case strings.Contains(lower, "cable") || strings.Contains(lower, "swa"):
			unitKg = 0.8
		case strings.Contains(lower, "surge") || strings.Contains(lower, "breaker"):
			unitKg = 0.5
		}
		qty := it.Qty
		if qty < 1 {
			qty = 1
		}
		totalKg += unitKg * float64(qty)
	}
	if totalKg < 0.5 && len(items) > 0 {
		totalKg = 0.5
	}
	return totalKg
}

// CalculatePUDOShipping computes smart PUDO Locker-to-Door / Locker-to-Locker / Workshop Collection rates.
func CalculatePUDOShipping(items []database.CartItem, method, province, lockerName string) PUDOShippingEstimate {
	subtotal := CartTotal(items)
	kg := estimateCartWeightKg(items)

	method = strings.TrimSpace(method)
	if method == "" {
		method = "pudo_locker_to_door"
	}
	province = strings.TrimSpace(province)
	if province == "" {
		province = "Gauteng"
	}
	lockerName = strings.TrimSpace(lockerName)

	var boxSize string
	var lockerRate, doorRate float64
	switch {
	case kg <= 2.0:
		boxSize = "XS / Small Locker (up to 2kg)"
		lockerRate = 60.0
		doorRate = 99.0
	case kg <= 5.0:
		boxSize = "Medium Locker (up to 5kg)"
		lockerRate = 70.0
		doorRate = 119.0
	case kg <= 10.0:
		boxSize = "Large Locker (up to 10kg)"
		lockerRate = 100.0
		doorRate = 159.0
	default:
		boxSize = "XL / Heavy Parcel (10kg–20kg+)"
		lockerRate = 150.0
		doorRate = 249.0
	}

	// Outlying provinces add a small national road-freight surcharge for XL heavy parcels on door delivery
	isGauteng := strings.EqualFold(province, "Gauteng")
	if !isGauteng && kg > 10.0 && method == "pudo_locker_to_door" {
		doorRate += 50.0
	}

	var label, eta string
	var cost float64
	switch method {
	case "collection":
		label = "Workshop Collection (Nigel, Gauteng)"
		cost = 0.0
		eta = "Same-day collection (Mon–Sat, 08:00–17:00)"
		boxSize = "In-Store Pickup"
	case "pudo_locker_to_locker":
		label = "PUDO Locker-to-Locker"
		cost = lockerRate
		if isGauteng {
			eta = "1–2 business days to your chosen PUDO Locker"
		} else {
			eta = fmt.Sprintf("2–4 business days to %s PUDO Locker", province)
		}
	default:
		method = "pudo_locker_to_door"
		label = "PUDO Locker-to-Door Courier"
		cost = doorRate
		if isGauteng {
			eta = "1–2 business days direct to your door"
		} else {
			eta = fmt.Sprintf("2–4 business days direct to your door (%s)", province)
		}
	}

	grandTotal := subtotal + cost
	return PUDOShippingEstimate{
		Method:        method,
		MethodLabel:   label,
		Province:      province,
		LockerName:    lockerName,
		BoxSize:       boxSize,
		EstimatedKg:   kg,
		Cost:          cost,
		FormattedCost: database.FormatZAR(cost),
		ETA:           eta,
		Subtotal:      subtotal,
		SubtotalZAR:   database.FormatZAR(subtotal),
		GrandTotal:    grandTotal,
		GrandTotalZAR: database.FormatZAR(grandTotal),
	}
}

func HandleCartShipping(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	cart := GetCartFromCookie(r)
	method := r.FormValue("shipping_method")
	province := r.FormValue("province")
	locker := r.FormValue("pudo_locker")

	est := CalculatePUDOShipping(cart, method, province, locker)
	RenderPartial(w, "cart_shipping_summary.html", est)
	_, _ = fmt.Fprintf(w, `<span id="checkoutBtnTotal" hx-swap-oob="true">%s</span>`, est.GrandTotalZAR)
}
