package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const freeMonthlyRequests = 10000

type monthlyUsage struct {
	Month string `json:"month"`
	Used  int    `json:"used"`
}
type billingResult struct {
	Status      string `json:"status"`
	Entitled    bool   `json:"entitled"`
	PaidUntil   string `json:"paid_until"`
	ApprovalURL string `json:"approval_url,omitempty"`
}

func (b billingResult) active(now time.Time) bool {
	until, err := time.Parse(time.RFC3339, b.PaidUntil)
	return err == nil && b.Entitled && until.After(now)
}
func (g *Gateway) usageFor(owner string, now time.Time) monthlyUsage {
	month := now.UTC().Format("2006-01")
	u, ok := g.state.MonthlyUsage[owner]
	if ok && u.Month == month {
		return u
	}
	u = monthlyUsage{Month: month}
	// On upgrade, count the existing cloud jobs from this month.
	if !ok {
		for _, j := range g.state.Jobs {
			if j.Owner == owner && j.Created.UTC().Format("2006-01") == month {
				u.Used++
			}
		}
	}
	return u
}
func paymentCredential() string {
	b, e := os.ReadFile("/state/nabupay-service-token")
	if e != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
func payRequest(r *http.Request, owner, action string) (billingResult, error) {
	var result billingResult
	key := paymentCredential()
	if len(key) < 32 {
		return result, errors.New("billing is not configured")
	}
	body, _ := json.Marshal(map[string]string{"product": "commander-pro", "subject": owner, "action": action})
	req, e := http.NewRequestWithContext(r.Context(), "POST", "https://pay.nabuxai.com/api/v1/pay/recurring/"+action, bytes.NewReader(body))
	if e != nil {
		return result, e
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	c := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := c.Do(req)
	if e != nil {
		return result, e
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return result, errors.New("NabuPay unavailable or rejected request")
	}
	e = json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&result)
	return result, e
}
func (g *Gateway) usageStatus(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	u := g.usageFor(workspaceSubject(r), time.Now())
	g.mu.Unlock()
	write(w, 200, map[string]any{"used": u.Used, "month": u.Month, "limit": freeMonthlyRequests})
}
func (g *Gateway) billingStatus(w http.ResponseWriter, r *http.Request) {
	owner := workspaceSubject(r)
	g.mu.Lock()
	u := g.usageFor(owner, time.Now())
	g.mu.Unlock()
	b, e := payRequest(r, owner, "status")
	pro := e == nil && b.active(time.Now())
	if e != nil {
		b.Status = "UNAVAILABLE"
	}
	write(w, 200, map[string]any{"used": u.Used, "month": u.Month, "limit": freeMonthlyRequests, "pro": pro, "payment": b.Status, "paid_until": b.PaidUntil, "billing_available": e == nil})
}
func (g *Gateway) billingStart(w http.ResponseWriter, r *http.Request) {
	b, e := payRequest(r, workspaceSubject(r), "start")
	if e != nil {
		fail(w, 503, "Subscription checkout is currently unavailable")
		return
	}
	write(w, 200, b)
}
func (g *Gateway) billingCancel(w http.ResponseWriter, r *http.Request) {
	b, e := payRequest(r, workspaceSubject(r), "cancel")
	if e != nil {
		fail(w, 503, "Could not cancel subscription")
		return
	}
	write(w, 200, b)
}

//go:embed landing.html
var landingHTML string

func landing(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:; font-src 'self'; script-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	page := landingHTML
	if os.Getenv("NABU_CLOUD_MCP_MODE") == "public" {
		page = hostedSite().landing
	} else {
		// Keep the main workspace button local. Subscriptions belong to the hosted service.
		page = strings.Replace(page, `href="/connect"`, `href="/"`, 1)
		page = strings.ReplaceAll(page, `href="/connect`, `href="`+nabuOrigin+`/connect`)
	}
	io.WriteString(w, page)
}
