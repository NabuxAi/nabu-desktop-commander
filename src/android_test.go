package main

import (
 "encoding/json"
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
