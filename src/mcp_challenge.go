package main

import (
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// mcpPublicChallenge is what every client of the public address gets when it has to sign in. It
// names an error even when no token was sent, because ChatGPT shows its sign-in only then.
const mcpPublicChallenge = `Bearer resource_metadata="https://link.nabuxai.com/.well-known/oauth-protected-resource/mcp", scope="openid profile", error="invalid_token", error_description="Sign in to Nabu Commander Cloud to continue"`

// mcpScopeChallenge asks a signed-in client to sign in again with the remote-control scope.
func mcpScopeChallenge() string {
	return `Bearer resource_metadata="` + cloudMetadata + `", scope="` + strings.Join(mcpPublicScopes(), " ") +
		`", error="insufficient_scope", error_description="Allow remote control for Nabu Commander to continue"`
}

// mcpAnonymousStatus is the HTTP status of a refused tools/call that carried no credential. Most
// clients start their sign-in from a 401. ChatGPT needs a 200 and reads the challenge in the body.
// The User-Agent decides nothing but this number.
func mcpAnonymousStatus(r *http.Request) int {
	if os.Getenv(envMCPChallengeStatus) == "200" || strings.HasPrefix(r.UserAgent(), "openai-mcp") {
		return http.StatusOK
	}
	return http.StatusUnauthorized
}

// mcpNoID reports a notification, which gets no body.
func mcpNoID(id json.RawMessage) bool { return len(id) == 0 || string(id) == "null" }

// mcpRefuse writes a JSON-RPC error with an HTTP status. Nothing of the request but its id is repeated.
func mcpRefuse(w http.ResponseWriter, id json.RawMessage, status, code int, message string) {
	w.Header().Set("Cache-Control", "no-store")
	if mcpNoID(id) {
		w.WriteHeader(status)
		return
	}
	write(w, status, map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message}})
}

// mcpUnauthorized refuses a rejected bearer on any public method but tools/call.
func mcpUnauthorized(w http.ResponseWriter, id json.RawMessage) {
	w.Header().Set("WWW-Authenticate", mcpPublicChallenge)
	mcpRefuse(w, id, http.StatusUnauthorized, -32001, "Unauthorized")
}

func mcpUnavailable(w http.ResponseWriter, id json.RawMessage) {
	w.Header().Set("Retry-After", "5")
	mcpRefuse(w, id, http.StatusServiceUnavailable, -32603, "Sign-in service temporarily unavailable")
}

func (g *Gateway) mcpTooMany(w http.ResponseWriter, r *http.Request, id json.RawMessage) {
	wait := g.mcpFail.retryAfter(mcpClientIP(r), strings.HasPrefix(mcpBearer(r), accessTokenPrefix), time.Now())
	w.Header().Set("Retry-After", strconv.Itoa(max(1, int((wait+time.Second-1)/time.Second))))
	mcpRefuse(w, id, http.StatusTooManyRequests, -32000, "Too many failed sign-in attempts. Try again later.")
}

// mcpScopeDenied answers a signed-in caller that lacks a capability. Only an OAuth client can ask for
// more, so only an OAuth client gets a challenge.
func mcpScopeDenied(w http.ResponseWriter, id json.RawMessage, p mcpPrincipal, need string) {
	w.Header().Set("Cache-Control", "no-store")
	text := "This access token does not include the permission " + need + ". Create a token that has it in Nabu Commander."
	result := map[string]any{"isError": true}
	if p.Via == viaOAuth {
		text = "Allow remote control for Nabu Commander to continue."
		challenge := mcpScopeChallenge()
		w.Header().Set("WWW-Authenticate", challenge)
		result["_meta"] = map[string]any{"mcp/www_authenticate": []string{challenge}}
	}
	result["content"] = []map[string]string{{"type": "text", "text": text}}
	write(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}
