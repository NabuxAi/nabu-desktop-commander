package main

import (
	"log"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
)

var (
	mcpClientIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{3,64}$`)
	mcpClientIDsLogged sync.Map // values of envMCPClientIDs that were already reported
)

// mcpOAuthClientIDs lists the OAuth clients whose tokens are accepted. The variable replaces the
// default. Every id in it must be a client that is used for Nabu Commander only: until NabuAuth
// binds tokens to a resource, a token of a listed client is all the proof there is.
func mcpOAuthClientIDs() []string {
	raw := os.Getenv(envMCPClientIDs)
	ids, dropped := []string{}, 0
	for _, id := range strings.FieldsFunc(raw, func(c rune) bool { return c == ',' || c == ' ' || c == '\t' || c == '\r' || c == '\n' }) {
		if !mcpClientIDPattern.MatchString(id) {
			dropped++
		} else if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if dropped > 0 {
		if _, seen := mcpClientIDsLogged.LoadOrStore(raw, true); !seen {
			log.Printf("%s: ignored %d malformed entries", envMCPClientIDs, dropped)
		}
	}
	if len(ids) == 0 {
		return []string{cloudClient}
	}
	return ids
}

func mcpClientAllowed(id string) bool {
	return slices.ContainsFunc(mcpOAuthClientIDs(), func(allowed string) bool { return equal(allowed, id) })
}

// mcpResourceURLs are the resource identifiers of this server. There is one address.
func mcpResourceURLs() []string { return []string{cloudResource} }

// mcpAudienceOK is the only audience rule. Grant mode needs a token bound to this resource. Public
// mode also takes a token whose single audience is its own client id, which is what NabuAuth issued
// before it bound tokens to resources; NABU_MCP_REQUIRE_RESOURCE_AUD=1 ends that.
func mcpAudienceOK(aud []string, clientID string, s mcpSurface) bool {
	for _, resource := range mcpResourceURLs() {
		if slices.Contains(aud, resource) {
			return true
		}
	}
	return s == surfacePublic && os.Getenv(envMCPResourceAud) != "1" && clientID != "" && len(aud) == 1 && equal(aud[0], clientID)
}

// mcpPublicScopes is what the public metadata advertises.
func mcpPublicScopes() []string {
	scopes := []string{"openid", "profile"}
	if need := os.Getenv(envMCPControlScope); need != "" {
		scopes = append(scopes, need)
	}
	return scopes
}

// mcpToolCapability names what a caller needs for a tool, in public and in grant mode. Whatever injects
// input or reads the screen needs capControl. An unknown tool needs capAct, so a new tool is never
// readable by accident.
func mcpToolCapability(tool string) string {
	switch tool {
	case "device_status", "request_result", "recent_requests", "get_profile", "browser_result":
		return capRead
	case toolControlSession, toolComputer, toolComputerTask, toolPhone,
		"computer_action", "desktop_input", "mobile_action": // the last three exist in grant mode only
		return capControl
	}
	if strings.HasPrefix(tool, "advanced_") {
		return capControl
	}
	return capAct
}

// mcpLegacyLenient reports the way back to the 0.6 answers of the /mcp handlers.
func mcpLegacyLenient() bool { return os.Getenv(envMCPLegacyLenient) == "1" }
