package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"p3_website/internal/config"
	"p3_website/internal/database"
)

const brevoAPIURL = "https://api.brevo.com/v3/smtp/email"

type brevoAddress struct {
	Name  string `json:"name,omitempty"`
	Email string `json:"email"`
}

type brevoEmailPayload struct {
	Sender      brevoAddress   `json:"sender"`
	To          []brevoAddress `json:"to"`
	ReplyTo     *brevoAddress  `json:"replyTo,omitempty"`
	Subject     string         `json:"subject"`
	HTMLContent string         `json:"htmlContent"`
}

func brevoConfig() (apiKey, senderEmail, senderName, pedrieEmail string) {
	apiKey = strings.TrimSpace(os.Getenv("BREVO_API_KEY"))
	senderEmail = strings.TrimSpace(os.Getenv("BREVO_SENDER_EMAIL"))
	if senderEmail == "" {
		senderEmail = "pedrie@ppelectrical.co.za"
	}
	senderName = strings.TrimSpace(os.Getenv("BREVO_SENDER_NAME"))
	if senderName == "" {
		senderName = config.Business.Name
	}
	pedrieEmail = strings.TrimSpace(os.Getenv("NOTIFY_PEDRIE_EMAIL"))
	if pedrieEmail == "" {
		pedrieEmail = senderEmail
	}
	return
}

func sendBrevoEmailAsync(toEmail, toName, replyToEmail, subject, htmlBody string) {
	apiKey, senderEmail, senderName, _ := brevoConfig()
	if apiKey == "" || strings.TrimSpace(toEmail) == "" {
		return
	}

	payload := brevoEmailPayload{
		Sender: brevoAddress{Name: senderName, Email: senderEmail},
		To:     []brevoAddress{{Name: toName, Email: strings.TrimSpace(toEmail)}},
		Subject:     subject,
		HTMLContent: htmlBody,
	}
	if strings.TrimSpace(replyToEmail) != "" {
		payload.ReplyTo = &brevoAddress{Email: strings.TrimSpace(replyToEmail)}
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		log.Printf("Brevo marshal error: %v", err)
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, brevoAPIURL, bytes.NewReader(raw))
		if err != nil {
			log.Printf("Brevo request error: %v", err)
			return
		}
		req.Header.Set("accept", "application/json")
		req.Header.Set("content-type", "application/json")
		req.Header.Set("api-key", apiKey)

		client := &http.Client{Timeout: 10 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			log.Printf("Brevo send error: %v", err)
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode >= 300 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
			log.Printf("Brevo API returned HTTP %d", resp.StatusCode)
		}
	}()
}

