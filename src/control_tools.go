package main

import (
	"encoding/json"
	"net/http"
)

// W0 stub, owned by W1-gateway-control.
// controlTools lists the public control tools; nil unless controlEnabled().
func controlTools() []any { return nil }

// controlCall answers a public tools/call for a control tool; handled is false for any other tool.
// r carries the caller (mcpPrincipalOf); owner is the verified subject. Called without g.mu.
func (g *Gateway) controlCall(r *http.Request, owner string, params json.RawMessage) (result any, handled bool) {
	return nil, false
}

// controlRoutes registers the agent-facing and workspace control routes (table R2). Every handler,
// the sync route included, answers 404 {"error":"control disabled"} while controlEnabled() is false
// (decision 20); the agent reads that 404 as "no control on this server" and holds no lease.
func (g *Gateway) controlRoutes(m *http.ServeMux) {}
