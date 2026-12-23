package main

import (
 "context"
 "encoding/base64"
 "encoding/json"
 "errors"
 "path"
 "path/filepath"
 "slices"
 "strings"
 "time"
)

// Experimental only. Public mode remains navigation-only. Terminal accepts
// an explicitly configured local alias, never a remote shell string or argv.
type advancedRequest struct {
 DeviceID string `json:"device_id"`
 Target string `json:"target,omitempty"`
}

func advancedJobCapability(op string) CloudAdvancedCapability {
 switch op {
 case "advanced_terminal":return cloudTerminal
 case "advanced_file_list","advanced_file_read":return cloudFiles
 case "advanced_screenshot":return cloudScreenshot
 }
 return ""
}

func advancedTargetValid(op,target string) bool {
 if len(target)>512 || strings.ContainsAny(target,"\x00\r\n") {return false}
 switch op {
 case "advanced_screenshot":return target==""
 case "advanced_terminal":
  return target!="" && len(target)<=64 && !strings.ContainsAny(target,"/\\: ")
 case "advanced_file_read","advanced_file_list":
  if target=="" || strings.ContainsAny(target,"\\:") || strings.HasPrefix(target,"/") {return false}
  for _,part:=range strings.Split(target,"/"){if part==".."||part==""{return false}}
  return path.Clean(target)==target
 }
 return false
}

func advancedDeviceAllowed(d *Device,subject,scopes,op string)bool{
 return d!=nil && advancedDeviceGranted(d,subject,scopes,op,cloudOnline(d))
}

// advancedDeviceGranted takes the online requirement from its caller: new
// work needs a live device, reading a finished request does not.
func advancedDeviceGranted(d *Device,subject,scopes,op string,online bool)bool{
 cap:=advancedJobCapability(op)
 if d==nil || !slices.Contains([]string{"darwin","windows","linux"},d.OS){return false}
 ready:=false
 switch cap {
 case cloudTerminal:ready=d.ExecEnabled
 case cloudFiles:ready=d.FileEnabled
 case cloudScreenshot:ready=slices.Contains(d.CloudAdvancedOptIns,cloudScreenshot)
 }
 return configuredCloudAdvancedGrants().permits(cloudAdvancedAccess{
 Subject:subject,DeviceID:d.ID,DeviceOwner:d.Owner,Scopes:scopes,Online:online,
 LocalOptIn:slices.Contains(d.CloudAdvancedOptIns,cap),AdapterReady:ready,Capability:cap})
}

func advancedJobDispatchAllowed(d *Device,j *Job)bool{
 cap:=advancedJobCapability(j.Operation)
 if cap==""{return true}
 return cloudAdvancedControlEnabled() && j.CloudSubject==j.Owner &&
  j.CloudAdvancedScope==cap.scope() && time.Now().Before(j.CloudAdvancedExpires) &&
  advancedTargetValid(j.Operation,j.Path) && advancedDeviceAllowed(d,j.Owner,j.CloudAdvancedScope,j.Operation)
}

func (g *Gateway) enqueueAdvancedJob(c cloudClaims,grant cloudGrant,op string,args json.RawMessage)map[string]any{
 if !cloudAdvancedControlEnabled(){return cloudError("experimental capability disabled")}
 var a advancedRequest
 if pilotDecode(args,&a)!=nil || !advancedTargetValid(op,a.Target) || !grant.permits(a.DeviceID){return cloudError("invalid or unauthorized request")}
 g.mu.Lock();defer g.mu.Unlock()
 d:=g.state.Devices[a.DeviceID]
 if !advancedDeviceAllowed(d,c.Subject,c.Scope,op){return cloudError("independent device grant required")}
 if !g.makeJobRoom(c.Subject,time.Now()){return cloudError("job history full")}
 for _,j:=range g.state.Jobs{if j.DeviceID==d.ID && advancedJobCapability(j.Operation)!="" && ((j.Status=="queued"&&time.Now().Before(j.CloudAdvancedExpires))||(j.Status=="running"&&time.Since(j.Started)<2*time.Minute)){return cloudError("device has an active advanced request")}}
 expires:=time.Now().Add(90*time.Second)
 if exp:=time.Unix(c.Exp,0);exp.Before(expires){expires=exp}
 if !time.Now().Before(expires){return cloudError("authorization expired")}
 j:=&Job{ID:token()[:24],DeviceID:d.ID,Owner:c.Subject,CloudSubject:c.Subject,Operation:op,Path:a.Target,CloudAdvancedScope:advancedJobCapability(op).scope(),CloudAdvancedExpires:expires,Timeout:60,Created:time.Now().UTC(),Status:"queued"}
 if e:=g.persistScopedCommand(j);e!=nil{return cloudError(e.Error())}
 return cloudText(cloudJobStatus(j))
}

func advancedLocalJobAllowed(cfg Config,j *Job)bool{
 cap:=advancedJobCapability(j.Operation)
 return cap!="" && cfg.DeviceID==j.DeviceID && j.CloudAdvancedScope==cap.scope() &&
 time.Now().Before(j.CloudAdvancedExpires) && advancedTargetValid(j.Operation,j.Path) &&
 slices.Contains(cloudAdvancedLocalOptIns(cfg),cap)
}

func localAdvancedCommand(cfg Config,alias string)([]string,error){
 argv:=cfg.CloudCommandAliases[alias]
 if len(argv)==0 || len(argv)>32 || !filepath.IsAbs(argv[0]) || !slices.Contains(cfg.AllowedExecutables,argv[0]){return nil,errors.New("local command alias unavailable")}
 for _,v:=range argv{if len(v)>4096||strings.ContainsRune(v,0){return nil,errors.New("invalid local command alias")}}
 return slices.Clone(argv),nil
}

func executeAdvancedJob(ctx context.Context,j *Job,cfg Config)Result{
 deny:=func(msg string)Result{return Result{ExitCode:1,Error:msg}}
 if !advancedLocalJobAllowed(cfg,j){return deny("local capability unavailable or expired")}
 ctx,cancel:=context.WithDeadline(ctx,j.CloudAdvancedExpires);defer cancel()
 if j.Operation=="advanced_screenshot"{
  raw,e:=captureCloudScreenshot(ctx,cfg)
  if e!=nil{return deny(e.Error())}
  return Result{ExitCode:0,Data:base64.StdEncoding.EncodeToString(raw)}
 }
 var argv []string
 details:=j.Path
 if j.Operation=="advanced_terminal"{
  var e error
  argv,e=localAdvancedCommand(cfg,j.Path);if e!=nil{return deny(e.Error())}
  b,_:=json.Marshal(argv);details=string(b)
 }
 approval,stop:=context.WithTimeout(ctx,30*time.Second)
 e:=controlApprove(approval,ComputerCommand{DeviceID:cfg.DeviceID,Action:Action{Kind:j.Operation,Text:details}})
 stop()
 if e!=nil || !advancedLocalJobAllowed(cfg,j) || ctx.Err()!=nil{return deny("local approval denied or expired")}
 copyJob:=*j
 switch j.Operation {
 case "advanced_terminal":
  copyJob.Operation="exec";copyJob.Argv=argv;copyJob.Cwd=".";copyJob.Timeout=30
  return execute(ctx,&copyJob,cfg)
 case "advanced_file_list":
  return advancedWorkspaceRead(j,cfg.FileRoot)
 case "advanced_file_read":
  return advancedWorkspaceRead(j,cfg.FileRoot)
 }
 return deny("unsupported operation")
}