func renderBrandedEmailHTML(badge, title, intro, detailsRowsHTML, reminderTitle, reminderText, ctaLabel, ctaURL string) string {
	esc := html.EscapeString
	ctaBlock := ""
	if ctaLabel != "" && ctaURL != "" {
		ctaBlock = fmt.Sprintf(`
		<tr>
			<td style="padding: 18px 28px 8px;">
				<a href="%s" style="display:inline-block;background:linear-gradient(135deg,#FF7E29 0%%,#FFA259 100%%);color:#030712;font-weight:800;font-size:14px;text-decoration:none;padding:12px 24px;border-radius:10px;">%s</a>
			</td>
		</tr>`, esc(ctaURL), esc(ctaLabel))
	}

	return fmt.Sprintf(`<!doctype html>
<html>
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"></head>
<body style="margin:0;padding:0;background-color:#030712;font-family:Arial,Helvetica,sans-serif;color:#F3F4F6;">
  <table role="presentation" width="100%%" cellspacing="0" cellpadding="0" style="background-color:#030712;padding:28px 12px;">
    <tr>
      <td align="center">
        <table role="presentation" width="100%%" cellspacing="0" cellpadding="0" style="max-width:620px;background-color:#0d131f;border:1px solid #1e293b;border-radius:16px;overflow:hidden;">
          <tr>
            <td style="padding:22px 28px;background:linear-gradient(135deg,#0d131f 0%%,#131c2e 100%%);border-bottom:1px solid #1e293b;">
              <div style="font-size:11px;font-weight:800;letter-spacing:1.5px;color:#FF7E29;text-transform:uppercase;margin-bottom:6px;">%s</div>
              <div style="font-size:20px;font-weight:800;color:#FFFFFF;">PP ELECTRICAL &amp; MAINTENANCE</div>
              <div style="font-size:12px;color:#9CA3AF;margin-top:2px;">SANS 10142-1 Certified • %s</div>
            </td>
          </tr>
          <tr>
            <td style="padding:24px 28px 10px;">
              <h1 style="margin:0 0 10px;font-size:22px;line-height:1.3;color:#FFFFFF;">%s</h1>
              <p style="margin:0;font-size:14px;line-height:1.6;color:#D1D5DB;">%s</p>
            </td>
          </tr>
          <tr>
            <td style="padding:14px 28px;">
              <table role="presentation" width="100%%" cellspacing="0" cellpadding="0" style="background-color:#080c15;border:1px solid #1e293b;border-radius:12px;">
                %s
              </table>
            </td>
          </tr>
          <tr>
            <td style="padding:8px 28px 18px;">
              <table role="presentation" width="100%%" cellspacing="0" cellpadding="0" style="background-color:#131b2c;border-left:4px solid #FF7E29;border-radius:8px;">
                <tr>
                  <td style="padding:14px 16px;">
                    <div style="font-size:12px;font-weight:800;text-transform:uppercase;letter-spacing:0.8px;color:#FFA259;margin-bottom:4px;">%s</div>
                    <div style="font-size:13px;line-height:1.55;color:#E5E7EB;">%s</div>
                  </td>
                </tr>
              </table>
            </td>
          </tr>
          %s
          <tr>
            <td style="padding:18px 28px 24px;border-top:1px solid #1e293b;font-size:12px;line-height:1.6;color:#9CA3AF;">
              <strong style="color:#FFFFFF;">%s</strong><br>
              Phone / WhatsApp: <a href="tel:0826101136" style="color:#FF7E29;text-decoration:none;">%s</a> • Email: <a href="mailto:pedrie@ppelectrical.co.za" style="color:#6F9FFD;text-decoration:none;">pedrie@ppelectrical.co.za</a><br>
              <span style="color:#6B7280;">Processed in compliance with South Africa's POPIA (Act 4 of 2013).</span>
            </td>
          </tr>
        </table>
      </td>
    </tr>
  </table>
</body>
</html>`,
		esc(badge),
		esc(config.Business.Area),
		esc(title),
		intro,
		detailsRowsHTML,
		esc(reminderTitle),
		reminderText,
		ctaBlock,
		esc(config.Business.Name),
		esc(config.Business.Phone),
	)
}

func emailRow(label, value string) string {
	return fmt.Sprintf(`<tr>
		<td style="padding:9px 14px;border-bottom:1px solid #162032;font-size:12px;color:#9CA3AF;width:38%%;vertical-align:top;">%s</td>
		<td style="padding:9px 14px;border-bottom:1px solid #162032;font-size:13px;color:#F3F4F6;font-weight:600;">%s</td>
	</tr>`, html.EscapeString(label), html.EscapeString(value))
}

