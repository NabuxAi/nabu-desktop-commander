package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
 "sort"
	"strings"
	"time"
)


func publicProtectedResource(w http.ResponseWriter, r *http.Request) {
	write(w, 200, map[string]any{"resource": nabuOrigin + "/mcp", "authorization_servers": []string{nabuIssuer}, "scopes_supported": publicResourceScopes(), "bearer_methods_supported": []string{"header"}})
}

func publicCloudOwner(r *http.Request) (string, downloadAuth) {
	access := bearer(r)
	if !sso.enabled() || len(access) < 32 || len(access) > 16384 {
		return "", downloadAuth{}
	}
	form := url.Values{"client_id": {nabuClient}, "client_secret": {sso.secret}, "token": {access}}
	req, err := http.NewRequestWithContext(r.Context(), "POST", nabuIssuer+"/oauth/introspect", strings.NewReader(form.Encode()))
	if err != nil {
		return "", downloadAuth{}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := sso.client.Do(req)
	if err != nil {
		return "", downloadAuth{}
	}
	var claims struct {
		Active bool
		Sub    string
		Aud    string
		Client string `json:"client_id"`
		Use    string `json:"token_use"`
		Scope  string `json:"scope"`
		Exp    int64
	}
	if nabuDecode(response, &claims) != nil || !claims.Active || claims.Client != cloudClient || claims.Aud != cloudClient || claims.Use != "access" || !publicCloudScope(claims.Scope, "openid") || !publicCloudScope(claims.Scope, "profile") || claims.Exp <= time.Now().Unix() || !sso.permits(claims.Sub) || strings.HasPrefix(claims.Sub, "client:") {
		return "", downloadAuth{}
	}
	return claims.Sub, downloadAuth{claims.Scope, time.Unix(claims.Exp, 0)}
}

func publicCloudScope(scopes, want string) bool {
	for _, scope := range strings.Fields(scopes) {
		if scope == want {
			return true
		}
	}
	return false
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
	add("device_status", "List my linked computers, last contact, online status, reported agent version if available, and enabled desktop actions. Check the required action even when exec_enabled is true.", map[string]any{}, nil, true)
	add("recent_requests", "Show my recent desktop requests and their status.", map[string]any{}, nil, true)
	add("request_result", "Read the result of one of my requests.", map[string]any{"id": map[string]string{"type": "string"}}, []string{"id"}, true)
	add("desktop_action", "Open a web address, search Google, open a configured app or a workspace folder, draw a temporary shape, control approved local media, or find model filenames in approved folders on a selected online computer. Read or set monitor brightness only on a Windows device that advertises brightness. Turn off both displays on an authorized Windows computer. Run a fixed check on a device advertising diagnostic.", map[string]any{
		"device_id": map[string]string{"type": "string"},
		"operation": map[string]any{"type": "string", "enum": []string{"open_url", "search_web", "open_app", "open_folder", "draw", "find_model", "media", brightnessOp, displayOffOp, checksOp}},
		"path":      map[string]string{"type": "string", "description": "HTTP(S) URL, search terms, approved app name, or relative folder path (use . to open the approved folder itself). " + inkHelp + " " + inkFindHelp + " " + mediaHelp + " " + brightnessHelp + " " + displayOffHelp + " " + checksHelp},
	}, []string{"device_id", "operation", "path"}, false)
	if publicBrowserEnabled(){tools=append(tools,browserToolDefinition(true),publicBrowserResultTool())}
	if publicSSHEnabled() {
		tools = append(tools, sshTools()...)
	}
	if downloadsEnabled() {
		tools = append(tools, downloadsTools()...)
	}
	tools = append(tools, studioTools()...)
	return append(tools, commanderProfileTool())
}

func (g *Gateway) publicCloudCall(r *http.Request, owner string, params json.RawMessage) any {
	if result,handled:=g.publicBrowserCall(owner,params);handled{return result}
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
		if !isDesktopOperation(a.Operation) {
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

// A tool invocation with no credentials can start ChatGPT's account-linking
// UI. Never dispatch the tool, including when a rejected token is supplied.
func publicLoginRequired(w http.ResponseWriter, id json.RawMessage, rejected bool) {
	const challenge = `Bearer resource_metadata="https://link.nabuxai.com/.well-known/oauth-protected-resource/mcp", scope="openid profile", error="invalid_token", error_description="Sign in to Nabu Commander Cloud to continue"`
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("WWW-Authenticate", challenge)
	if len(id) == 0 || string(id) == "null" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	// Preserve transport-level rejection of invalid bearer credentials.
	status := http.StatusOK
	if rejected {
		status = http.StatusUnauthorized
	}
	write(w, status, map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result": map[string]any{
			"isError": true,
			"content": []map[string]string{{"type": "text", "text": "Sign in to Nabu Commander Cloud to continue."}},
			"_meta":   map[string]any{"mcp/www_authenticate": []string{challenge}},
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
	// Schema discovery is public. No account data or action is public.
	owner := ""
	var auth downloadAuth
	if req.Method == "tools/call" {
		w.Header().Set("Cache-Control", "no-store")
		owner, auth = publicCloudOwner(r)
		if owner == "" {
			publicLoginRequired(w, req.ID, r.Header.Get("Authorization") != "")
			return
		}
	}
	if len(req.ID) == 0 || string(req.ID) == "null" {
		w.WriteHeader(202)
		return
	}
	response := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	switch req.Method {
	case "initialize":
		var p struct{ ProtocolVersion string }
		json.Unmarshal(req.Params, &p)
		switch p.ProtocolVersion {
		case "2025-03-26", "2025-06-18", "2025-11-25":
		default:
			p.ProtocolVersion = "2025-06-18"
		}
		response["result"] = map[string]any{"protocolVersion": p.ProtocolVersion, "serverInfo": map[string]string{"name": "nabu-commander-cloud", "version": version}, "capabilities": map[string]any{"tools": map[string]any{}}}
	case "ping":
		response["result"] = map[string]any{}
	case "tools/list":
		response["result"] = map[string]any{"tools": publicCloudTools()}
	case "tools/call":
		var call struct {
			Name      string
			Arguments json.RawMessage
		}
		if json.Unmarshal(req.Params, &call) == nil && call.Name == "get_profile" {
			var args map[string]json.RawMessage
			if len(call.Arguments) > 0 && (json.Unmarshal(call.Arguments, &args) != nil || args == nil || len(args) != 0) {
				response["error"] = map[string]any{"code": -32602, "message": "get_profile takes no arguments"}
				break
			}
			profile, status := commanderProfile(r, owner)
			if status == http.StatusUnauthorized {
				publicLoginRequired(w, req.ID, true)
				return
			}
			if status != http.StatusOK {
				response["error"] = map[string]any{"code": -32603, "message": "Nabu profile temporarily unavailable"}
				break
			}
			response["result"] = profile
			break
		}
		if strings.HasPrefix(call.Name, "studio_") {
			response["result"] = g.studioCall(owner, auth, call.Name, call.Arguments)
			break
		}
		if call.Name == sshOp || call.Name == sshResultOp {
			response["result"] = g.sshCall(owner, auth, call.Name, call.Arguments)
			break
		}
		if call.Name == downloadsOp || call.Name == downloadsResultOp {
			response["result"] = g.downloadsCall(owner, auth, call.Name, call.Arguments)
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
  if !g.jobVisible(r,j)||!isDesktopOperation(j.Operation){continue}
  c:=*j
  if c.Status=="queued"&&(desktopRequestExpired(&c)||time.Since(c.Created)>=time.Hour){c.Status="expired"}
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
 if !g.jobVisible(r,j)||!isDesktopOperation(j.Operation){fail(w,404,"not found");return}
 c:=*j
 if c.Status=="queued"&&(desktopRequestExpired(&c)||time.Since(c.Created)>=time.Hour){c.Status="expired"}
 if c.Status=="running"&&time.Since(c.Started)>time.Duration(c.Timeout+60)*time.Second{c.Status="unknown"}
 c.Data=""
 write(w,200,c)
}
