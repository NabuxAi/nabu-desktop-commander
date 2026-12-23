package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	mcpSeenTTL      = 30 * time.Second // how long an accepted introspection answer is reused
	mcpSeenMax      = 2048
	mcpBearerMin    = 32
	mcpBearerMax    = 16384
	mcpPATClaimLife = time.Hour // only fills the exp claim of a token that never expires
)

type mcpSeenEntry struct {
	p   mcpPrincipal
	end time.Time
}

// mcpIntrospectionCache keeps recent accepted introspection answers (Gateway.mcpSeen). Personal
// access tokens never enter it. The zero value is ready.
type mcpIntrospectionCache struct {
	mu sync.Mutex
	m  map[string]mcpSeenEntry // key: mcpBearerKey
}

// mcpBearerKey names a bearer in the caches without keeping it. The surfaces apply different rules,
// so an answer for one is not an answer for the other.
func mcpBearerKey(bearer string, s mcpSurface) string {
	if s == surfaceGrant {
		return hash(bearer) + "|grant"
	}
	return hash(bearer) + "|public"
}

func (c *mcpIntrospectionCache) get(key string, now time.Time) (mcpPrincipal, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[key]
	if !ok || !now.Before(e.end) {
		return mcpPrincipal{}, false
	}
	p := e.p
	p.Scopes = slices.Clone(p.Scopes) // requests run side by side
	return p, true
}

func (c *mcpIntrospectionCache) put(key string, p mcpPrincipal, now time.Time) {
	end := now.Add(mcpSeenTTL)
	if p.Expires.Before(end) {
		end = p.Expires
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.m) >= mcpSeenMax {
		for k, e := range c.m {
			if !now.Before(e.end) {
				delete(c.m, k)
			}
		}
		if len(c.m) >= mcpSeenMax {
			c.m = nil
		}
	}
	if c.m == nil {
		c.m = map[string]mcpSeenEntry{}
	}
	c.m[key] = mcpSeenEntry{p, end}
}

// mcpBearer returns the presented credential. Some clients put the configured value into the
// Authorization header as it is, so a personal access token is also taken without its scheme.
func mcpBearer(r *http.Request) string {
	if v := r.Header.Get("Authorization"); !strings.HasPrefix(v, "Bearer ") {
		if _, ok := parseAccessToken(v); ok {
			return v
		}
	}
	return bearer(r)
}

// staticMCPPrincipal recognises the two tokens of the environment. They belong to no account, so
// they carry no subject, and they never carry capControl.
func (g *Gateway) staticMCPPrincipal(tok string) (mcpPrincipal, bool) {
	read, pilot := os.Getenv("NABU_MCP_READ_TOKEN"), os.Getenv("NABU_MCP_PILOT_TOKEN")
	if len(pilot) >= 32 && !equal(pilot, g.admin) && !equal(pilot, read) && equal(pilot, tok) {
		return mcpPrincipal{Via: viaStaticPilot, Scopes: []string{capRead, capAct}}, true
	}
	if len(read) >= 32 && !equal(read, g.admin) && equal(read, tok) {
		return mcpPrincipal{Via: viaStaticRead, Scopes: []string{capRead}}, true
	}
	return mcpPrincipal{}, false
}

// resolveMCPPrincipal decides who is calling /mcp. It may ask NabuAuth, so it is never called with
// g.mu held.
func (g *Gateway) resolveMCPPrincipal(r *http.Request, s mcpSurface) (mcpPrincipal, mcpAuthResult) {
	none := mcpPrincipal{}
	tok := mcpBearer(r)
	if tok == "" {
		return none, mcpAuthAnonymous
	}
	if s == surfaceGrant {
		if p, ok := g.staticMCPPrincipal(tok); ok {
			return p, mcpAuthOK
		}
	}
	now, lenient := time.Now(), mcpLegacyLenient()
	ip := ""
	if !lenient {
		ip = mcpClientIP(r)
	}
	over := ip != "" && g.mcpFail.blocked(ip, now)
	if strings.HasPrefix(tok, accessTokenPrefix) { // never sent to NabuAuth
		if p, ok := g.accessTokenPrincipal(tok, r.UserAgent(), now); ok {
			return p, mcpAuthOK
		}
		if over {
			return none, mcpAuthLimited
		}
		g.mcpFail.fail(ip, now)
		return none, mcpAuthInvalid
	}
	if len(tok) < mcpBearerMin || len(tok) > mcpBearerMax {
		g.mcpFail.fail(ip, now)
		return none, mcpAuthInvalid
	}
	key := mcpBearerKey(tok, s)
	if p, ok := g.mcpSeen.get(key, now); ok && mcpSubjectAllowed(p.Subject, s) {
		return p, mcpAuthOK
	}
	if !lenient && g.mcpFail.wasRejected(key, now) {
		g.mcpFail.fail(ip, now)
		return none, mcpAuthInvalid
	}
	if over && !g.mcpFail.trickle(ip, now) {
		return none, mcpAuthLimited
	}
	in, result := introspectMCPToken(r.Context(), tok, s)
	if result == mcpAuthUnavailable {
		if lenient {
			result = mcpAuthInvalid
		}
		return none, result
	}
	now = time.Now()
	if result != mcpAuthOK || !in.ok(s, now) {
		g.mcpFail.fail(ip, now)
		g.mcpFail.reject(key, now)
		return none, mcpAuthInvalid
	}
	p := mcpPrincipal{Subject: in.Subject, Via: viaOAuth, ClientID: in.ClientID, Audience: in.matched(s),
		OAuthScope: in.Scope, Scopes: []string{capRead, capAct}, Expires: time.Unix(in.Exp, 0)}
	if need := os.Getenv(envMCPControlScope); need == "" || hasCloudScope(in.Scope, need) {
		p.Scopes = append(p.Scopes, capControl)
	}
	g.mcpSeen.put(key, p, now)
	return p, mcpAuthOK
}

