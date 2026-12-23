package main

import (
	"net/http"
	"sync"
	"time"
)

// W0 stub, owned by W1-auth. Zero values must stay usable: tests build &Gateway{}.
type mcpIntrospectionCache struct { // Gateway.mcpSeen: recent NabuAuth introspection answers
	mu sync.Mutex
	m  map[string]mcpPrincipal // key: SHA-256 of the bearer
}
type mcpFailureLimiter struct { // Gateway.mcpFail: rejected credentials per client address
	mu sync.Mutex
	m  map[string][]time.Time
}

// mcpAuthRoutes registers the token and connect-status routes (table R1).
func (g *Gateway) mcpAuthRoutes(m *http.ServeMux) {}

// mcpStateLoaded runs once after the state file was read, before the server listens.
func (g *Gateway) mcpStateLoaded() {}
