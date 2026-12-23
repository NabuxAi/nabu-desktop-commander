package main

import (
	"encoding/json"
	"net/http"
	"slices"
)

// mcpHTTPVersions are the MCP revisions this server speaks, on every transport.
var mcpHTTPVersions = []string{"2025-03-26", "2025-06-18", "2025-11-25"}

// The answer to a client that asks for an unknown revision, or for none.
const (
	mcpHTTPFallback   = "2025-06-18" // signed-in and public callers of /mcp
	mcpStaticFallback = "2025-03-26" // callers with a static token of the environment
	mcpStdioFallback  = "2024-11-05" // the local "mcp" command
)

// negotiateMCPVersion echoes requested when it is in supported, otherwise it returns fallback.
func negotiateMCPVersion(requested string, supported []string, fallback string) string {
	if slices.Contains(supported, requested) {
		return requested
	}
	return fallback
}

// mcpInitializeResult is the only builder of an initialize result.
func mcpInitializeResult(params json.RawMessage, fallback, serverName string) map[string]any {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &p)
	return map[string]any{
		"protocolVersion": negotiateMCPVersion(p.ProtocolVersion, mcpHTTPVersions, fallback),
		"capabilities":    map[string]any{"tools": map[string]any{}},
		"serverInfo":      map[string]string{"name": serverName, "version": version},
	}
}

// mcpHeaderVersionOK applies the Streamable HTTP rule for the MCP-Protocol-Version header. A client
// that sends none is accepted, and initialize negotiates in its body.
func mcpHeaderVersionOK(r *http.Request, method string) bool {
	v := r.Header.Get("MCP-Protocol-Version")
	return v == "" || method == "initialize" || slices.Contains(mcpHTTPVersions, v) || mcpLegacyLenient()
}

// mcpBadVersion answers an unsupported header. The body is not a JSON-RPC error on purpose: newer
// clients read any other 400 as "older server" and fall back to initialize.
func mcpBadVersion(w http.ResponseWriter) {
	write(w, http.StatusBadRequest, map[string]any{"error": "unsupported MCP-Protocol-Version", "supported": mcpHTTPVersions})
}
