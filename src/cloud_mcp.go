package main

import (
 "encoding/json"
 "errors"
 "net/http"
 "net/url"
 "os"
 "sort"
 "slices"
 "strings"
 "time"
)

const cloudClient = "nabu-commander-chatgpt"
const cloudResource = "https://link.nabuxai.com/mcp"
const cloudMetadata = "https://link.nabuxai.com/.well-known/oauth-protected-resource/mcp"

// Explicit subject-to-device grants. No default access to enrolled devices.
// The control grant is separate from reading and the agent's own local policy.
type cloudGrant struct {
 Devices []string `json:"devices"`
 AllowMute bool `json:"allow_mute"`
 AllowDeviceCommands bool `json:"allow_device_commands"`
 AllowAndroid bool `json:"allow_android"`
 AllowBrowser bool `json:"allow_browser"`
}
type cloudClaims struct {
 Active bool `json:"active"`
 Subject string `json:"sub"`
 Audience string `json:"aud"`
 ClientID string `json:"client_id"`
 Scope string `json:"scope"`
 Exp int64 `json:"exp"`
 TokenUse string `json:"token_use"`
}
func hasCloudScope(scopes, want string) bool {
 for _, v := range strings.Fields(scopes) { if v == want { return true } }
 return false
}
func (c cloudClaims) valid(now time.Time) bool {
 return c.Active && c.Subject != "" && c.ClientID == cloudClient && c.Audience == cloudResource &&
 c.TokenUse == "access" && c.Exp > now.Unix() && hasCloudScope(c.Scope, "openid")
}
func (g cloudGrant) permits(id string) bool {
 for _, v := range g.Devices { if v == id { return true } }
 return false
}
func cloudGrantFor(subject string) (cloudGrant, bool) {
 var grants map[string]cloudGrant
 if json.Unmarshal([]byte(os.Getenv("NABU_MCP_SUBJECT_GRANTS")), &grants) != nil { return cloudGrant{}, false }
 grant, ok := grants[subject]
 return grant, ok && len(grant.Devices)>0
}
func cloudProtectedResource(w http.ResponseWriter, r *http.Request) {
 scopes:=[]string{"openid","profile","commander:control"}
 if cloudAdvancedControlEnabled(){scopes=append(scopes,cloudInput.scope(),cloudAudio.scope(),cloudTerminal.scope(),cloudFiles.scope(),cloudScreenshot.scope())}
 write(w, 200, map[string]any{"resource":cloudResource,"authorization_servers":[]string{nabuIssuer},"scopes_supported":scopes,"bearer_methods_supported":[]string{"header"}})
}
func cloudChallenge(w http.ResponseWriter) {
 w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+cloudMetadata+`"`)
 fail(w,401,"NabuAuth access token required")
}
func cloudAuthenticate(r *http.Request) (cloudClaims, cloudGrant, error) {
 var c cloudClaims
 denied := errors.New("cloud authorization unavailable")
 clientID := os.Getenv("NABU_MCP_INTROSPECTION_CLIENT_ID")
 secret := os.Getenv("NABU_MCP_INTROSPECTION_CLIENT_SECRET")
 if clientID == "" || len(secret)<32 || bearer(r)=="" { return c,cloudGrant{},denied }
 form:=url.Values{"token":{bearer(r)}}
 req,e:=http.NewRequestWithContext(r.Context(),"POST",nabuIssuer+"/oauth/introspect",strings.NewReader(form.Encode()))
 if e!=nil { return c,cloudGrant{},denied }
 req.SetBasicAuth(clientID,secret)
 req.Header.Set("Content-Type","application/x-www-form-urlencoded")
 resp,e:=sso.client.Do(req)
 if e!=nil { return c,cloudGrant{},denied }
 if nabuDecode(resp,&c)!=nil || !c.valid(time.Now()) { return c,cloudGrant{},denied }
 grant,ok:=cloudGrantFor(c.Subject)
 if !ok { return c,cloudGrant{},denied }
 return c,grant,nil
}
func cloudTool(name,description string, props map[string]any, required []string, read bool) map[string]any {
 if required==nil {required=[]string{}}
 scopes:=[]string{"openid"}; if !read {scopes=append(scopes,"commander:control")}
 schemes:=[]map[string]any{{"type":"oauth2","scopes":scopes}}
 return map[string]any{"name":name,"description":description,"inputSchema":map[string]any{"type":"object","properties":props,"required":required,"additionalProperties":false},"securitySchemes":schemes,"_meta":map[string]any{"securitySchemes":schemes},"annotations":map[string]any{"readOnlyHint":read,"destructiveHint":!read,"openWorldHint":false}}
}
func cloudTools(control bool) []map[string]any {
 tools:=[]map[string]any{
 cloudTool("device_status","List only your explicitly linked devices",map[string]any{},nil,true),
 cloudTool("recent_requests","Read your recent cloud requests",map[string]any{},nil,true),
 cloudTool("request_result","Read the status of your cloud request",map[string]any{"request_id":map[string]string{"type":"string"}},[]string{"request_id"},true),
 }
 if control {tools=append(tools,cloudTool("desktop_action","Mute sound on an authorized online macOS computer; requires local execution permission",map[string]any{"device_id":map[string]string{"type":"string"},"action":map[string]any{"type":"string","enum":[]string{"mute"}}},[]string{"device_id","action"},false))}
 if control {tools=append(tools,mobileToolDefinitions()...);tools=append(tools,computerToolDefinition(),browserToolDefinition(false))}
 if control && cloudAdvancedControlEnabled(){tools=append(tools,advancedToolDefinitions()...)}
 if control {tools=append(tools,cloudTool("android_tasker_run","Request a locally approved Tasker profile on your Android device; requires confirmation on the phone",map[string]any{"device_id":map[string]string{"type":"string"},"task":map[string]string{"type":"string"}},[]string{"device_id","task"},false))}
 if control {tools=append(tools,cloudTool("android_action","Request an approved Android battery or media-volume action, with local confirmation",map[string]any{"device_id":map[string]string{"type":"string"},"action":map[string]any{"type":"string","enum":[]string{"battery_status","media_volume_up","media_volume_down","media_mute","media_unmute"}}},[]string{"device_id","action"},false))}
 return tools
}
func cloudText(v any) map[string]any { b,_:=json.Marshal(v);return map[string]any{"content":[]map[string]string{{"type":"text","text":string(b)}}} }
func cloudError(msg string) map[string]any {r:=cloudText(map[string]string{"error":msg});r["isError"]=true;return r}
func cloudOnline(d *Device) bool {return !d.LastSeen.IsZero() && time.Since(d.LastSeen)<45*time.Second}
func cloudJobStatus(j *Job) map[string]any {
 status:=j.Status
 if status=="queued" && !j.CloudAdvancedExpires.IsZero() && !time.Now().Before(j.CloudAdvancedExpires){status="expired"}
 if status=="queued" && (time.Since(j.Created)>=time.Hour || ((isAndroidOperation(j.Operation)||j.Operation=="mobile_action"||j.Operation=="pilot"||j.Operation=="desktop_control"||j.Operation=="browser_action")&&time.Since(j.Created)>=2*time.Minute)) { status="expired" }
 if status=="running" && time.Since(j.Started)>time.Duration(j.Timeout+60)*time.Second { status="unknown" }
 out:=map[string]any{"request_id":j.ID,"device_id":j.DeviceID,"status":status,"created":j.Created}
 if j.Result!=nil {out["exit_code"]=j.Result.ExitCode;if j.Operation=="mobile_action"||j.Operation=="pilot"||j.Operation=="desktop_control"||j.Operation=="browser_action"{out["detail"]=j.Result.Stdout;out["error"]=j.Result.Error} else if j.Operation=="android_tasker" {out["tasker_handoff"]=status=="completed"||j.Result.Stdout=="Tasker reported failure";out["tasker_reported_status"]="unknown";if j.Result.Stdout=="Tasker reported success"{out["tasker_reported_status"]="success"}else if j.Result.Stdout=="Tasker reported failure"{out["tasker_reported_status"]="failed"};out["task_completion_verified"]=false} else if j.Operation=="android_action" {out["result"]=j.Result.Stdout;out["action_verified"]=status=="completed"} else {out["mute_verified"]=status=="completed" && strings.TrimSpace(j.Result.Stdout)=="true"}}
 return out
}
// Advanced job status can include control results. Apply the same independent
// capability and current ownership checks to the generic history endpoints.
// The device may be offline: its history stays readable.
func advancedStatusAllowed(d *Device, j *Job, c cloudClaims) bool {
 if j.CloudAdvancedScope=="" && advancedJobCapability(j.Operation)=="" {return true}
 if !cloudAdvancedControlEnabled() || d==nil || d.Owner!=c.Subject || j.Owner!=c.Subject || j.CloudSubject!=c.Subject || !hasCloudScope(c.Scope,j.CloudAdvancedScope){return false}
 if j.Operation=="desktop_control" {
  var command ComputerCommand
  if json.Unmarshal([]byte(j.Path),&command)!=nil || command.DeviceID!=d.ID || validateComputerCommand(&command)!=nil {return false}
  return j.CloudAdvancedScope==advancedComputerCapability(command.Action.Kind).scope() && advancedComputerGranted(d,c.Subject,c.Scope,command.Action.Kind,true)
 }
 return j.CloudAdvancedScope==advancedJobCapability(j.Operation).scope() && advancedDeviceGranted(d,c.Subject,c.Scope,j.Operation,true)
}
func (g *Gateway) cloudCall(c cloudClaims, grant cloudGrant, name string, args json.RawMessage) map[string]any {
 if advancedJobCapability(name)!=""{return g.enqueueAdvancedJob(c,grant,name,args)}
 if name=="advanced_result"{return g.readAdvancedResult(c,grant,args)}
 if name=="browser_action"{if !grant.AllowBrowser||!hasCloudScope(c.Scope,"commander:control"){return cloudError("explicit browser grant required")}; var p BrowserCommand;if decodeBrowser(args,&p)!=nil||!grant.permits(p.DeviceID){return cloudError("invalid or unauthorized browser request")};return g.submitBrowser(c.Subject,p)}
 if name=="computer_action"{return g.cloudComputerCommand(c,grant,args)}
 if name=="mobile_action"||name=="desktop_input"{return g.cloudDeviceCommand(c,grant,name,args)}
 var a map[string]string
 if len(args)==0 {args=[]byte("{}")}
 if json.Unmarshal(args,&a)!=nil || a==nil {return cloudError("invalid arguments")}
 control:=grant.AllowMute && hasCloudScope(c.Scope,"commander:control")
 g.mu.Lock();defer g.mu.Unlock()
 switch name {
 case "device_status":
  if len(a)!=0 {return cloudError("unexpected arguments")}
  out:=[]map[string]any{}
  for _,d:=range g.state.Devices {
   if !grant.permits(d.ID) {continue}
   actions:=[]string{}
   if grant.AllowAndroid && hasCloudScope(c.Scope,"commander:control") && d.Owner==c.Subject && d.OS=="android" && cloudOnline(d)  {for _,op:=range []string{"android_tasker","android_action"}{if slices.Contains(d.DesktopActions,op){actions=append(actions,op)}}; out=append(out,map[string]any{"id":d.ID,"name":d.Name,"os":d.OS,"online":true,"available_actions":actions,"approved_tasks":d.DesktopApps});continue}
   if control && d.OS=="darwin" && d.ExecEnabled && cloudOnline(d) {actions=append(actions,"mute")}
   if grant.AllowDeviceCommands && hasCloudScope(c.Scope,"commander:control") && d.Owner==c.Subject && cloudOnline(d) { for _,a:=range deviceCommands[d.OS]{if commandAllowed(d,DeviceCommand{DeviceID:d.ID,Action:a}){actions=append(actions,a)}};for _,v:=range d.DesktopActions{if strings.HasPrefix(v,"control:"){actions=append(actions,strings.TrimPrefix(v,"control:"))}};if d.OS=="darwin"&&d.PilotEnabled{actions=append(actions,"set_mute","open_url");if d.PilotInputEnabled{actions=append(actions,"mouse_click","keyboard_text")}} }
   if grant.AllowBrowser && hasCloudScope(c.Scope,"commander:control") && d.Owner==c.Subject && cloudOnline(d) && browserAdvertised(d){actions=append(actions,"browser_action")}
   out=append(out,map[string]any{"id":d.ID,"name":d.Name,"os":d.OS,"online":cloudOnline(d),"available_actions":actions})
  }
  return cloudText(out)
 case "recent_requests":
  if len(a)!=0 {return cloudError("unexpected arguments")}
  jobs:=[]*Job{}
  for _,j:=range g.state.Jobs {if j.CloudSubject==c.Subject && grant.permits(j.DeviceID) && g.state.Devices[j.DeviceID]!=nil && advancedStatusAllowed(g.state.Devices[j.DeviceID],j,c) {if j.Operation==browserOperation&&(!grant.AllowBrowser||!hasCloudScope(c.Scope,"commander:control")||g.state.Devices[j.DeviceID].Owner!=c.Subject){continue};jobs=append(jobs,j)}}
  sort.Slice(jobs,func(i,k int)bool{return jobs[i].Created.After(jobs[k].Created)})
  if len(jobs)>20 {jobs=jobs[:20]}
  out:=[]map[string]any{};for _,j:=range jobs {out=append(out,cloudJobStatus(j))};return cloudText(out)
 case "request_result":
  j:=g.state.Jobs[a["request_id"]]
  if len(a)!=1 || j==nil || j.CloudSubject!=c.Subject || !grant.permits(j.DeviceID) || g.state.Devices[j.DeviceID]==nil || !advancedStatusAllowed(g.state.Devices[j.DeviceID],j,c) {return cloudError("request not found")}
  if j.Operation==browserOperation&&(!grant.AllowBrowser||!hasCloudScope(c.Scope,"commander:control")||g.state.Devices[j.DeviceID].Owner!=c.Subject){return cloudError("browser request not found")}
  out:=cloudJobStatus(j);g.mobileAttachmentLink(j,out);return g.withMobileSnapshot(j,cloudText(out))
 case "android_tasker_run":
  d:=g.state.Devices[a["device_id"]]
  if !grant.AllowAndroid || !hasCloudScope(c.Scope,"commander:control") || len(a)!=2 || d==nil || d.Owner!=c.Subject || !grant.permits(d.ID) || d.OS!="android" || !cloudOnline(d) || !slices.Contains(d.DesktopActions,"android_tasker") || !validAndroidTask(a["task"]) || !slices.Contains(d.DesktopApps,a["task"]) {return cloudError("Android task unavailable or unauthorized")}
  return g.queueAndroidCloud(c,d,"android_tasker",a["task"])
 case "android_action":
  d:=g.state.Devices[a["device_id"]]
  if !grant.AllowAndroid || !hasCloudScope(c.Scope,"commander:control") || len(a)!=2 || d==nil || d.Owner!=c.Subject || !grant.permits(d.ID) || d.OS!="android" || !cloudOnline(d) || !slices.Contains(d.DesktopActions,"android_action") || !validAndroidAction(a["action"]) || !slices.Contains(d.DesktopApps,a["action"]) {return cloudError("Android action unavailable or unauthorized")}
  return g.queueAndroidCloud(c,d,"android_action",a["action"])
 case "desktop_action":
  d:=g.state.Devices[a["device_id"]]
  if !control || len(a)!=2 || a["action"]!="mute" || d==nil || !grant.permits(a["device_id"]) || d.OS!="darwin" || !d.ExecEnabled || !cloudOnline(d) {return cloudError("action unavailable or unauthorized")}
  if len(g.state.Jobs)>=10000 {return cloudError("job history full")}
  pending:=0
  for _,j:=range g.state.Jobs {if j.DeviceID==d.ID && j.Status=="queued" && time.Since(j.Created)<time.Hour {pending++}}
  if pending>=50 {return cloudError("device queue full")}
  // Fixed, auditable action, not a user-supplied command. The agent still enforces its own executable allowlist.
  j:=&Job{ID:token()[:24],DeviceID:d.ID,CloudSubject:c.Subject,Operation:"exec",Argv:[]string{"/usr/bin/osascript","-e","set volume output muted true","-e","output muted of (get volume settings)"},Timeout:15,Status:"queued",Created:time.Now().UTC()}
  g.state.Jobs[j.ID]=j
  if g.save()!=nil {delete(g.state.Jobs,j.ID);return cloudError("could not persist request")}
  if g.notify!=nil {g.signal()}
  return cloudText(cloudJobStatus(j))
 default:return cloudError("unknown tool")
 }
}
func (g *Gateway) cloudMCP(w http.ResponseWriter,r *http.Request) {
 // Browser origins are not accepted by this server-to-server endpoint.
 if r.Header.Get("Origin")!="" {fail(w,403,"browser origins not supported");return}
 var req rpcRequest
 if !decode(w,r,&req) {return}
 if req.JSONRPC!="2.0" {fail(w,400,"invalid JSON-RPC");return}
 // Public discovery exposes schemas only; every invocation still requires OAuth.
 var c cloudClaims
 var grant cloudGrant
 if bearer(r)!="" || req.Method=="tools/call" {
  var e error
  c,grant,e=cloudAuthenticate(r)
  if e!=nil {cloudChallenge(w);return}
 }
 if len(req.ID)==0 || string(req.ID)=="null" {w.WriteHeader(202);return}
 resp:=map[string]any{"jsonrpc":"2.0","id":req.ID}
 switch req.Method {
 case "initialize":
  var p struct { ProtocolVersion string `json:"protocolVersion"` }
  _=json.Unmarshal(req.Params,&p)
  switch p.ProtocolVersion {
  case "2025-03-26","2025-06-18","2025-11-25":
  default:p.ProtocolVersion="2025-06-18"
  }
  resp["result"]=map[string]any{"protocolVersion":p.ProtocolVersion,"capabilities":map[string]any{"tools":map[string]any{}},"serverInfo":map[string]string{"name":"nabu-commander-cloud","version":version}}
 case "ping":resp["result"]=map[string]any{}
 case "tools/list":resp["result"]=map[string]any{"tools":cloudTools(true)}
 case "tools/call":
  var p struct{Name string `json:"name"`;Arguments json.RawMessage `json:"arguments"`}
  if json.Unmarshal(req.Params,&p)!=nil {resp["error"]=map[string]any{"code":-32602,"message":"invalid tool parameters"}} else {resp["result"]=g.cloudCall(c,grant,p.Name,p.Arguments)}
 default:resp["error"]=map[string]any{"code":-32601,"message":"method not found"}
 }
 write(w,200,resp)
}
