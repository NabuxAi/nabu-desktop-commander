package main

import (
 "encoding/json"
 "path/filepath"
 "testing"
 "time"
)
func TestComputerControlScopeAndDispatch(t *testing.T){
 d:=&Device{ID:"desktop",OS:"darwin",Owner:"owner",LastSeen:time.Now(),DesktopActions:[]string{"control:click","control:set_mute"}}
 g:=&Gateway{state:State{Devices:map[string]*Device{d.ID:d},Jobs:map[string]*Job{}},path:filepath.Join(t.TempDir(),"state.json"),notify:make(chan struct{})}
 c:=cloudClaims{Subject:"owner",Scope:"openid commander:control"}
 grant:=cloudGrant{Devices:[]string{d.ID},AllowDeviceCommands:true}
 bad:=[]string{
  `{"device_id":"desktop","action":{"action":"shell","argv":["sh"]}}`,
  `{"device_id":"desktop","action":{"action":"click","x":1001,"y":0}}`,
  `{"device_id":"desktop","action":{"action":"set_mute"}}`,
  `{"device_id":"desktop","action":{"action":"set_volume"},"volume":30}`,
 }
 for _,p:=range bad{if g.cloudCall(c,grant,"computer_action",json.RawMessage(p))["isError"]!=true{t.Fatal("invalid action accepted",p)}}
 p:=json.RawMessage(`{"device_id":"desktop","action":{"action":"click","x":500,"y":400}}`)
 if g.cloudCall(cloudClaims{Subject:"other",Scope:c.Scope},grant,"computer_action",p)["isError"]!=true{t.Fatal("cross account control")}
 if g.cloudCall(c,grant,"computer_action",p)["isError"]==true{t.Fatal("approved action not queued")}
 for _,j:=range g.state.Jobs{if !desktopControlDispatchAllowed(d,j){t.Fatal("valid dispatch denied")};d.DesktopActions=nil;if desktopControlDispatchAllowed(d,j){t.Fatal("revoked capability dispatched")}}
}
