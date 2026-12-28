package main

import (
 "bufio"
 "bytes"
 "context"
 "crypto/sha256"
 "encoding/base64"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "image/jpeg"
 "io"
 "net/url"
 "net"
 "os"
 "os/exec"
 "path/filepath"
 "regexp"
 "runtime"
 "slices"
 "strings"
 "sync"
 "time"
)

const browserOperation = "browser_action"
var browserActions = []string{"tabs","new_tab","navigate","close_tab","snapshot","click","fill","screenshot","console","network","performance","qa","lighthouse","webmcp","stop","live","click_at","mobile","desktop","expect_text","scenario","press_key"}
var browserHostPattern=regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
var browserUID=regexp.MustCompile("^[A-Za-z0-9_:-]{1,128}$")

type BrowserCommand struct {
 DeviceID string `json:"device_id"`
 Action string `json:"action"`
 PageID int `json:"page_id,omitempty"`
 URL string `json:"url,omitempty"`
 UID string `json:"uid,omitempty"`
 Locator *BrowserLocator `json:"locator,omitempty"`
 Key string `json:"key,omitempty"`
 Text string `json:"text,omitempty"`
 X *int `json:"x,omitempty"`
 Y *int `json:"y,omitempty"`
 Steps []BrowserStep `json:"steps,omitempty"`
}
func decodeBrowser(raw []byte,p *BrowserCommand)error{
 if len(raw)>16384{return errors.New("browser request too large")}
 d:=json.NewDecoder(bytes.NewReader(raw));d.DisallowUnknownFields()
 if e:=d.Decode(p);e!=nil{return e};if d.Decode(new(any))!=io.EOF{return errors.New("trailing JSON")}
 return validateBrowser(*p)
}
func validateBrowser(p BrowserCommand)error{
 if p.DeviceID==""||len(p.DeviceID)>128||!slices.Contains(browserActions,p.Action)||p.PageID<0||p.PageID>1000000{return errors.New("invalid browser action")}
 page:=p.Action!="tabs"&&p.Action!="new_tab"&&p.Action!="stop"
 if page!=(p.PageID>0){return errors.New("invalid page ID")}
 nav:=p.Action=="new_tab"||p.Action=="navigate"
 if nav!=(p.URL!=""){return errors.New("URL required only for navigation")}
 if nav{if _,e:=browserURL(p.URL);e!=nil{return e}}
 element:=p.Action=="click"||p.Action=="fill"
 if element {
  if (p.UID!="")== (p.Locator!=nil){return errors.New("provide exactly one UID or stable locator")}
  if p.UID!=""&&!browserUID.MatchString(p.UID){return errors.New("invalid element UID")}
  if p.Locator!=nil&&!validBrowserLocator(*p.Locator,p.Action){return errors.New("invalid stable locator")}
 }else if p.UID!=""||p.Locator!=nil{return errors.New("unexpected element target")}
 if p.Action=="press_key"{if !validBrowserKey(p.Key){return errors.New("unsupported browser key")}}else if p.Key!=""{return errors.New("unexpected keyboard key")}
 if p.Action=="fill"||p.Action=="expect_text"{if len(p.Text)>512||strings.ContainsRune(p.Text,0){return errors.New("invalid fill text")}}else if p.Text!=""{return errors.New("unexpected text")}
 if p.Action=="expect_text"&&strings.TrimSpace(p.Text)==""{return errors.New("expected visible text required")}
 if p.Action=="click_at"{if p.X==nil||p.Y==nil||*p.X<0||*p.Y<0||*p.X>4095||*p.Y>4095{return errors.New("invalid viewport coordinates")}}else if p.X!=nil||p.Y!=nil{return errors.New("unexpected coordinates")}
 if p.Action=="scenario"{if e:=validateBrowserSteps(p);e!=nil{return e}}else if len(p.Steps)!=0{return errors.New("unexpected scenario steps")}
 return nil
}
func browserURL(raw string)(*url.URL,error){
 if len(raw)>2048||strings.ContainsAny(raw,"\\\r\n\t\x00"){return nil,errors.New("invalid URL")}
 u,e:=url.Parse(raw);if e!=nil||u.Hostname()==""||u.User!=nil||(u.Scheme!="https"&&u.Scheme!="http"){return nil,errors.New("HTTP(S) URL without credentials required")}
 return u,nil
}
// Only exact DNS host names; no wildcards, IP literals or local names.
func browserPatterns(hosts []string)([]string,error){
 if len(hosts)==0||len(hosts)>64{return nil,errors.New("configure 1–64 browser hosts")}
 var patterns []string
 for _,h:=range hosts{
  h=strings.ToLower(strings.TrimSpace(h))
  if len(h)>253||!browserHostPattern.MatchString(h)||net.ParseIP(h)!=nil||strings.HasSuffix(h,".local")||strings.HasSuffix(h,".localhost")||strings.HasSuffix(h,".internal")||strings.HasSuffix(h,".test"){return nil,errors.New("invalid public browser host")}
  patterns=append(patterns,"https://"+h+"/*","http://"+h+"/*")
 }
 return patterns,nil
}
func browserHostAllowed(cfg Config,raw string)bool{
 u,e:=browserURL(raw);if e!=nil||u.Port()!=""&&(u.Scheme=="https"&&u.Port()!="443"||u.Scheme=="http"&&u.Port()!="80"){return false}
 if _,e:=browserPatterns(cfg.BrowserAllowedHosts);e!=nil{return false}
 for _,host:=range cfg.BrowserAllowedHosts{if strings.EqualFold(u.Hostname(),strings.TrimSpace(host)){return true}}
 return false
}
// Only the local process environment can select an alternate Chrome build.
// An empty value preserves the MCP package's platform-specific default.
func browserExecutable() (string, error) {
	path := os.Getenv("NABU_BROWSER_CHROME_BIN")
	if path == "" {
		return "", nil
	}
	if filepath.IsAbs(path) {
		if resolved, err := exec.LookPath(path); err == nil {
			if info, err := os.Stat(resolved); err == nil && info.Mode().IsRegular() {
				return resolved, nil
			}
		}
	}
	return "", errors.New("NABU_BROWSER_CHROME_BIN must name an absolute, executable browser file")
}

