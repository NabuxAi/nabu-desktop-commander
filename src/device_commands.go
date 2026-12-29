package main

import (
 "encoding/json"
 "errors"
 "net/http"
 "net/url"
 "slices"
 "strconv"
 "strings"
 "time"
)

// DeviceCommand is deliberately not a shell or a general-purpose script.
// The endpoint requires both an account grant and an advertised local capability.
type DeviceCommand struct {
 DeviceID string `json:"device_id"`
 Action string `json:"action"`
 Target string `json:"target,omitempty"`
}
var deviceCommands = map[string][]string{
 "android": {"status","open_url","open_app","volume","notification","tasker_run","tap","swipe","type","apps","speak","file_info","file_share","screen_snapshot"},
 "ios": {"status","open_url","shortcut_run","speak","file_info","file_share"},
}
func commandAllowed(d *Device,c DeviceCommand) bool {
 return d!=nil && cloudOnline(d) && slices.Contains(deviceCommands[d.OS],c.Action) && slices.Contains(d.DesktopActions,"mobile:"+c.Action)
}
func validateDeviceCommand(c DeviceCommand) error {
 if c.DeviceID==""||len(c.DeviceID)>128||len(c.Target)>1024||strings.ContainsRune(c.Target,0){return errors.New("invalid device or target")}
 switch c.Action{
 case "status","apps","file_info","file_share","screen_snapshot":if c.Target!=""{return errors.New("target must be empty")}
 case "open_url":
  u,e:=url.Parse(c.Target);if e!=nil||u.Hostname()==""||u.User!=nil||(u.Scheme!="https"&&u.Scheme!="http"){return errors.New("HTTP(S) URL required")}
 case "volume":
  n,e:=strconv.Atoi(c.Target);if e!=nil||n<0||n>100{return errors.New("volume must be 0–100")}
 case "open_app","tasker_run","shortcut_run","notification","speak":
  if strings.TrimSpace(c.Target)==""{return errors.New("target required")}
 case "type":
  app,data,ok:=strings.Cut(c.Target,"|");if !ok||app==""||strings.TrimSpace(data)==""||len(data)>512{return errors.New("type requires allowlisted package|text")}
 case "tap","swipe":
  app,data,ok:=strings.Cut(c.Target,"|");if !ok||app==""{return errors.New("gesture requires allowlisted package|coordinates")}
  coords:=strings.Split(data,",");want:=2;if c.Action=="swipe"{want=4};if len(coords)!=want{return errors.New("coordinates must be comma-separated, normalized 0–1000")}
  for _,v:=range coords{n,e:=strconv.Atoi(strings.TrimSpace(v));if e!=nil||n<0||n>1000{return errors.New("coordinate outside 0–1000")}}
 default:return errors.New("unsupported action")
 }
 return nil
}
// Caller holds g.mu. Mobile requests expire quickly and cannot be dispatched to
// another account or to a desktop agent by mistake.
// New scoped commands share the free monthly counter. Paid-plan extensions
// require the existing payment status integration, rather than bypassing limits.
func (g *Gateway) persistScopedCommand(j *Job)error{
 u:=g.usageFor(j.Owner,time.Now())
 if u.Used>=freeMonthlyRequests{return errors.New("monthly request quota reached")}
 if g.state.MonthlyUsage==nil{g.state.MonthlyUsage=map[string]monthlyUsage{}}
 old,had:=g.state.MonthlyUsage[j.Owner]
 u.Used++;g.state.MonthlyUsage[j.Owner]=u;g.state.Jobs[j.ID]=j
 if e:=g.save();e!=nil{delete(g.state.Jobs,j.ID);if had{g.state.MonthlyUsage[j.Owner]=old}else{delete(g.state.MonthlyUsage,j.Owner)};return errors.New("could not persist request")}
 if g.notify!=nil{g.signal()}
 return nil
}
func (g *Gateway) enqueueDeviceCommand(subject string,c DeviceCommand)(*Job,error){
 if e:=validateDeviceCommand(c);e!=nil{return nil,e}
 d:=g.state.Devices[c.DeviceID]
 if d==nil||subject==""||d.Owner!=subject||!commandAllowed(d,c){return nil,errors.New("device unavailable or action not locally enabled")}
 if len(g.state.Jobs)>=10000{return nil,errors.New("job history full")}
 for _,j:=range g.state.Jobs{if j.DeviceID==d.ID&&j.Operation=="mobile_action"&&((j.Status=="running"&&time.Since(j.Started)<3*time.Minute)||(j.Status=="queued"&&time.Since(j.Created)<2*time.Minute)){return nil,errors.New("mobile device already has an active request")}}
 b,_:=json.Marshal(c)
 j:=&Job{ID:token()[:24],DeviceID:d.ID,Operation:"mobile_action",Path:string(b),Owner:subject,CloudSubject:subject,Timeout:90,Status:"queued",Created:time.Now().UTC()}
 if e:=g.persistScopedCommand(j);e!=nil{return nil,e}
 return j,nil
}
func mobileDispatchAllowed(d *Device,j *Job)bool{
 // The Android service receives three narrow operations outside the foreground
 // mobile_action channel. Recheck the current heartbeat and account at delivery.
 if isAndroidOperation(j.Operation) {
  return d.OS=="android" && d.ID==j.DeviceID && d.Owner!="" && j.Owner==d.Owner &&
   cloudOnline(d) && time.Since(j.Created)<2*time.Minute && time.Until(j.Created)<=5*time.Second &&
   slices.Contains(d.DesktopActions,j.Operation) && slices.Contains(d.DesktopApps,j.Path) &&
   validateDesktopTarget(j.Operation,j.Path)==nil
 }
 if j.Operation!="mobile_action"{return d.OS!="android"&&d.OS!="ios"}
 var c DeviceCommand
 return time.Since(j.Created)<2*time.Minute&&json.Unmarshal([]byte(j.Path),&c)==nil&&c.DeviceID==d.ID&&j.Owner==d.Owner&&commandAllowed(d,c)
}
func (g *Gateway) workspaceDeviceCommand(w http.ResponseWriter,r *http.Request){
 var c DeviceCommand;if !decode(w,r,&c){return}
 g.mu.Lock();defer g.mu.Unlock()
 j,e:=g.enqueueDeviceCommand(workspaceSubject(r),c);if e!=nil{fail(w,400,e.Error());return}
 write(w,201,cloudJobStatus(j))
}
func mobileToolDefinitions()[]map[string]any{
 pilotActions:=[]string{"mouse_click","keyboard_text","set_mute","open_url"}
 pilotDescription:="Queue one locally approved macOS Pilot action. Requires native input opt-in for click/type. Coordinates are explicit main-display pixels. Actions: mouse_click, keyboard_text, set_mute, open_url."
 if cloudAdvancedControlEnabled(){
  pilotActions=[]string{"open_url"}
  pilotDescription="Open one web page with locally approved macOS Pilot. Input and sound require computer_action with an independent capability grant."
 }
 return []map[string]any{
 cloudTool("mobile_action","Queue a locally approved Android/iOS action. Target is a URL, allowlisted app/task/shortcut, volume 0–100, notification text, or package|normalized coordinates for tap/swipe, or package|text for type. Both platforms support approved speech playback and user-selected file metadata or a temporary file share of up to 512 KiB. File sharing opens the system picker and requires a second local confirmation. iOS also supports status, HTTP(S) URL and an allowlisted Shortcut. Android screen_snapshot requests one system-consented frame with a separate local preview approval; not a live stream. The user must approve on the phone.",map[string]any{"device_id":map[string]string{"type":"string"},"action":map[string]any{"type":"string","enum":[]string{"status","open_url","open_app","volume","notification","tasker_run","tap","swipe","type","apps","shortcut_run","speak","file_info","file_share","screen_snapshot"}},"target":map[string]string{"type":"string"}},[]string{"device_id","action"},false),
 cloudTool("desktop_input",pilotDescription,map[string]any{"device_id":map[string]string{"type":"string"},"step":map[string]any{"type":"object","additionalProperties":false,"required":[]string{"action"},"properties":map[string]any{"action":map[string]any{"type":"string","enum":pilotActions},"x":map[string]string{"type":"integer"},"y":map[string]string{"type":"integer"},"text":map[string]string{"type":"string"},"muted":map[string]string{"type":"boolean"},"url":map[string]string{"type":"string"}}}},[]string{"device_id","step"},false),
 }
}
func (g *Gateway) cloudDeviceCommand(c cloudClaims,grant cloudGrant,name string,args json.RawMessage)map[string]any{
 if !grant.AllowDeviceCommands||!hasCloudScope(c.Scope,"commander:control"){return cloudError("explicit device command grant required")}
 g.mu.Lock();defer g.mu.Unlock()
 if name=="mobile_action"{
  var p DeviceCommand;if pilotDecode(args,&p)!=nil||!grant.permits(p.DeviceID){return cloudError("invalid or unauthorized device")}
  j,e:=g.enqueueDeviceCommand(c.Subject,p);if e!=nil{return cloudError(e.Error())};return cloudText(cloudJobStatus(j))
 }
 var p struct{DeviceID string `json:"device_id"`;Step PilotStep `json:"step"`}
 if pilotDecode(args,&p)!=nil||!grant.permits(p.DeviceID){return cloudError("invalid or unauthorized device")}
 d:=g.state.Devices[p.DeviceID]
 if d==nil||d.Owner!=c.Subject||d.OS!="darwin"||!d.PilotEnabled||!cloudOnline(d){return cloudError("online, owned, opted-in macOS Pilot required")}
 if cloudAdvancedControlEnabled() && p.Step.Action!="open_url" {return cloudError("use computer_action with an independent capability grant")}
 if !slices.Contains([]string{"mouse_click","keyboard_text","set_mute","open_url"},p.Step.Action)||validatePilot([]PilotStep{p.Step},90)!=nil{return cloudError("invalid desktop action")}
 if (p.Step.Action=="mouse_click"||p.Step.Action=="keyboard_text")&&!d.PilotInputEnabled{return cloudError("native input opt-in required")}
 if len(g.state.Jobs)>=10000{return cloudError("job history full")}
 for _,j:=range g.state.Jobs{if j.DeviceID==d.ID&&j.Operation=="pilot"&&(j.Status=="running"||(j.Status=="queued"&&time.Since(j.Created)<2*time.Minute)){return cloudError("Pilot task already active")}}
 j:=&Job{ID:token()[:24],DeviceID:d.ID,Operation:"pilot",PilotSteps:[]PilotStep{p.Step},Owner:c.Subject,CloudSubject:c.Subject,Timeout:90,Status:"queued",Created:time.Now().UTC()}
 if e:=g.persistScopedCommand(j);e!=nil{return cloudError(e.Error())};return cloudText(cloudJobStatus(j))
}

func (g *Gateway) mobileDisconnect(w http.ResponseWriter,r *http.Request){
 g.mu.Lock();defer g.mu.Unlock()
 d:=g.authDevice(r)
 if d==nil||(d.OS!="android"&&d.OS!="ios"){fail(w,401,"mobile authorization required");return}
 d.LastSeen=time.Time{}
 d.DesktopActions=nil
 if g.notify!=nil{g.signal()}
 write(w,200,map[string]string{"status":"offline"})
}
