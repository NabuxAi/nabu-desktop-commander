package main

import (
 "encoding/json"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
)

func TestCloudClaims(t *testing.T) {
 now:=time.Now()
 c:=cloudClaims{Active:true,Subject:"u",Audience:cloudResource,ClientID:cloudClient,Scope:"openid profile",Exp:now.Add(time.Hour).Unix(),TokenUse:"access"}
 if !c.valid(now) {t.Fatal("valid claims rejected")}
 c.TokenUse="id";if c.valid(now){t.Fatal("ID token accepted")}
 c.TokenUse="access";c.Audience="other";if c.valid(now){t.Fatal("wrong audience accepted")}
 c.Audience=cloudResource;c.Exp=now.Unix();if c.valid(now){t.Fatal("expired token accepted")}
}
func TestCloudDiscovery(t *testing.T) {
 g:=&Gateway{}
 w:=httptest.NewRecorder()
 g.routes().ServeHTTP(w,httptest.NewRequest("GET","/.well-known/oauth-protected-resource/mcp",nil))
 if w.Code!=200 || !strings.Contains(w.Body.String(),cloudResource) {t.Fatal(w.Code,w.Body.String())}
 w=httptest.NewRecorder()
 g.routes().ServeHTTP(w,httptest.NewRequest("POST","/mcp",strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"device_status","arguments":{}}}`)))
 if w.Code!=401 || !strings.Contains(w.Header().Get("WWW-Authenticate"),cloudMetadata) {t.Fatal(w.Code,w.Header())}
 w=httptest.NewRecorder()
 g.routes().ServeHTTP(w,httptest.NewRequest("POST","/mcp",strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)))
 if w.Code!=200 || !strings.Contains(w.Body.String(),"desktop_action") || !strings.Contains(w.Body.String(),"securitySchemes") {t.Fatal(w.Code,w.Body.String())}
}
func TestCloudIsolation(t *testing.T) {
 g:=&Gateway{state:State{Devices:map[string]*Device{"mine":{ID:"mine",Name:"allowed",OS:"darwin",ExecEnabled:true,LastSeen:time.Now()},"other":{ID:"other",Name:"private"}},Jobs:map[string]*Job{"private-job":{ID:"private-job",DeviceID:"mine",CloudSubject:"other"}}}}
 grant:=cloudGrant{Devices:[]string{"mine"}}
 c:=cloudClaims{Subject:"me",Scope:"openid"}
 b,_:=json.Marshal(g.cloudCall(c,grant,"device_status",nil))
 if !strings.Contains(string(b),"allowed") || strings.Contains(string(b),"private"){t.Fatal(string(b))}
 if g.cloudCall(c,grant,"request_result",json.RawMessage(`{"request_id":"private-job"}`))["isError"]!=true {t.Fatal("another subject's request exposed")}
 if g.cloudCall(c,grant,"desktop_action",json.RawMessage(`{"device_id":"mine","action":"mute"}`))["isError"]!=true {t.Fatal("read grant allowed write")}
 if len(cloudTools(false))!=3 || len(cloudTools(true))!=10 {t.Fatal("incorrect tool availability")}
}
