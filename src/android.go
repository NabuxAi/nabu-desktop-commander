package main

import (
 "regexp"
 "net/http"
 "time"
)
var androidAlias = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$")
func validAndroidTask(s string) bool {return androidAlias.MatchString(s)}
func validAndroidAction(s string) bool {switch s {case "battery_status","media_volume_up","media_volume_down","media_mute","media_unmute":return true};return false}
func isAndroidOperation(s string) bool{return s=="android_tasker"||s=="android_action"||s=="android_file"}

// Caller holds g.mu and has verified OAuth scope, ownership and local allowlist.
func (g *Gateway) queueAndroidCloud(c cloudClaims,d *Device,operation,task string)map[string]any{
 now:=time.Now().UTC()
 u:=g.usageFor(c.Subject,now)
 if u.Used>=freeMonthlyRequests{return cloudError("Monthly quota reached; use the workspace billing flow")}
 if !g.makeJobRoom(c.Subject,time.Now()){return cloudError("job history full")}
 pending:=0
 for _,j:=range g.state.Jobs{if j.DeviceID==d.ID&&j.Status=="queued"&&now.Sub(j.Created)<time.Hour{pending++}}
 if pending>=50{return cloudError("device queue full")}
 if g.state.MonthlyUsage==nil{g.state.MonthlyUsage=map[string]monthlyUsage{}}
 previous,existed:=g.state.MonthlyUsage[c.Subject]
 j:=&Job{ID:token()[:24],DeviceID:d.ID,CloudSubject:c.Subject,Owner:c.Subject,Operation:operation,Path:task,Timeout:120,Status:"queued",Created:now}
 g.state.Jobs[j.ID]=j
 u.Used++;g.state.MonthlyUsage[c.Subject]=u
 if g.save()!=nil{delete(g.state.Jobs,j.ID);if existed{g.state.MonthlyUsage[c.Subject]=previous}else{delete(g.state.MonthlyUsage,c.Subject)};return cloudError("could not persist request")}
 if g.notify!=nil{g.signal()}
 return cloudText(cloudJobStatus(j))
}

// An authenticated Android agent may clear its own live presence on graceful stop.
func (g *Gateway) androidDisconnect(w http.ResponseWriter,r *http.Request){
 if r.Header.Get("Origin")!=""{fail(w,403,"browser origin not supported");return}
 g.mu.Lock();defer g.mu.Unlock()
 d:=g.authDevice(r)
 if d==nil||d.OS!="android"||d.Owner==""{fail(w,401,"unauthorized Android device");return}
 delete(g.androidLive,d.ID)
 d.LastSeen=time.Time{}
 d.DesktopActions=nil;d.DesktopApps=nil
 write(w,200,map[string]string{"status":"offline"})
}
