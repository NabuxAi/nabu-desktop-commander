package main

import (
	"context"
	"net/http"
	"time"
)

// FROZEN after wave 0. W1-auth adds methods and helpers in its own files.
// Environment names read by the MCP authentication layer.
const (
	envMCPClientIDs       = "NABU_MCP_OAUTH_CLIENT_IDS"     // comma list; replaces the default, which is exactly {cloudClient}
	envMCPTokens          = "NABU_MCP_TOKENS"               // "0" turns personal access tokens off
	envMCPChallengeStatus = "NABU_MCP_CHALLENGE_STATUS"     // "200" answers an anonymous tools/call with 200 for every client
	envMCPResourceAud     = "NABU_MCP_REQUIRE_RESOURCE_AUD" // "1" requires aud == the resource URL
	envMCPControlScope    = "NABU_MCP_CONTROL_SCOPE"        // OAuth scope that grants capControl
	envMCPLegacyLenient   = "NABU_MCP_LEGACY_LENIENT"       // "1" restores the 0.6 behaviour (rollback aid)
)

type mcpSurface int

const (
	surfacePublic mcpSurface = iota // POST /mcp, public mode: anonymous discovery; an anonymous tools/call is a sign-in challenge
	surfaceGrant                    // POST /mcp, grant mode
)
const capRead, capAct, capControl = "commander:read", "commander:act", "commander:control"

type mcpVia string

const viaOAuth, viaPAT, viaStaticRead, viaStaticPilot mcpVia = "oauth", "pat", "static_read", "static_pilot"

// mcpPrincipal is the one description of who is calling /mcp. Subject is the NabuAuth subject;
// it is compared with Device.Owner for every device a tool touches.
type mcpPrincipal struct {
	Subject                        string
	Via                            mcpVia
	ClientID, Audience, OAuthScope string
	Scopes                         []string // capRead, capAct, capControl
	TokenID                        string   // AccessToken.ID when Via == viaPAT
	Expires                        time.Time
}
type mcpAuthResult int

const (
	mcpAuthAnonymous   mcpAuthResult = iota // no credential presented
	mcpAuthOK                               // the principal is valid
	mcpAuthInvalid                          // a credential was presented and rejected
	mcpAuthLimited                          // too many failures from this address
	mcpAuthUnavailable                      // NabuAuth could not be reached
)

type mcpPrincipalKey struct{}

func withMCPPrincipal(ctx context.Context, p mcpPrincipal) context.Context {
	return context.WithValue(ctx, mcpPrincipalKey{}, p)
}
func mcpPrincipalOf(r *http.Request) (mcpPrincipal, bool) {
	p, ok := r.Context().Value(mcpPrincipalKey{}).(mcpPrincipal)
	return p, ok
}

// actor is the audit label of a principal. It never contains a secret.
func (p mcpPrincipal) actor() string {
	switch p.Via {
	case viaOAuth:
		return "oauth:" + p.ClientID
	case viaPAT:
		return "pat:" + p.TokenID
	case viaStaticRead:
		return "static:read"
	case viaStaticPilot:
		return "static:pilot"
	}
	return "unknown"
}

// controlClientLabel is the "client" of a control session and of its audit lines.
func controlClientLabel(r *http.Request) string {
	if p, ok := mcpPrincipalOf(r); ok {
		return p.actor()
	}
	if workspaceSubject(r) != "" {
		return "workspace"
	}
	return "unknown"
}

// AccessToken is a personal access token record (State.AccessTokens, key = ID). The token text is
// "nbc_" + ID (12 hex) + "_" + 64 hex, 81 characters; only its SHA-256 (hash()) is stored.
type AccessToken struct {
	ID        string     `json:"id"`
	Hash      string     `json:"hash"`
	Owner     string     `json:"owner"`
	Label     string     `json:"label"`
	Scopes    []string   `json:"scopes"`
	Created   time.Time  `json:"created"`
	Expires   *time.Time `json:"expires,omitempty"`
	LastUsed  *time.Time `json:"last_used,omitempty"`
	LastAgent string     `json:"last_agent,omitempty"`
	Revoked   *time.Time `json:"revoked,omitempty"`
}

const (
	accessTokenPrefix                           = "nbc_"
	accessTokenMaxPerOwner, accessTokenMaxTotal = 10, 5000
	accessTokenMaxDays, accessTokenLabelMax     = 365, 60
	accessTokenTouchEvery                       = 10 * time.Minute // LastUsed is written at most this often
	accessTokenRetention                        = 30 * 24 * time.Hour
)
