package handlers

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const turnstileVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

func GetTurnstileSiteKey() string {
	return strings.TrimSpace(os.Getenv("TURNSTILE_SITE_KEY"))
}

type turnstileVerifyResp struct {
	Success bool `json:"success"`
}

// VerifyTurnstile validates the Cloudflare Turnstile token when TURNSTILE_SECRET_KEY is configured.
// If TURNSTILE_SECRET_KEY is unset (e.g. local dev), it returns true.
func VerifyTurnstile(r *http.Request) bool {
	secret := strings.TrimSpace(os.Getenv("TURNSTILE_SECRET_KEY"))
	if secret == "" {
		return true
	}

	token := strings.TrimSpace(r.FormValue("cf-turnstile-response"))
	if token == "" {
		return false
	}

	clientIP := strings.TrimSpace(r.Header.Get("CF-Connecting-IP"))
	if clientIP == "" {
		if host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr)); err == nil {
			clientIP = host
		} else {
			clientIP = strings.TrimSpace(r.RemoteAddr)
		}
	}

	form := url.Values{}
	form.Set("secret", secret)
	form.Set("response", token)
	if clientIP != "" {
		form.Set("remoteip", clientIP)
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, turnstileVerifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()

	var parsed turnstileVerifyResp
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return false
	}
	return parsed.Success
}
