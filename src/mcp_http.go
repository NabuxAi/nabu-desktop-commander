package main

import (
	"encoding/json"
	"net/http"
	"os"
	"time"
)

// Stateless, JSON-only MCP preview. Separate read-only credential, never the device/admin token.
func (g *Gateway) mcpHTTP(w http.ResponseWriter, r *http.Request) {
	secret := os.Getenv("NABU_MCP_READ_TOKEN")
	pilotSecret := os.Getenv("NABU_MCP_PILOT_TOKEN")
	pilotOK := len(pilotSecret)>=32 && !equal(pilotSecret,g.admin) && !equal(pilotSecret,secret) && equal(pilotSecret,bearer(r))
	readOK := len(secret)>=32 && !equal(secret,g.admin) && equal(secret,bearer(r))
	if !readOK && !pilotOK {
		g.cloudMCP(w, r) // not a static token: OAuth cloud MCP (public discovery, OAuth for every call)
		return
	}
	if r.Header.Get("Origin") != "" {
		fail(w, 403, "browser origins not supported")
		return
	}
	var req rpcRequest
	if !decode(w, r, &req) {
		return
	}
	if req.JSONRPC != "2.0" {
		fail(w, 400, "invalid JSON-RPC")
		return
	}
	if len(req.ID) == 0 || string(req.ID) == "null" {
		w.WriteHeader(202)
		return
	}
	resp := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	var result any
	switch req.Method {
	case "initialize":
		result = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "nabu-desktop-commander", "version": version}}
	case "ping":
		result = map[string]any{}
	case "tools/list":
		tools := []any{map[string]any{"name": "device_status", "description": "Read enrolled device health only", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}}}
		if pilotOK { tools=append(tools,pilotToolDefinitions()...) }
		result = map[string]any{"tools":tools}
	case "tools/call":
		var p struct {
			Name string `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(req.Params, &p) == nil && pilotOK && (p.Name=="task_submit" || p.Name=="task_status" || p.Name=="task_cancel") {
			result=g.pilotToolCall(p.Name,p.Arguments)
			break
		}
		if json.Unmarshal(req.Params, &p) != nil || p.Name != "device_status" {
			resp["error"] = map[string]any{"code": -32602, "message": "unknown tool"}
			write(w, 200, resp)
			return
		}
		g.mu.Lock()
		devices := []map[string]any{}
		for _, d := range g.state.Devices {
			devices = append(devices, map[string]any{"id": d.ID, "name": d.Name, "os": d.OS, "arch": d.Arch, "pilot_enabled":d.PilotEnabled, "pilot_input_configured":d.PilotInputEnabled, "online": !d.LastSeen.IsZero() && time.Since(d.LastSeen) < 45*time.Second})
		}
		g.mu.Unlock()
		b, _ := json.Marshal(devices)
		result = map[string]any{"content": []map[string]string{{"type": "text", "text": string(b)}}}
	default:
		resp["error"] = map[string]any{"code": -32601, "message": "method not found"}
		write(w, 200, resp)
		return
	}
	resp["result"] = result
	write(w, 200, resp)
}

// Report configuration, not credentials or a client handshake. Authenticated read only.
func (g *Gateway) mcpStatus(w http.ResponseWriter, r *http.Request) {
	secret := os.Getenv("NABU_MCP_READ_TOKEN")
	pilot := os.Getenv("NABU_MCP_PILOT_TOKEN")
	write(w, 200, map[string]any{"pilot_configured": len(pilot)>=32 && !equal(pilot,g.admin) && !equal(pilot,secret), "configured": len(secret) >= 32 && !equal(secret, g.admin), "auth": "separate read-only Bearer token", "oauth": false, "protocol": "2025-03-26", "tools": []map[string]string{{"name": "device_status", "description": "Read enrolled device health only"}}})
}