func browserCapabilities(cfg Config)[]string{
 if !cfg.AllowBrowser||!slices.Contains([]string{"linux","darwin","windows"},runtime.GOOS)||!filepath.IsAbs(cfg.BrowserEntry)||len(cfg.BrowserAllowedHosts)==0{return nil}
 if _,e:=browserPatterns(cfg.BrowserAllowedHosts);e!=nil{return nil}
 if st,e:=os.Stat(cfg.BrowserEntry);e!=nil||!st.Mode().IsRegular(){return nil}
 if _,e:=exec.LookPath("node");e!=nil{return nil}
 if _,e:=browserExecutable();e!=nil{return nil}
 if runtime.GOOS=="linux"{if os.Getenv("DISPLAY")==""{return nil};if _,e:=exec.LookPath("zenity");e!=nil{return nil}}
 return []string{"browser:mcp"}
}
func browserAdvertised(d *Device)bool{return d!=nil&&slices.Contains([]string{"linux","darwin","windows"},d.OS)&&slices.Contains(d.DesktopActions,"browser:mcp")}
func browserDispatchAllowed(d *Device,j *Job)bool{
 if j.Operation!=browserOperation{return true}
 var p BrowserCommand
 return browserAdvertised(d)&&time.Since(j.Created)<2*time.Minute&&decodeBrowser([]byte(j.Path),&p)==nil&&p.DeviceID==d.ID&&j.Owner!=""&&j.Owner==d.Owner
}
func (g *Gateway) submitBrowser(owner string,p BrowserCommand)map[string]any{
 if validateBrowser(p)!=nil||owner==""{return cloudError("invalid browser request")}
 g.mu.Lock();defer g.mu.Unlock()
 d:=g.state.Devices[p.DeviceID]
 if !browserAdvertised(d)||d.Owner!=owner||!cloudOnline(d){return cloudError("owned online browser-enabled device required")}
 if len(g.state.Jobs)>=10000{return cloudError("job history full")}
 for _,j:=range g.state.Jobs{if j.DeviceID==d.ID&&j.Operation==browserOperation&&((j.Status=="queued"&&time.Since(j.Created)<2*time.Minute)||(j.Status=="running"&&time.Since(j.Started)<time.Duration(j.Timeout+60)*time.Second)){return cloudError("browser request already active")}}
 b,_:=json.Marshal(p)
 j:=&Job{ID:token()[:24],DeviceID:d.ID,Owner:owner,CloudSubject:owner,Operation:browserOperation,Path:string(b),Timeout:180,Status:"queued",Created:time.Now().UTC()}
 if e:=g.persistScopedCommand(j);e!=nil{return cloudError(e.Error())};return cloudText(cloudJobStatus(j))
}
func browserToolDefinition(public bool)map[string]any{
 t:=cloudTool("browser_action","Queue a locally approved action on an isolated Chrome session. First list tabs or open a tab; use snapshot element UIDs for click/fill. Never send passwords or secrets; browser requests and textual results may be stored in job history. QA collects snapshot, console, network and a Lighthouse snapshot audit. Navigation must match local host policy.",map[string]any{
 "device_id":map[string]string{"type":"string"},"action":map[string]any{"type":"string","enum":browserActions},"page_id":map[string]string{"type":"integer"},"url":map[string]string{"type":"string"},"uid":map[string]string{"type":"string"},"text":map[string]string{"type":"string"},
 "x":map[string]string{"type":"integer"},"y":map[string]string{"type":"integer"},"locator":browserLocatorSchema(),"key":map[string]any{"type":"string","enum":browserKeys},
 "steps":map[string]any{"type":"array","maxItems":12,"items":map[string]any{"type":"object","additionalProperties":false,"required":[]string{"action"},"properties":map[string]any{"action":map[string]string{"type":"string"},"url":map[string]string{"type":"string"},"uid":map[string]string{"type":"string"},"text":map[string]string{"type":"string"},"locator":browserLocatorSchema(),"key":map[string]any{"type":"string","enum":browserKeys}}}},
 },[]string{"device_id","action"},false)
 if public{browserPublicSchemes(t)}
 return t
}
func browserPublicSchemes(t map[string]any){
 s:=[]map[string]any{{"type":"oauth2","scopes":[]string{"openid","profile"}}};t["securitySchemes"]=s;t["_meta"]=map[string]any{"securitySchemes":s}
}
func publicBrowserResultTool()map[string]any{
 t:=cloudTool("browser_result","Read your own browser request status and result. Screenshot links require the signed-in workspace session and expire after 10 minutes.",map[string]any{"request_id":map[string]string{"type":"string"}},[]string{"request_id"},true);browserPublicSchemes(t);return t
}
func publicBrowserEnabled()bool{return os.Getenv("NABU_PUBLIC_BROWSER_ENABLED")=="true"}
func (g *Gateway) publicBrowserCall(owner string,raw json.RawMessage)(any,bool){
 var call struct{Name string;Arguments json.RawMessage}
 if json.Unmarshal(raw,&call)!=nil||(call.Name!="browser_action"&&call.Name!="browser_result"){return nil,false}
 if !publicBrowserEnabled()||owner==""{return cloudError("browser module disabled"),true}
 if call.Name=="browser_action"{var p BrowserCommand;if decodeBrowser(call.Arguments,&p)!=nil{return cloudError("invalid browser arguments"),true};return g.submitBrowser(owner,p),true}
 var p map[string]string
 if json.Unmarshal(call.Arguments,&p)!=nil||len(p)!=1||p["request_id"]==""{return cloudError("invalid request ID"),true}
 g.mu.Lock();defer g.mu.Unlock()
 j:=g.state.Jobs[p["request_id"]]
 if j==nil||j.Owner!=owner||j.Operation!=browserOperation||g.state.Devices[j.DeviceID]==nil||g.state.Devices[j.DeviceID].Owner!=owner{return cloudError("request not found"),true}
 out:=cloudJobStatus(j);g.mobileAttachmentLink(j,out);return cloudText(out),true
}

