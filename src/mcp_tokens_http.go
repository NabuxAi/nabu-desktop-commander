package main

import (
	"log"
	"net/http"
	"os"
	"slices"
	"time"
	"unicode/utf8"
)

// mcpAuthRoutes registers the token and connect-status routes (table R1).
func (g *Gateway) mcpAuthRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /v1/workspace/tokens", workspaceOnly(g.accessTokenList))
	m.HandleFunc("POST /v1/workspace/tokens", workspaceOnly(g.accessTokenCreate))
	m.HandleFunc("DELETE /v1/workspace/tokens/{id}", workspaceOnly(g.accessTokenRevoke))
	m.HandleFunc("GET /v1/workspace/mcp/status", workspaceOnly(g.mcpConnectStatus))
}

// accessTokenView is what the owner sees of a record. It has no hash, and the text is added once.
func accessTokenView(t *AccessToken, now time.Time) map[string]any {
	return map[string]any{"id": t.ID, "prefix": accessTokenPrefix + t.ID, "label": t.Label, "scopes": t.Scopes,
		"created": t.Created, "expires": t.Expires, "last_used": t.LastUsed, "last_agent": t.LastAgent,
		"revoked": t.Revoked, "status": t.status(now)}
}

// accessTokensOff answers for the token routes while tokens are switched off.
func accessTokensOff(w http.ResponseWriter) bool {
	if accessTokensEnabled() {
		return false
	}
	fail(w, http.StatusNotFound, "not found")
	return true
}

func (g *Gateway) accessTokenList(w http.ResponseWriter, r *http.Request) {
	if accessTokensOff(w) {
		return
	}
	owner, now := workspaceSubject(r), time.Now()
	g.mu.Lock()
	defer g.mu.Unlock()
	mine := []*AccessToken{}
	for _, t := range g.state.AccessTokens {
		if t != nil && t.Owner == owner {
			mine = append(mine, t)
		}
	}
	slices.SortFunc(mine, func(a, b *AccessToken) int { return b.Created.Compare(a.Created) })
	views := []map[string]any{}
	for _, t := range mine {
		views = append(views, accessTokenView(t, now))
	}
	write(w, http.StatusOK, map[string]any{"tokens": views, "limit": accessTokenMaxPerOwner, "enabled": true, "control_available": controlEnabled()})
}

func (g *Gateway) accessTokenCreate(w http.ResponseWriter, r *http.Request) {
	if accessTokensOff(w) {
		return
	}
	var in struct {
		Label  string   `json:"label"`
		Scopes []string `json:"scopes"`
		Days   int      `json:"expires_in_days"`
	}
	if !decode(w, r, &in) {
		return
	}
	label := controlCleanText(in.Label, maxBody)
	scopes, err := normalizeAccessScopes(in.Scopes)
	switch {
	case label == "":
		fail(w, http.StatusBadRequest, "label required")
		return
	case utf8.RuneCountInString(label) > accessTokenLabelMax:
		fail(w, http.StatusBadRequest, "label too long")
		return
	case err != nil:
		fail(w, http.StatusBadRequest, err.Error())
		return
	case in.Days < 0 || in.Days > accessTokenMaxDays:
		fail(w, http.StatusBadRequest, "expiry must be 0 to 365 days")
		return
	case slices.Contains(scopes, capControl) && !controlEnabled():
		fail(w, http.StatusBadRequest, "remote control is not enabled on this server")
		return
	}
	owner, now := workspaceSubject(r), time.Now().UTC()
	var expires *time.Time
	if in.Days > 0 {
		end := now.AddDate(0, 0, in.Days)
		expires = &end
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pruneAccessTokens(now)
	active, recent, held := 0, 0, 0
	for _, t := range g.state.AccessTokens {
		if t.Owner != owner {
			continue
		}
		held++
		if t.status(now) == "active" {
			active++
		}
		if now.Sub(t.Created) < time.Hour { // revoked records stay for 30 days, so this counts them too
			recent++
		}
	}
	if active >= accessTokenMaxPerOwner || len(g.state.AccessTokens) >= accessTokenMaxTotal {
		fail(w, http.StatusConflict, "token limit reached")
		return
	}
	if recent >= accessTokenPerHour || held >= accessTokenRecordsPerOwner {
		fail(w, http.StatusTooManyRequests, "too many tokens created, try later")
		return
	}
	plain, t := newAccessToken(owner, label, scopes, expires, now)
	for g.state.AccessTokens[t.ID] != nil {
		plain, t = newAccessToken(owner, label, scopes, expires, now)
	}
	if g.state.AccessTokens == nil {
		g.state.AccessTokens = map[string]*AccessToken{}
	}
	g.state.AccessTokens[t.ID] = t
	if !g.persist(w) {
		delete(g.state.AccessTokens, t.ID)
		return
	}
	log.Printf("created access token %s", t.ID)
	view := accessTokenView(t, now)
	view["token"] = plain
	write(w, http.StatusCreated, view)
}

// accessTokenRevoke ends a token and every control session it started. A token of another account
// answers like one that does not exist.
func (g *Gateway) accessTokenRevoke(w http.ResponseWriter, r *http.Request) {
	if accessTokensOff(w) {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	t := g.state.AccessTokens[r.PathValue("id")]
	if t == nil || t.Owner != workspaceSubject(r) {
		fail(w, http.StatusNotFound, "token not found")
		return
	}
	old := t.Revoked
	if old == nil {
		now := time.Now().UTC()
		t.Revoked = &now
	}
	client := mcpPrincipal{Via: viaPAT, TokenID: t.ID}.actor()
	for _, s := range g.state.ControlSessions {
		if s != nil && s.Status != "ended" && s.Client == client {
			g.endControlSession(s, "stopped_by_owner")
		}
	}
	if !g.persist(w) {
		t.Revoked = old
		return
	}
	log.Printf("revoked access token %s", t.ID)
	write(w, http.StatusOK, map[string]bool{"revoked": true})
}

// mcpConnectStatus tells the workspace what a client needs to connect. It holds no secret.
func (g *Gateway) mcpConnectStatus(w http.ResponseWriter, r *http.Request) {
	write(w, http.StatusOK, map[string]any{"connect": map[string]any{
		"endpoint": cloudResource, "protocol_versions": mcpHTTPVersions, "oauth_client_ids": mcpOAuthClientIDs(),
		"tokens_enabled": accessTokensEnabled(), "token_limit": accessTokenMaxPerOwner, "control_available": controlEnabled(),
		"task_available": nabuGateEnabled(), "stt_available": nabuGateEnabled(),
		"public_mode": os.Getenv("NABU_CLOUD_MCP_MODE") == "public", "version": version}})
}