// can reports whether the caller holds a capability. It opens nothing by itself: a device still has
// to belong to the caller, and a control session still needs the consent given on the device.
func (p mcpPrincipal) can(capability string) bool { return slices.Contains(p.Scopes, capability) }

// claims presents a principal to the grant-mode tools, which were written for introspection claims.
// A personal access token never carries the advanced scopes, so those tools stay out of its reach.
func (p mcpPrincipal) claims() cloudClaims {
	c := cloudClaims{Active: true, Subject: p.Subject, Audience: p.Audience, ClientID: p.ClientID,
		Scope: p.OAuthScope, Exp: p.Expires.Unix(), TokenUse: "access"}
	if p.Via != viaPAT {
		return c
	}
	c.Audience, c.ClientID, c.Scope = cloudResource, mcpOAuthClientIDs()[0], "openid profile"
	if p.can(capAct) {
		// In grant mode this one scope gates every tool that is not a read, input tools included. So
		// cloudMCP checks mcpToolCapability before any of them.
		c.Scope += " commander:control"
	}
	if p.Expires.IsZero() {
		c.Exp = time.Now().Add(mcpPATClaimLife).Unix()
	}
	return c
}

// mcpAudience accepts both forms RFC 7662 allows: one string or an array of strings.
type mcpAudience []string

func (a *mcpAudience) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*a = nil
		if one != "" {
			*a = mcpAudience{one}
		}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return err
	}
	*a = many
	return nil
}

type mcpIntrospection struct {
	Active   bool        `json:"active"`
	Subject  string      `json:"sub"`
	Audience mcpAudience `json:"aud"`
	ClientID string      `json:"client_id"`
	Scope    string      `json:"scope"`
	Exp      int64       `json:"exp"`
	TokenUse string      `json:"token_use"`
}

// introspectMCPToken asks NabuAuth about one bearer. Each mode keeps its own gateway credentials.
func introspectMCPToken(ctx context.Context, tok string, s mcpSurface) (mcpIntrospection, mcpAuthResult) {
	var in mcpIntrospection
	form := url.Values{"token": {tok}}
	id, secret := os.Getenv("NABU_MCP_INTROSPECTION_CLIENT_ID"), os.Getenv("NABU_MCP_INTROSPECTION_CLIENT_SECRET")
	if s == surfaceGrant {
		if id == "" || len(secret) < 32 {
			return in, mcpAuthInvalid
		}
	} else {
		if !sso.enabled() {
			return in, mcpAuthInvalid
		}
		form.Set("client_id", nabuClient)
		form.Set("client_secret", sso.secret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, nabuIssuer+"/oauth/introspect", strings.NewReader(form.Encode()))
	if err != nil {
		return in, mcpAuthInvalid
	}
	if s == surfaceGrant {
		req.SetBasicAuth(id, secret)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := sso.client.Do(req)
	if err != nil {
		return in, mcpAuthUnavailable
	}
	if nabuDecode(resp, &in) != nil {
		// Neither an outage nor a throttled gateway says anything about the token.
		if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
			return in, mcpAuthUnavailable
		}
		return in, mcpAuthInvalid
	}
	return in, mcpAuthOK
}

// ok is the only claim check. Public mode adds the profile scope and the account rules.
func (in mcpIntrospection) ok(s mcpSurface, now time.Time) bool {
	return in.Active && in.Subject != "" && in.TokenUse == "access" && in.Exp > now.Unix() &&
		mcpClientAllowed(in.ClientID) && mcpAudienceOK(in.Audience, in.ClientID, s) && hasCloudScope(in.Scope, "openid") &&
		(s == surfaceGrant || hasCloudScope(in.Scope, "profile")) && mcpSubjectAllowed(in.Subject, s)
}

// matched is the audience value that made the token acceptable.
func (in mcpIntrospection) matched(s mcpSurface) string {
	for _, resource := range mcpResourceURLs() {
		if slices.Contains(in.Audience, resource) {
			return resource
		}
	}
	if len(in.Audience) > 0 && s == surfacePublic {
		return in.Audience[0]
	}
	return ""
}

// mcpSubjectAllowed applies the account rules of public mode. In grant mode NABU_MCP_SUBJECT_GRANTS
// names every subject, so there is nothing to add.
func mcpSubjectAllowed(subject string, s mcpSurface) bool {
	return s == surfaceGrant || (sso.permits(subject) && !strings.HasPrefix(subject, "client:"))
}