type browserRPC struct{ cmd *exec.Cmd; in io.WriteCloser; replies chan []byte; done chan struct{}; closeOnce sync.Once; dir string; id int; key string }
var browserMu sync.Mutex
var browserSession *browserRPC
var browserIdle *time.Timer
var browserGeneration uint64
const browserIdleTTL=5*time.Minute
func touchBrowser(){
 browserGeneration++;gen:=browserGeneration;if browserIdle!=nil{browserIdle.Stop()}
 browserIdle=time.AfterFunc(browserIdleTTL,func(){browserMu.Lock();defer browserMu.Unlock();if gen==browserGeneration&&browserSession!=nil{browserSession.close();browserSession=nil}})
}
func (s *browserRPC) close(){
 s.closeOnce.Do(func(){close(s.done);_ = s.in.Close();if s.cmd.Process!=nil{_ = s.cmd.Process.Kill()};_ = s.cmd.Wait();_ = os.RemoveAll(s.dir)})
}
func closeBrowser(){browserMu.Lock();defer browserMu.Unlock();browserGeneration++;if browserIdle!=nil{browserIdle.Stop()};if browserSession!=nil{browserSession.close();browserSession=nil}}
// Browser selection is a local installation setting. Never build a command
// string from the path or accept browser flags from a submitted job.
func browserCommand(node, entry, config, dir, chrome string) *exec.Cmd {
	cmd := exec.Command(node, entry, "--config="+config, "--headless", "--isolated",
		"--no-usage-statistics", "--no-performance-crux", "--page-id-routing",
		"--experimentalVision=true", "--viewport=1280x720", "--workspace="+dir)
	if chrome != "" {
		cmd.Args = append(cmd.Args, "--executablePath="+chrome)
	}
	cmd.Dir = dir
	cmd.Stderr = io.Discard
	return cmd
}