func NotifyOrderPlaced(order *database.Order, items []database.CartItem, est PUDOShippingEstimate) {
	if order == nil {
		return
	}
	_, _, _, pedrieEmail := brevoConfig()

	var itemNames []string
	for _, it := range items {
		itemNames = append(itemNames, fmt.Sprintf("%dx %s (%s)", it.Qty, it.Name, it.FormattedLineTotal()))
	}
	itemsSummary := strings.Join(itemNames, ", ")

	// 1. Client Info + EFT Payment & POP Reminder
	clientRows := emailRow("Order Reference", order.OrderNumber) +
		emailRow("Items Ordered", itemsSummary) +
		emailRow("Equipment Subtotal", est.SubtotalZAR) +
		emailRow("PUDO Shipping", fmt.Sprintf("%s (%s) — %s", est.MethodLabel, est.BoxSize, est.FormattedCost)) +
		emailRow("Grand Total (EFT)", order.FormattedTotal()) +
		emailRow("Delivery / Locker", order.DeliveryAddress) +
		emailRow("Capitec Bank", fmt.Sprintf("%s • %s (%s)", config.Business.BankName, config.Business.AccountHolder, config.Business.AccountType)) +
		emailRow("Account & Branch", fmt.Sprintf("Acc: %s • Branch: %s • SWIFT: %s", config.Business.AccountNumber, config.Business.BranchCode, config.Business.SwiftBic))

	clientHTML := renderBrandedEmailHTML(
		"ORDER CONFIRMATION & EFT DETAILS",
		"Thank you for your order, "+order.CustomerName,
		"Your hardware order <strong>"+html.EscapeString(order.OrderNumber)+"</strong> has been logged. Please use the Capitec EFT details below to complete payment.",
		clientRows,
		"Payment & Proof of Payment Reminder",
		"Please use <strong>"+html.EscapeString(order.OrderNumber)+"</strong> as your Capitec EFT payment reference and reply to this email (or WhatsApp 082 610 1136) with your Proof of Payment (POP) so we can dispatch your PUDO parcel immediately.",
		"Track Order in Portal",
		"https://ppelectrical.co.za/portal",
	)
	sendBrevoEmailAsync(order.Email, order.CustomerName, "pedrie@ppelectrical.co.za", "Order "+order.OrderNumber+" — Capitec EFT & PUDO Delivery Info", clientHTML)

	// 2. Pedrie Notification + Action Reminder
	pedrieRows := emailRow("Order Reference", order.OrderNumber) +
		emailRow("Customer", order.CustomerName) +
		emailRow("Phone / WhatsApp", order.Phone) +
		emailRow("Email", order.Email) +
		emailRow("Items", itemsSummary) +
		emailRow("Shipping Tier", fmt.Sprintf("%s (%s)", est.MethodLabel, est.BoxSize)) +
		emailRow("Delivery Address", order.DeliveryAddress) +
		emailRow("Total EFT Amount", order.FormattedTotal())

	pedrieHTML := renderBrandedEmailHTML(
		"NEW SHOP ORDER ALERT",
		"New EFT Order: "+order.OrderNumber,
		"A customer placed an equipment order on the website.",
		pedrieRows,
		"Action Reminder for Pedrie",
		"1) Wait for Capitec EFT Proof of Payment with reference <strong>"+html.EscapeString(order.OrderNumber)+"</strong>.<br>2) Book PUDO ("+html.EscapeString(est.MethodLabel)+" — "+html.EscapeString(est.BoxSize)+") and mark the order Paid/Dispatched in Admin.",
		"Open Order in Admin",
		"https://ppelectrical.co.za/admin/orders",
	)
	sendBrevoEmailAsync(pedrieEmail, "Pedrie Roets", order.Email, "[NEW ORDER] "+order.OrderNumber+" — "+order.FormattedTotal()+" ("+order.CustomerName+")", pedrieHTML)
}

func NotifyQuoteCreated(quoteNum, customer, email, phone, address, jobType, notes string, subtotal, vat, total float64) {
	_, _, _, pedrieEmail := brevoConfig()

	rows := emailRow("Quote Reference", quoteNum) +
		emailRow("Customer", customer) +
		emailRow("Phone", phone) +
		emailRow("Email", email) +
		emailRow("Site / Address", address) +
		emailRow("Job Type", jobType) +
		emailRow("Subtotal (excl. VAT)", database.FormatZAR(subtotal)) +
		emailRow("VAT (15%)", database.FormatZAR(vat)) +
		emailRow("Total (incl. VAT)", database.FormatZAR(total))
	if strings.TrimSpace(notes) != "" {
		rows += emailRow("Project Notes", notes)
	}

	clientHTML := renderBrandedEmailHTML(
		"QUOTATION SUMMARY",
		"Your Quote "+quoteNum+" is Ready",
		"Thank you for requesting an electrical quotation from <strong>PP Electrical &amp; Maintenance</strong>. Here is a summary of your submitted scope and estimate.",
		rows,
		"Next Steps & Follow-Up Reminder",
		"Pedrie will review your scope and confirm site details or material availability shortly. Need urgent assistance? Call or WhatsApp <strong>082 610 1136</strong> with reference <strong>"+html.EscapeString(quoteNum)+"</strong>.",
		"View Quotes & Portal",
		"https://ppelectrical.co.za/quotes",
	)
	sendBrevoEmailAsync(email, customer, "pedrie@ppelectrical.co.za", "Your Electrical Quote "+quoteNum+" — PP Electrical & Maintenance", clientHTML)

	pedrieHTML := renderBrandedEmailHTML(
		"NEW QUOTE LEAD",
		"New Quote Request: "+quoteNum,
		"A prospective client submitted a new quote request via the website.",
		rows,
		"Lead Follow-Up Reminder",
		"Call or WhatsApp <strong>"+html.EscapeString(customer)+"</strong> ("+html.EscapeString(phone)+") within 2 hours to confirm the scope and lock in the job.",
		"Review Quote in Admin",
		"https://ppelectrical.co.za/quotes",
	)
	sendBrevoEmailAsync(pedrieEmail, "Pedrie Roets", email, "[NEW QUOTE LEAD] "+quoteNum+" — "+customer+" ("+database.FormatZAR(total)+")", pedrieHTML)
}

