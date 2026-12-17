package main

import (
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "net/http"
 "net/url"
 "os"
 "os/exec"
 "path/filepath"
 "runtime"
 "strings"
 "time"
)

// Pilot is deliberately opt-in, bounded, and separate from arbitrary shell execution.
type PilotStep struct {
 Action string `json:"action"`
 URL string `json:"url,omitempty"`
 Muted *bool `json:"muted,omitempty"`
}
type PilotPlan struct {
 DeviceID string `json:"device_id"`
 Steps []PilotStep `json:"steps"`
 Timeout int `json:"timeout_seconds"`
}
type PilotOutcome struct {
 Index int `json:"index"`
 Action string `json:"action"`
 Status string `json:"status"`
 Detail string `json:"detail,omitempty"`
}
func validatePilot(steps []PilotStep, timeout int) error {
 if len(steps)<1 || len(steps)>20 || timeout<10 || timeout>180 { return errors.New("1-20 steps and timeout 10-180 seconds required") }
 for _,s:=range steps {
  switch s.Action {
  case "open_url":
   u,e:=url.Parse(s.URL)
   if e!=nil || (u.Scheme!="https" && u.Scheme!="http") || u.Hostname()=="" || u.User!=nil || len(s.URL)>2048 || s.Muted!=nil { return errors.New("open_url requires an HTTP(S) URL without credentials") }
  case "set_mute":
   if s.Muted==nil || s.URL!="" { return errors.New("set_mute requires muted boolean") }
  default: return errors.New("unsupported Pilot action")
  }
 }
 return nil
}
func (g *Gateway) queuePilot(p PilotPlan) (*Job,error) {
 if e:=validatePilot(p.Steps,p.Timeout);e!=nil{return nil,e}
 g.mu.Lock();defer g.mu.Unlock()
 d:=g.state.Devices[p.DeviceID]
 if d==nil || d.OS!="darwin" || !d.PilotEnabled || d.LastSeen.IsZero() || time.Since(d.LastSeen)>=45*time.Second {return nil,errors.New("online macOS device with local Pilot opt-in required")}
 if len(g.state.Jobs)>=10000{return nil,errors.New("job history full")}
 for _,j:=range g.state.Jobs{
  if j.DeviceID==p.DeviceID && j.Operation=="pilot" && (j.Status=="running" || (j.Status=="queued" && time.Since(j.Created)<2*time.Minute)){return nil,errors.New("device already has an active Pilot task")}
 }
 j:=&Job{ID:token()[:24],DeviceID:p.DeviceID,Operation:"pilot",PilotSteps:p.Steps,Timeout:p.Timeout,Status:"queued",Created:time.Now().UTC()}
 g.state.Jobs[j.ID]=j
 if e:=g.save();e!=nil{delete(g.state.Jobs,j.ID);return nil,errors.New("state persistence failed")}
 g.signal()
 snapshot:=*j
 return &snapshot,nil
}
func (g *Gateway) submitPilot(w http.ResponseWriter,r *http.Request){
 var p PilotPlan
 if !decode(w,r,&p){return}
 j,e:=g.queuePilot(p);if e!=nil{fail(w,400,e.Error());return}
 write(w,201,j)
}
// runPilot stops on first failure, reports remaining steps as skipped, and never
// retries a side effect. An accepted open request is not verified page content.
func runPilot(ctx context.Context, steps []PilotStep, act func(context.Context,PilotStep)(string,error)) Result {
 outcomes:=make([]PilotOutcome,0,len(steps));failed:=false
 for i,s:=range steps{
  o:=PilotOutcome{Index:i+1,Action:s.Action,Status:"skipped"}
  if !failed {
   if e:=ctx.Err();e!=nil{o.Status="failed";o.Detail=e.Error();failed=true}else{
    detail,e:=act(ctx,s);o.Detail=detail;o.Status="completed"
    if e!=nil{o.Status="failed";o.Detail=e.Error();failed=true}
   }
  }
  outcomes=append(outcomes,o)
 }
 b,_:=json.Marshal(outcomes);r:=Result{ExitCode:0,Stdout:string(b)}
 if failed{r.ExitCode=1;r.Error="Pilot stopped at failed step"}
 return r
}
func pilotExecute(ctx context.Context,j *Job,cfg Config) Result {
 deny:=func(s string)Result{return Result{ExitCode:-1,Error:s}}
 if !cfg.AllowPilot || runtime.GOOS!="darwin" {return deny("local macOS Pilot opt-in required")}
 if time.Since(j.Created)>=2*time.Minute{return deny("Pilot request expired")}
 if e:=validatePilot(j.PilotSteps,j.Timeout);e!=nil{return deny(e.Error())}
 ctx,cancel:=context.WithTimeout(ctx,time.Duration(j.Timeout)*time.Second);defer cancel()
 // Local user reviews the exact requested actions before any are executed.
 var lines []string
 for i,s:=range j.PilotSteps{
  if s.Action=="set_mute"{lines=append(lines,fmt.Sprintf("%d. Set output mute: %t",i+1,*s.Muted))}else{lines=append(lines,fmt.Sprintf("%d. Open URL: %s",i+1,s.URL))}
 }
 script:=`on run argv
 display dialog (item 1 of argv) with title "Nabu Pilot — Remote task approval" buttons {"Deny", "Approve"} default button "Deny" cancel button "Deny" giving up after 30
 if gave up of result then error "Approval expired"
end run`
 // The plan is passed as an argument, not interpolated into executable source.
 if e:=exec.CommandContext(ctx,"/usr/bin/osascript","-e",script,strings.Join(lines,"\n")).Run();e!=nil{return deny("local approval denied, expired, or unavailable")}
 // A local stop file can be created without remote access; absence is not permission.
 stopPath:=filepath.Join(os.TempDir(),"nabu-pilot-stop-"+cfg.DeviceID)
 return runPilot(ctx,j.PilotSteps,func(ctx context.Context,s PilotStep)(string,error){
  if _,e:=os.Stat(stopPath);!os.IsNotExist(e){return "",errors.New("local Pilot stop requested or stop state unavailable")}
  switch s.Action{
  case "open_url":
   if e:=exec.CommandContext(ctx,"/usr/bin/open",s.URL).Run();e!=nil{return "",e}
   return "OS accepted URL open request; page contents not verified",nil
  case "set_mute":
   value:="false";if *s.Muted{value="true"}
   b,e:=exec.CommandContext(ctx,"/usr/bin/osascript","-e","set volume output muted "+value,"-e","output muted of (get volume settings)").Output()
   if e!=nil{return "",e}
   if strings.TrimSpace(string(b))!=value{return "",errors.New("mute readback did not match request")}
   return "System output mute verified: "+value,nil
  }
  return "",errors.New("unsupported action")
 })
}
