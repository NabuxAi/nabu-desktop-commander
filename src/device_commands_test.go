package main
import(
 "encoding/json"
 "net/http/httptest"
 "path/filepath"
 "testing"
 "time"
)
func TestMobileCommandIsolationAndCapabilities(t *testing.T){
 d:=&Device{ID:"phone",Owner:"owner",OS:"android",LastSeen:time.Now(),DesktopActions:[]string{"mobile:volume","mobile:tap"}}
 g:=&Gateway{state:State{Devices:map[string]*Device{"phone":d},Jobs:map[string]*Job{}},path:filepath.Join(t.TempDir(),"state.json"),notify:make(chan struct{})}
 grant:=cloudGrant{Devices:[]string{"phone"},AllowDeviceCommands:true}
 claims:=cloudClaims{Subject:"owner",Scope:"openid commander:control"}
 args:=json.RawMessage(`{"device_id":"phone","action":"volume","target":"30"}`)
 if g.cloudCall(cloudClaims{Subject:"other",Scope:claims.Scope},grant,"mobile_action",args)["isError"]!=true{t.Fatal("cross-account access")}
 if g.cloudCall(claims,cloudGrant{Devices:[]string{"phone"}},"mobile_action",args)["isError"]!=true{t.Fatal("missing grant")}
 if g.cloudCall(claims,grant,"mobile_action",json.RawMessage(`{"device_id":"phone","action":"volume","target":"101"}`))["isError"]!=true{t.Fatal("invalid volume")}
 if g.cloudCall(claims,grant,"mobile_action",json.RawMessage(`{"device_id":"phone","action":"tap","target":"200,400"}`))["isError"]!=true{t.Fatal("missing target package")}
 if g.cloudCall(claims,grant,"mobile_action",args)["isError"]==true{t.Fatal("approved queue failed")}
 for _,j:=range g.state.Jobs{
  if !mobileDispatchAllowed(d,j){t.Fatal("valid mobile dispatch denied")}
  d.DesktopActions=nil
  if mobileDispatchAllowed(d,j){t.Fatal("revoked capability dispatched")}
  d.OS="ios"
  if mobileDispatchAllowed(d,j){t.Fatal("unsupported iOS action dispatched")}
 }
 if mobileDispatchAllowed(d,&Job{Operation:"exec"}){t.Fatal("mobile agent dispatched arbitrary shell")}
}

func TestMobileDisconnectClearsCapabilities(t *testing.T){
 d:=&Device{ID:"phone",Owner:"owner",OS:"ios",TokenHash:hash("secret"),LastSeen:time.Now(),DesktopActions:[]string{"mobile:speak"}}
 g:=&Gateway{state:State{Devices:map[string]*Device{d.ID:d},Jobs:map[string]*Job{}},notify:make(chan struct{})}
 req:=httptest.NewRequest("POST","/v1/agent/disconnect",nil)
 req.Header.Set("X-Device-ID",d.ID)
 req.Header.Set("Authorization","Bearer wrong")
 w:=httptest.NewRecorder();g.routes().ServeHTTP(w,req)
 if w.Code!=401||!cloudOnline(d){t.Fatal("unauthorized disconnect changed state")}
 req.Header.Set("Authorization","Bearer secret")
 w=httptest.NewRecorder();g.routes().ServeHTTP(w,req)
 if w.Code!=200||cloudOnline(d)||len(d.DesktopActions)!=0{t.Fatal("disconnect did not clear state")}
 req=httptest.NewRequest("POST","/v1/agent/poll",nil)
 req.Header.Set("X-Device-ID",d.ID);req.Header.Set("Authorization","Bearer secret")
 w=httptest.NewRecorder();g.routes().ServeHTTP(w,req)
 if w.Code!=200||cloudOnline(d){t.Fatal("poll resurrected disconnected phone")}
}
func TestMobileSpeechAndMetadataValidation(t *testing.T){
 for _,c:=range []DeviceCommand{{DeviceID:"phone",Action:"speak",Target:"سلام"},{DeviceID:"phone",Action:"file_info"}}{
  if e:=validateDeviceCommand(c);e!=nil{t.Fatal(e)}
 }
 for _,c:=range []DeviceCommand{{DeviceID:"phone",Action:"speak"},{DeviceID:"phone",Action:"file_info",Target:"/private/data"},{DeviceID:"phone",Action:"back"}}{
  if validateDeviceCommand(c)==nil{t.Fatal("unexpected command accepted",c)}
 }
}