func startBrowser(ctx context.Context,cfg Config)(*browserRPC,error){
 chrome,e:=browserExecutable();if e!=nil{return nil,e}
 dir,e:=os.MkdirTemp("","nabu-browser-");if e!=nil{return nil,e}
 cleanup:=true;defer func(){if cleanup{_ = os.RemoveAll(dir)}}()
 patterns,e:=browserPatterns(cfg.BrowserAllowedHosts);if e!=nil{return nil,e}
 resolved,e:=browserResolveHosts(ctx,cfg.BrowserAllowedHosts);if e!=nil{return nil,e}
 rules,e:=browserPinnedRules(resolved);if e!=nil{return nil,e}
 config:=filepath.Join(dir,"config.json")
 settings,_:=json.Marshal(map[string]any{"allowedUrlPattern":patterns,"categoryExperimentalWebmcp":true,"chromeArg":[]string{"--enable-features=WebMCP","--disable-quic","--disable-background-networking","--host-resolver-rules="+rules,"--force-webrtc-ip-handling-policy=disable_non_proxied_udp"}})
 if e=os.WriteFile(config,settings,0600);e!=nil{return nil,e}
 node,e:=exec.LookPath("node");if e!=nil{return nil,e}
 cmd:=browserCommand(node,cfg.BrowserEntry,config,dir,chrome)
 in,e:=cmd.StdinPipe();if e!=nil{return nil,e};out,e:=cmd.StdoutPipe();if e!=nil{_ = in.Close();return nil,e}
 if e=cmd.Start();e!=nil{_ = in.Close();return nil,e}
 s:=&browserRPC{cmd:cmd,in:in,replies:make(chan []byte,8),done:make(chan struct{}),dir:dir,key:cfg.DeviceID+"\x00"+cfg.BrowserEntry}
 cleanup=false
 go func(){defer close(s.replies);scan:=bufio.NewScanner(out);scan.Buffer(make([]byte,65536),4*1024*1024);for scan.Scan(){b:=append([]byte(nil),scan.Bytes()...);select{case s.replies<-b:case <-s.done:return}}}()
 if _,e=s.call(ctx,"initialize",map[string]any{"protocolVersion":"2025-03-26","capabilities":map[string]any{},"clientInfo":map[string]string{"name":"nabu-browser","version":"0.1.0"}});e!=nil{s.close();return nil,e}
 if e=json.NewEncoder(in).Encode(map[string]any{"jsonrpc":"2.0","method":"notifications/initialized"});e!=nil{s.close();return nil,e}
 return s,nil
}
func(s *browserRPC)call(ctx context.Context,method string,p any)(json.RawMessage,error){
 s.id++;id:=s.id
 msg:=map[string]any{"jsonrpc":"2.0","id":id,"method":method,"params":p}
 written:=make(chan error,1);go func(){written<-json.NewEncoder(s.in).Encode(msg)}()
 select{case e:=<-written:if e!=nil{return nil,e};case <-ctx.Done():return nil,ctx.Err()}
 for{select{
 case <-ctx.Done():return nil,ctx.Err()
 case b,ok:=<-s.replies:
  if !ok{return nil,errors.New("Chrome MCP disconnected")}
  var r struct{ID int;Result json.RawMessage;Error json.RawMessage}
  if json.Unmarshal(b,&r)!=nil||r.ID!=id{continue}
  if len(r.Error)>0&&string(r.Error)!="null"{return nil,errors.New("Chrome MCP rejected request")}
  if len(r.Result)==0{return nil,errors.New("missing Chrome MCP result")}
  return r.Result,nil
 }}
}
type browserContent struct{Type string;Text string;Data string;MimeType string}
func(s *browserRPC)tool(ctx context.Context,name string,args map[string]any)([]browserContent,error){
 raw,e:=s.call(ctx,"tools/call",map[string]any{"name":name,"arguments":args});if e!=nil{return nil,e}
 var r struct{IsError bool;Content []browserContent}
 if json.Unmarshal(raw,&r)!=nil||r.Content==nil{return nil,errors.New("Chrome MCP tool failed: "+name)}
 if r.IsError{return nil,browserToolError(name,r.Content)}
 return r.Content,nil
}
// Retain useful network failure codes without copying URLs, private profile
// paths, or arbitrary browser text to the gateway's job history.
func browserToolError(name string, content []browserContent) error {
	for _, part := range content {
		for _, code := range []string{"ERR_PROXY_CONNECTION_FAILED", "ERR_TUNNEL_CONNECTION_FAILED", "ERR_NAME_NOT_RESOLVED", "ERR_CERT_AUTHORITY_INVALID"} {
			if strings.Contains(part.Text, "net::"+code) {
				return fmt.Errorf("Chrome MCP tool failed: %s (%s)", name, code)
			}
		}
	}
	return errors.New("Chrome MCP tool failed: " + name)
}

