package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
 "sort"
	"strings"
	"time"
)


func publicProtectedResource(w http.ResponseWriter, r *http.Request) {
	write(w, 200, map[string]any{"resource": nabuOrigin + "/mcp", "authorization_servers": []string{nabuIssuer}, "scopes_supported": mcpPublicScopes(), "bearer_methods_supported": []string{"header"}})
}

func publicCloudTools() []any {
	tools := []any{}
	add := func(name, description string, fields map[string]any, required []string, read bool) {
		schema := map[string]any{"type": "object", "properties": fields, "additionalProperties": false}
		if len(required) > 0 {
			schema["required"] = required
		}
		schemes := []map[string]any{{"type": "oauth2", "scopes": []string{"openid", "profile"}}}
		tools = append(tools, map[string]any{"name": name, "description": description, "inputSchema": schema, "securitySchemes": schemes, "_meta": map[string]any{"securitySchemes": schemes}, "annotations": map[string]bool{"readOnlyHint": read, "destructiveHint": false, "openWorldHint": !read, "idempotentHint": read}})
	}
	add("device_status", "List my linked computers, last contact, online status and enabled desktop actions.", map[string]any{}, nil, true)
	add("recent_requests", "Show my recent desktop requests and their status.", map[string]any{}, nil, true)
	add("request_result", "Read the result of one of my requests.", map[string]any{"id": map[string]string{"type": "string"}}, []string{"id"}, true)
	add("desktop_action", "Open a web address, search Google, open a configured app or a workspace folder on a selected online computer.", map[string]any{
		"device_id": map[string]string{"type": "string"},
		"operation": map[string]any{"type": "string", "enum": []string{"open_url", "search_web", "open_app", "open_folder"}},
		"path":      map[string]string{"type": "string", "description": "HTTP(S) URL, search terms, approved app name, or folder path."},
	}, []string{"device_id", "operation", "path"}, false)
	if publicBrowserEnabled(){tools=append(tools,browserToolDefinition(true),publicBrowserResultTool())}
	return append(append(tools, controlTools()...), commanderProfileTool())
}

func (g *Gateway) publicCloudCall(r *http.Request, owner string, params json.RawMessage) any {
	if result,handled:=g.publicBrowserCall(owner,params);handled{return result}
	if result, handled := g.controlCall(r, owner, params); handled { return result }
	var call struct {
		Name      string
		Arguments struct {
			ID        string
			Device    string `json:"device_id"`
			Operation string
			Path      string
		}
	}
	reply := func(message string, bad bool) any {
		return map[string]any{"isError": bad, "content": []map[string]string{{"type": "text", "text": message}}}
	}
	if json.Unmarshal(params, &call) != nil {
		return reply("Invalid arguments", true)
	}
	var paramsObject struct {
		Name      string
		Arguments map[string]json.RawMessage
	}
	if json.Unmarshal(params, &paramsObject) != nil {
		return reply("Invalid arguments", true)
	}
	allowed := map[string][]string{"device_status": {}, "recent_requests": {}, "request_result": {"id"}, "desktop_action": {"device_id", "operation", "path"}}
	keys, ok := allowed[call.Name]
	if !ok {
		return reply("Unknown tool", true)
	}
	if len(paramsObject.Arguments) != len(keys) {
		return reply("Invalid arguments", true)
	}
	for _, key := range keys {
		var value string
		raw, ok := paramsObject.Arguments[key]
		if !ok || json.Unmarshal(raw, &value) != nil || strings.TrimSpace(value) == "" {
			return reply("Invalid arguments", true)
		}
	}
	a := call.Arguments
	ctx := context.WithValue(r.Context(), workspaceSubjectKey{}, owner)
	request := r.WithContext(ctx)
	recorder := httptest.NewRecorder()
	switch call.Name {
	case "device_status":
		g.devices(recorder, request)
	case "recent_requests":
		g.publicNavigationJobs(recorder, request)
	case "request_result":
		request.SetPathValue("id", a.ID)
		g.publicNavigationJob(recorder, request)
	case "desktop_action":
		if !publicDesktopOperation(a.Operation) {
			return reply("Unsupported desktop action", true)
		}
		body, _ := json.Marshal(map[string]any{"device_id": a.Device, "operation": a.Operation, "path": a.Path, "timeout_seconds": 20})
		request.Body = io.NopCloser(bytes.NewReader(body))
		g.submit(recorder, request)
	default:
		return reply("Unknown tool", true)
	}
	return reply(recorder.Body.String(), recorder.Code >= 400)
}

