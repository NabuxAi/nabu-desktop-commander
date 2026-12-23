package main

import (
	"encoding/json"
	"net/http"
	"strings"
)

// The host chooses the OAuth connection. The tool never accepts an account selector.
func commanderProfileTool() map[string]any {
	schemes := []map[string]any{{"type": "oauth2", "scopes": []string{"openid", "profile"}}}
	return map[string]any{
		"name":        "get_profile",
		"description": "Identify the Nabu account authorized for this connection. The opaque ID stays the same across reconnections.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
		"outputSchema": map[string]any{
			"$schema": "https://json-schema.org/draft/2020-12/schema",
			"type":    "object",
			"properties": map[string]any{
				"id":       map[string]any{"type": "string", "minLength": 1, "pattern": "\\S"},
				"name":     map[string]string{"type": "string"},
				"nickname": map[string]string{"type": "string"},
				"email":    map[string]string{"type": "string"},
			},
			"required":             []string{"id"},
			"additionalProperties": false,
		},
		"securitySchemes": schemes,
		"_meta":           map[string]any{"openai/profile": true, "securitySchemes": schemes},
		"annotations":     map[string]bool{"readOnlyHint": true, "openWorldHint": false, "destructiveHint": false, "idempotentHint": true},
	}
}

// p.Subject is the immutable NabuAuth subject of the verified caller. Resolve display data from
// that same OAuth token, never from a dashboard session. A personal access token means nothing to
// NabuAuth, so its profile is the subject alone and no request goes out.
func commanderProfile(r *http.Request, p mcpPrincipal) (map[string]any, int) {
	if strings.TrimSpace(p.Subject) == "" {
		return nil, http.StatusUnauthorized
	}
	if p.Via == viaPAT {
		return mcpProfileResult(map[string]string{"id": p.Subject}), http.StatusOK
	}
	if bearer(r) == "" {
		return nil, http.StatusUnauthorized
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, nabuIssuer+"/oauth/userinfo", nil)
	if err != nil {
		return nil, http.StatusBadGateway
	}
	req.Header.Set("Authorization", "Bearer "+bearer(r))
	resp, err := sso.client.Do(req)
	if err != nil {
		return nil, http.StatusBadGateway
	}
	var user struct {
		Subject string `json:"sub"`
		Client  string `json:"client_id"`
		Name    string `json:"name"`
		Handle  string `json:"preferred_username"`
	}
	if err := nabuDecode(resp, &user); err != nil {
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return nil, http.StatusUnauthorized
		}
		return nil, http.StatusBadGateway
	}
	if user.Subject != p.Subject || (user.Client != "" && user.Client != p.ClientID) {
		return nil, http.StatusUnauthorized
	}
	profile := map[string]string{"id": p.Subject}
	if name := strings.TrimSpace(user.Name); name != "" {
		profile["name"] = name
	}
	if handle := strings.TrimSpace(user.Handle); handle != "" {
		profile["nickname"] = handle
	}
	return mcpProfileResult(profile), http.StatusOK
}

func mcpProfileResult(profile map[string]string) map[string]any {
	payload, _ := json.Marshal(profile)
	return map[string]any{
		"structuredContent": profile,
		"content":           []map[string]string{{"type": "text", "text": string(payload)}},
		"isError":           false,
	}
}
