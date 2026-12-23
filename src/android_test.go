package main

import (
 "encoding/json"
 "net/http/httptest"
 "path/filepath"
 "testing"
 "time"
)

func TestAndroidTaskerScopeAndAllowlist(t *testing.T){
 d:=&Device{ID:"phone",Owner:"owner",OS:"android",LastSeen:time.Now(),DesktopActions:[]string{"android_tasker"},DesktopApps:[]string{"open_browser"}}
 g:=&Gateway{state:State{Devices:map[string]*Device{d.ID:d},Jobs:map[string]*Job{}},path:filepath.Join(t.TempDir(),"state.json"),notify:make(chan struct{})}
 c:=cloudClaims{Subject:"owner",Scope:"openid commander:control"}
 grant:=cloudGrant{Devices:[]string{"phone"},AllowAndroid:true}
 args:=json.RawMessage(`{"device_id":"phone","task":"open_browser"}`)
 call:=func(c cloudClaims,grant cloudGrant,args json.RawMessage)map[string]any{return g.cloudCall(c,grant,"android_tasker_run",args)}
 if call(c,cloudGrant{Devices:[]string{"phone"}},args)["isError"]!=true{t.Fatal("missing Android grant accepted")}
 if call(cloudClaims{Subject:"other",Scope:c.Scope},grant,args)["isError"]!=true{t.Fatal("cross account access")}
 if call(c,grant,json.RawMessage(`{"device_id":"phone","task":"unapproved"}`))["isError"]!=true{t.Fatal("unapproved task accepted")}
 if call(c,grant,json.RawMessage(`{"device_id":"phone","task":"x=:=y"}`))["isError"]!=true{t.Fatal("argument injection accepted")}
 d.LastSeen=time.Now().Add(-time.Minute)
 if call(c,grant,args)["isError"]!=true{t.Fatal("offline device accepted")}
 d.LastSeen=time.Now()
 if call(c,grant,args)["isError"]==true{t.Fatal("approved request rejected")}
 if len(g.state.Jobs)!=1{t.Fatal("unexpected job count")}
 for _,j:=range g.state.Jobs{if j.Owner!="owner"||j.Operation!="android_tasker"||j.Path!="open_browser"{t.Fatal("incorrect queued job")}}
}

func TestAndroidNativeActionAllowlist(t *testing.T){
 if !validAndroidAction("battery_status") || !validAndroidAction("media_mute") || validAndroidAction("shell") || validAndroidAction("read_sms"){t.Fatal("invalid native action allowlist")}
 d:=&Device{ID:"phone",Owner:"owner",OS:"android",LastSeen:time.Now(),DesktopActions:[]string{"android_action"},DesktopApps:[]string{"battery_status"}}
 g:=&Gateway{state:State{Devices:map[string]*Device{d.ID:d},Jobs:map[string]*Job{}},path:filepath.Join(t.TempDir(),"state.json"),notify:make(chan struct{})}
 c:=cloudClaims{Subject:"owner",Scope:"openid commander:control"};grant:=cloudGrant{Devices:[]string{"phone"},AllowAndroid:true}
 for _,arg:=range []string{`{"device_id":"phone","action":"media_mute"}`,`{"device_id":"phone","action":"shell"}`}{if g.cloudCall(c,grant,"android_action",json.RawMessage(arg))["isError"]!=true{t.Fatal("unapproved action accepted")}}
 if g.cloudCall(c,grant,"android_action",json.RawMessage(`{"device_id":"phone","action":"battery_status"}`))["isError"]==true{t.Fatal("approved action rejected")}
 for _,j:=range g.state.Jobs{if j.Operation!="android_action"||j.Path!="battery_status"{t.Fatal("incorrect job")}}
}

func TestAndroidGracefulDisconnect(t *testing.T){
 d:=&Device{ID:"phone",Owner:"owner",OS:"android",TokenHash:hash("secret"),LastSeen:time.Now(),DesktopActions:[]string{"android_action"},DesktopApps:[]string{"battery_status"}}
 g:=&Gateway{state:State{Devices:map[string]*Device{d.ID:d}}}
 call:=func(key,origin string)int{
  r:=httptest.NewRequest("POST","/v1/agent/android-disconnect",nil)
  r.Header.Set("X-Device-ID","phone");r.Header.Set("Authorization","Bearer "+key)
  if origin!=""{r.Header.Set("Origin",origin)}
  w:=httptest.NewRecorder();g.androidDisconnect(w,r);return w.Code
 }
 if call("bad","")!=401||call("secret","https://example.com")!=403||!cloudOnline(d){t.Fatal("unauthorized disconnect changed presence")}
 if call("secret","")!=200||cloudOnline(d)||len(d.DesktopActions)!=0||len(d.DesktopApps)!=0{t.Fatal("disconnect did not clear presence")}
}