func browserToolArgs(p BrowserCommand)(string,map[string]any){
 a:=map[string]any{};if p.PageID>0{a["pageId"]=p.PageID}
 switch p.Action{
 case "tabs":return "list_pages",a
 case "new_tab":a["url"]=p.URL;return "new_page",a
 case "navigate":a["url"]=p.URL;return "navigate_page",a
 case "close_tab":return "close_page",a
 case "snapshot":return "take_snapshot",a
 case "click":a["uid"]=p.UID;return "click",a
 case "fill":a["uid"]=p.UID;a["value"]=p.Text;return "fill",a
 case "screenshot":a["format"]="jpeg";a["quality"]=60;return "take_screenshot",a
 case "console":a["pageSize"]=30;return "list_console_messages",a
 case "network":a["pageSize"]=30;return "list_network_requests",a
 case "click_at":a["x"]=p.X;a["y"]=p.Y;return "click_at",a
 case "press_key":a["key"]=p.Key;return "press_key",a
 case "mobile":a["viewport"]="390x844x2,mobile,touch";return "emulate",a
 case "desktop":a["viewport"]="1280x720x1";return "emulate",a
 case "expect_text":a["text"]=[]string{p.Text};a["visible"]=true;a["timeout"]=5000;return "wait_for",a
 case "webmcp":return "list_webmcp_tools",a
 case "lighthouse":a["mode"]="snapshot";return "lighthouse_audit",a
 case "performance":a["reload"]=true;a["autoStop"]=true;return "performance_start_trace",a
 };return "",a
}
func browserText(c []browserContent)string{
 var l limited;for _,v:=range c{if v.Type=="text"{_,_=l.Write([]byte(v.Text+"\n"))}}
 return l.b.String()
}
func validBrowserJPEG(data []byte)bool{
 if len(data)==0||len(data)>mobileShareLimit{return false}
 c,e:=jpeg.DecodeConfig(bytes.NewReader(data));return e==nil&&c.Width>0&&c.Height>0&&c.Width<=4096&&c.Height<=4096
}
func browserScreenshot(c []browserContent)(Result,error){
 for _,v:=range c{if v.Type!="image"||v.MimeType!="image/jpeg"{continue};if len(v.Data)>base64.StdEncoding.EncodedLen(mobileShareLimit){return Result{},errors.New("screenshot exceeds 512 KiB")};b,e:=base64.StdEncoding.DecodeString(v.Data);if e!=nil||!validBrowserJPEG(b){return Result{},errors.New("invalid screenshot")};h:=sha256.Sum256(b);meta,_:=json.Marshal(map[string]any{"name":"browser.jpg","size_bytes":len(b)});return Result{Stdout:string(meta),Data:v.Data,SHA256:hex.EncodeToString(h[:])},nil}
 return Result{},errors.New("Chrome did not return a JPEG screenshot")
}
func executeBrowser(ctx context.Context,j *Job,cfg Config)Result{
 deny:=func(s string)Result{return Result{ExitCode:1,Error:s}}
 var p BrowserCommand
 if decodeBrowser([]byte(j.Path),&p)!=nil||j.DeviceID!=cfg.DeviceID||p.DeviceID!=cfg.DeviceID||j.Owner==""||time.Since(j.Created)>=2*time.Minute||len(browserCapabilities(cfg))==0{return deny("invalid, expired or disabled browser action")}
 if p.URL!=""&&!browserHostAllowed(cfg,p.URL){return deny("navigation host not locally allowlisted")}
 for _,step:=range p.Steps{if step.URL!=""&&!browserHostAllowed(cfg,step.URL){return deny("scenario navigation host not locally allowlisted")}}
 if p.Action=="live"&&ctx.Value(browserFrameSenderKey{})==nil{return deny("live viewer transport unavailable")}
 raw,_:=json.Marshal(p);approval,cancel:=context.WithTimeout(ctx,30*time.Second);e:=approveLocalMessage(approval,"Nabu Browser Commander — isolated Chrome request (live = max 20 seconds of shared frames):\n"+string(raw));cancel();if e!=nil{return deny("local approval denied or unavailable")}
 ctx,cancel=context.WithTimeout(ctx,140*time.Second);defer cancel()
 browserMu.Lock();defer browserMu.Unlock()
 if p.Action=="stop"{browserGeneration++;if browserIdle!=nil{browserIdle.Stop()};if browserSession!=nil{browserSession.close();browserSession=nil};return Result{Stdout:"browser session closed"}}
 key:=cfg.DeviceID+"\x00"+cfg.BrowserEntry+"\x00"+j.Owner+"\x00"+strings.Join(cfg.BrowserAllowedHosts,",")
 if browserSession!=nil&&browserSession.key!=key{browserSession.close();browserSession=nil}
 if e=browserCheckDNS(ctx,cfg.BrowserAllowedHosts);e!=nil{if browserSession!=nil{browserSession.close();browserSession=nil};return deny(e.Error())}
 if browserSession==nil{browserSession,e=startBrowser(ctx,cfg);if e!=nil{return deny("could not start Chrome MCP: "+e.Error())}}
 s:=browserSession;s.key=key;touchBrowser();defer touchBrowser()
 fail:=func(e error)Result{s.close();browserSession=nil;return deny(e.Error())}
 if p.Action=="live"{r,e:=runBrowserLive(ctx,j,s,p);if e!=nil{return fail(e)};return r}
 if p.Action=="scenario"{r,e:=runBrowserScenario(ctx,s,cfg,p);if e!=nil{return fail(e)};if r.ExitCode!=0{s.close();browserSession=nil};return r}
 if p.Action=="qa"{
  var out limited
  for _,v:=range []string{"snapshot","console","network"}{q:=p;q.Action=v;n,a:=browserToolArgs(q);c,e:=s.tool(ctx,n,a);if e!=nil{return fail(e)};fmt.Fprintf(&out,"%s:\n%s\n",v,browserText(c))}
  c,e:=s.tool(ctx,"lighthouse_audit",map[string]any{"pageId":p.PageID,"mode":"snapshot"});if e!=nil{return fail(e)};fmt.Fprintf(&out,"lighthouse:\n%s",browserText(c));return Result{Stdout:out.b.String(),Truncated:out.truncated}
 }
 c,e:=runBrowserTypedTool(ctx,s,p);if e!=nil{return fail(e)}
 if p.Action=="screenshot"{r,e:=browserScreenshot(c);if e!=nil{return deny(e.Error())};return r}
 var out limited;for _,v:=range c{if v.Type=="text"{fmt.Fprintln(&out,v.Text)}};return Result{Stdout:out.b.String(),Truncated:out.truncated}
}
