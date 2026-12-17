package main

// NabuAuth identifies workspace owners independently of gateway administrators.
import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const nabuIssuer = "https://auth.nabuxai.com"
const nabuClient = "nabu-desktop-commander"
const nabuOrigin = "https://link.nabuxai.com"
const nabuCallback = nabuOrigin + "/auth/nabu/callback"
const nabuSessionTTL = 8 * time.Hour

type nabuFlow struct {
	state, verifier string
	expires         time.Time
}
type nabuSession struct {
	subject string
	expires time.Time
}
type nabuSSO struct {
	mu       sync.Mutex
	flows    map[string]nabuFlow
	sessions map[string]nabuSession
	allowed  map[string]bool
	secret   string
	client   *http.Client
}

var sso = newNabuSSO()

func newNabuSSO() *nabuSSO {
	secret := strings.TrimSpace(os.Getenv("NABUAUTH_CLIENT_SECRET"))
	if secret == "" {
		path := os.Getenv("NABUAUTH_CLIENT_SECRET_FILE")
		if path == "" {
			path = "/state/nabuauth-client-secret"
		}
		if b, err := os.ReadFile(path); err == nil {
			secret = strings.TrimSpace(string(b))
		}
	}
	a := &nabuSSO{flows: map[string]nabuFlow{}, sessions: map[string]nabuSession{}, allowed: map[string]bool{}, secret: secret}
	for _, sub := range strings.Split(os.Getenv("NABUAUTH_ALLOWED_SUBJECTS"), ",") {
		if v := strings.TrimSpace(sub); v != "" {
			a.allowed[v] = true
		}
	}
	a.client = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return a
}
func (a *nabuSSO) enabled() bool { return len(a.secret) >= 32 }
func (a *nabuSSO) permits(subject string) bool {
	return subject != "" && (len(a.allowed) == 0 || a.allowed[subject])
}
func nabuRandom() string {
	var b [32]byte
	if _, e := rand.Read(b[:]); e != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(b[:])
}
func nabuCookie(w http.ResponseWriter, name, value string, max int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: max})
}
func (a *nabuSSO) prune(now time.Time) {
	for k, v := range a.flows {
		if now.After(v.expires) {
			delete(a.flows, k)
		}
	}
	for k, v := range a.sessions {
		if now.After(v.expires) {
			delete(a.sessions, k)
		}
	}
}
func (a *nabuSSO) subject(r *http.Request) string {
	if !a.enabled() {
		return ""
	}
	c, e := r.Cookie("__Host-nabu-session")
	if e != nil {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.prune(time.Now())
	s := a.sessions[c.Value]
	if !a.permits(s.subject) {
		return ""
	}
	return s.subject
}
func (a *nabuSSO) start(w http.ResponseWriter, r *http.Request) {
	if !a.enabled() {
		fail(w, 503, "NabuAuth is not configured")
		return
	}
	id, state, verifier := nabuRandom(), nabuRandom(), nabuRandom()
	if id == "" || state == "" || verifier == "" {
		fail(w, 500, "could not start login")
		return
	}
	a.mu.Lock()
	a.prune(time.Now())
	if len(a.flows) >= 256 {
		a.mu.Unlock()
		fail(w, 429, "too many pending logins")
		return
	}
	a.flows[id] = nabuFlow{state, verifier, time.Now().Add(5 * time.Minute)}
	a.mu.Unlock()
	nabuCookie(w, "__Host-nabu-flow", id, 300)
	challenge := sha256.Sum256([]byte(verifier))
	q := url.Values{"response_type": {"code"}, "client_id": {nabuClient}, "redirect_uri": {nabuCallback}, "scope": {"openid profile"}, "state": {state}, "code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"}}
	http.Redirect(w, r, nabuIssuer+"/oauth/authorize?"+q.Encode(), http.StatusSeeOther)
}
func nabuDecode(r *http.Response, out any) error {
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return errors.New("identity provider request failed")
	}
	return json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(out)
}
func (a *nabuSSO) callback(w http.ResponseWriter, r *http.Request) {
	if !a.enabled() {
		fail(w, 503, "NabuAuth is not configured")
		return
	}
	c, e := r.Cookie("__Host-nabu-flow")
	if e != nil {
		fail(w, 400, "login session expired")
		return
	}
	nabuCookie(w, "__Host-nabu-flow", "", -1)
	a.mu.Lock()
	a.prune(time.Now())
	flow, ok := a.flows[c.Value]
	delete(a.flows, c.Value)
	a.mu.Unlock()
	if !ok || !equal(flow.state, r.URL.Query().Get("state")) || r.URL.Query().Get("code") == "" {
		fail(w, 400, "invalid login response")
		return
	}
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {nabuClient}, "client_secret": {a.secret}, "redirect_uri": {nabuCallback}, "code": {r.URL.Query().Get("code")}, "code_verifier": {flow.verifier}}
	req, e := http.NewRequestWithContext(r.Context(), "POST", nabuIssuer+"/oauth/token", strings.NewReader(form.Encode()))
	if e != nil {
		fail(w, 502, "identity request failed")
		return
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, e := a.client.Do(req)
	if e != nil {
		fail(w, 502, "identity provider unavailable")
		return
	}
	var tok struct {
		Access string `json:"access_token"`
	}
	if nabuDecode(res, &tok) != nil || tok.Access == "" {
		fail(w, 403, "login failed")
		return
	}
	req, e = http.NewRequestWithContext(r.Context(), "GET", nabuIssuer+"/oauth/userinfo", nil)
	if e != nil {
		fail(w, 502, "identity request failed")
		return
	}
	req.Header.Set("Authorization", "Bearer "+tok.Access)
	res, e = a.client.Do(req)
	if e != nil {
		fail(w, 502, "identity provider unavailable")
		return
	}
	var user struct {
		Sub string `json:"sub"`
	}
	if nabuDecode(res, &user) != nil || !a.permits(user.Sub) {
		fail(w, 403, "account not authorized for this workspace")
		return
	}
	sid := nabuRandom()
	if sid == "" {
		fail(w, 500, "session unavailable")
		return
	}
	a.mu.Lock()
	a.prune(time.Now())
	if len(a.sessions) >= 256 {
		a.mu.Unlock()
		fail(w, 429, "too many sessions")
		return
	}
	a.sessions[sid] = nabuSession{user.Sub, time.Now().Add(nabuSessionTTL)}
	a.mu.Unlock()
	nabuCookie(w, "__Host-nabu-session", sid, int(nabuSessionTTL.Seconds()))
	http.Redirect(w, r, "/connect", http.StatusSeeOther)
}
func (a *nabuSSO) logout(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != nabuOrigin {
		fail(w, 403, "invalid origin")
		return
	}
	if c, e := r.Cookie("__Host-nabu-session"); e == nil {
		a.mu.Lock()
		delete(a.sessions, c.Value)
		a.mu.Unlock()
	}
	nabuCookie(w, "__Host-nabu-session", "", -1)
	write(w, 200, map[string]bool{"ok": true})
}
func (a *nabuSSO) status(w http.ResponseWriter, r *http.Request) {
	write(w, 200, map[string]bool{"enabled": a.enabled(), "authenticated": a.subject(r) != ""})
}