// A tool invocation with no credentials starts the sign-in of the client. Never
// dispatch the tool, including when a rejected token is supplied.
func publicLoginRequired(w http.ResponseWriter, r *http.Request, id json.RawMessage, rejected bool) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("WWW-Authenticate", mcpPublicChallenge)
	if mcpNoID(id) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	// Preserve transport-level rejection of invalid bearer credentials.
	status := http.StatusUnauthorized
	if !rejected {
		status = mcpAnonymousStatus(r)
	}
	write(w, status, map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result": map[string]any{
			"isError": true,
			"content": []map[string]string{{"type": "text", "text": "Sign in to Nabu Commander Cloud to continue."}},
			"_meta":   map[string]any{"mcp/www_authenticate": []string{mcpPublicChallenge}},
		},
	})
}

func (g *Gateway) publicCloudMCP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "" {
		fail(w, 403, "Unsupported origin")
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
	if !mcpHeaderVersionOK(r, req.Method) {
		mcpBadVersion(w)
		return
	}
	// Schema discovery is public. No account data or action is public.
	isCall := req.Method == "tools/call"
	if isCall {
		w.Header().Set("Cache-Control", "no-store")
	}
	p, result := mcpPrincipal{}, mcpAuthAnonymous
	if isCall || !mcpLegacyLenient() {
		p, result = g.resolveMCPPrincipal(r, surfacePublic)
	}
	owner := p.Subject
	if result == mcpAuthOK && owner == "" { // an empty owner would match every device
		result = mcpAuthInvalid
	}
	switch {
	case result == mcpAuthLimited:
		g.mcpTooMany(w, r, req.ID)
		return
	case result == mcpAuthUnavailable:
		mcpUnavailable(w, req.ID)
		return
	case isCall && result != mcpAuthOK:
		publicLoginRequired(w, r, req.ID, r.Header.Get("Authorization") != "")
		return
	case result == mcpAuthInvalid:
		mcpUnauthorized(w, req.ID)
		return
	}
	if result == mcpAuthOK {
		r = r.WithContext(withMCPPrincipal(r.Context(), p))
	}
	if mcpNoID(req.ID) {
		w.WriteHeader(202)
		return
	}
	response := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	switch req.Method {
	case "initialize":
		response["result"] = mcpInitializeResult(req.Params, mcpHTTPFallback, "nabu-commander-cloud")
	case "ping":
		response["result"] = map[string]any{}
	case "tools/list":
		response["result"] = map[string]any{"tools": publicCloudTools()}
	case "tools/call":
		var call struct {
			Name      string
			Arguments json.RawMessage
		}
		valid := json.Unmarshal(req.Params, &call) == nil
		if need := mcpToolCapability(call.Name); !p.can(need) {
			mcpScopeDenied(w, req.ID, p, need)
			return
		}
		if valid && call.Name == "get_profile" {
			var args map[string]json.RawMessage
			if len(call.Arguments) > 0 && (json.Unmarshal(call.Arguments, &args) != nil || args == nil || len(args) != 0) {
				response["error"] = map[string]any{"code": -32602, "message": "get_profile takes no arguments"}
				break
			}
			profile, status := commanderProfile(r, p)
			if status == http.StatusUnauthorized {
				publicLoginRequired(w, r, req.ID, true)
				return
			}
			if status != http.StatusOK {
				response["error"] = map[string]any{"code": -32603, "message": "Nabu profile temporarily unavailable"}
				break
			}
			response["result"] = profile
			break
		}
		response["result"] = g.publicCloudCall(r, owner, req.Params)
	default:
		response["error"] = map[string]any{"code": -32601, "message": "Method not found"}
	}
	write(w, 200, response)
}

// Public connector history excludes advanced commands, attachments and private operator jobs.
func (g *Gateway) publicNavigationJobs(w http.ResponseWriter,r *http.Request) {
 g.mu.Lock(); defer g.mu.Unlock()
 out:=[]Job{}
 for _,j:=range g.state.Jobs {
  if !g.jobVisible(r,j)||!publicDesktopOperation(j.Operation){continue}
  c:=*j
  if c.Status=="queued"&&time.Since(c.Created)>=time.Hour{c.Status="expired"}
  if c.Status=="running"&&time.Since(c.Started)>time.Duration(c.Timeout+60)*time.Second{c.Status="unknown"}
  c.Result=nil;c.Data=""
  out=append(out,c)
 }
 sort.Slice(out,func(i,j int)bool{return out[i].Created.After(out[j].Created)})
 if len(out)>200{out=out[:200]}
 write(w,200,out)
}
func (g *Gateway) publicNavigationJob(w http.ResponseWriter,r *http.Request) {
 g.mu.Lock(); defer g.mu.Unlock()
 j:=g.state.Jobs[r.PathValue("id")]
 if !g.jobVisible(r,j)||!publicDesktopOperation(j.Operation){fail(w,404,"not found");return}
 c:=*j
 if c.Status=="queued"&&time.Since(c.Created)>=time.Hour{c.Status="expired"}
 if c.Status=="running"&&time.Since(c.Started)>time.Duration(c.Timeout+60)*time.Second{c.Status="unknown"}
 c.Data=""
 write(w,200,c)
}