func NotifyBookingCreated(b *database.Booking) {
	if b == nil {
		return
	}
	_, _, _, pedrieEmail := brevoConfig()

	rows := emailRow("Booking Reference", b.Number) +
		emailRow("Customer", b.Customer) +
		emailRow("Phone / WhatsApp", b.Phone) +
		emailRow("Email", b.Email) +
		emailRow("Service Type", b.Service) +
		emailRow("Preferred Date & Time", b.PreferredDate+" at "+b.PreferredTime) +
		emailRow("Site Address", b.Address)
	if strings.TrimSpace(b.Notes) != "" {
		rows += emailRow("Notes", b.Notes)
	}

	clientHTML := renderBrandedEmailHTML(
		"SITE VISIT & CALL-OUT REQUEST",
		"Booking Request Received ("+b.Number+")",
		"We have received your booking request for <strong>"+html.EscapeString(b.PreferredDate)+" at "+html.EscapeString(b.PreferredTime)+"</strong>.",
		rows,
		"Appointment Preparation Reminder",
		"Please ensure safe access to the main distribution board (DB) and affected circuits for your scheduled visit. Pedrie will confirm your exact arrival slot via WhatsApp/call.",
		"View Booking Status",
		"https://ppelectrical.co.za/portal",
	)
	sendBrevoEmailAsync(b.Email, b.Customer, "pedrie@ppelectrical.co.za", "Booking Request "+b.Number+" — PP Electrical & Maintenance", clientHTML)

	pedrieHTML := renderBrandedEmailHTML(
		"NEW SITE BOOKING ALERT",
		"New Booking: "+b.Number,
		"A customer requested an on-site electrical visit / call-out.",
		rows,
		"Schedule Confirmation Reminder",
		"Confirm the <strong>"+html.EscapeString(b.PreferredDate)+" "+html.EscapeString(b.PreferredTime)+"</strong> slot with <strong>"+html.EscapeString(b.Customer)+"</strong> ("+html.EscapeString(b.Phone)+") and update status to Confirmed in Admin.",
		"Manage Bookings",
		"https://ppelectrical.co.za/admin/bookings",
	)
	sendBrevoEmailAsync(pedrieEmail, "Pedrie Roets", b.Email, "[NEW BOOKING] "+b.Number+" — "+b.PreferredDate+" ("+b.Customer+")", pedrieHTML)
}

func NotifyCustomDBCreated(req *database.DBRequest) {
	if req == nil {
		return
	}
	_, _, _, pedrieEmail := brevoConfig()

	rows := emailRow("Request Reference", req.Reference) +
		emailRow("Customer", req.Customer) +
		emailRow("Phone", req.Phone) +
		emailRow("Email", req.Email) +
		emailRow("Application", req.Application) +
		emailRow("Supply & Board Size", req.Supply+" • "+req.BoardSize+" ("+req.BoardType+")") +
		emailRow("Protection & Automation", req.Protection+" • "+req.Automation)
	if req.FileName != "" {
		rows += emailRow("Attached Drawing", req.FileName)
	}

	clientHTML := renderBrandedEmailHTML(
		"CUSTOM DB BOARD REQUEST",
		"Custom DB Spec Received ("+req.Reference+")",
		"Thank you, <strong>"+html.EscapeString(req.Customer)+"</strong>. Our engineering team has received your custom distribution board specifications.",
		rows,
		"Engineering Review Reminder",
		"Pedrie is reviewing your circuit requirements and single-line diagram to prepare a SANS 10142-1 compliant BOM and formal quotation. Reference: <strong>"+html.EscapeString(req.Reference)+"</strong>.",
		"Check Status in Portal",
		"https://ppelectrical.co.za/portal",
	)
	sendBrevoEmailAsync(req.Email, req.Customer, "pedrie@ppelectrical.co.za", "Custom DB Request "+req.Reference+" — PP Electrical & Maintenance", clientHTML)

	pedrieHTML := renderBrandedEmailHTML(
		"NEW CUSTOM DB BUILD LEAD",
		"New Custom DB Request: "+req.Reference,
		"A customer submitted a custom distribution board specification.",
		rows,
		"Engineering Action Reminder",
		"Review the DB specs / uploaded drawing for <strong>"+html.EscapeString(req.Customer)+"</strong> ("+html.EscapeString(req.Phone)+") in Admin and send a formal quote.",
		"Open DB Requests",
		"https://ppelectrical.co.za/admin/db-requests",
	)
	sendBrevoEmailAsync(pedrieEmail, "Pedrie Roets", req.Email, "[CUSTOM DB LEAD] "+req.Reference+" — "+req.BoardSize+" ("+req.Customer+")", pedrieHTML)
}
