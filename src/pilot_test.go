package main

import (
 "context"
 "encoding/json"
 "errors"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
 "path/filepath"
)

func TestPilotValidation(t *testing.T){
 yes:=true
 for _,s:=range []PilotStep{{Action:"exec"},{Action:"open_url",URL:"file:///etc/passwd"},{Action:"open_url",URL:"https://user:secret@example.com"},{Action:"set_mute"}} {
  if validatePilot([]PilotStep{s},60)==nil {t.Fatalf("accepted invalid action: %+v",s)}
 }
 if e:=validatePilot([]PilotStep{{Action:"set_mute",Muted:&yes},{Action:"open_url",URL:"https://example.com"}},60);e!=nil{t.Fatal(e)}
}
func TestPilotStopsAfterFailure(t *testing.T){
 count:=0
 steps:=[]PilotStep{{Action:"open_url"},{Action:"set_mute"},{Action:"open_url"}}
 r:=runPilot(context.Background(),steps,func(_ context.Context,s PilotStep)(string,error){count++;if count==2{return "",errors.New("failed")};return "accepted",nil})
 var out []PilotOutcome
 if e:=json.Unmarshal([]byte(r.Stdout),&out);e!=nil{t.Fatal(e)}
 if count!=2||r.ExitCode==0||len(out)!=3||out[0].Status!="completed"||out[1].Status!="failed"||out[2].Status!="skipped"{t.Fatalf("unexpected result %+v",out)}
}
func TestPilotScopedMCP(t *testing.T){
 read,operator,admin:=strings.Repeat("r",40),strings.Repeat("p",40),strings.Repeat("a",40)
 t.Setenv("NABU_MCP_READ_TOKEN",read);t.Setenv("NABU_MCP_PILOT_TOKEN",operator)
 g:=&Gateway{admin:admin,path:filepath.Join(t.TempDir(),"state.json"),notify:make(chan struct{}),state:State{Devices:map[string]*Device{"mac":{ID:"mac",OS:"darwin",LastSeen:time.Now(),PilotEnabled:true}},Jobs:map[string]*Job{}}}
 h:=g.routes()
 call:=func(secret,body string)*httptest.ResponseRecorder{
  req:=httptest.NewRequest(http.MethodPost,"/mcp",strings.NewReader(body));req.Header.Set("Authorization","Bearer "+secret)
  w:=httptest.NewRecorder();h.ServeHTTP(w,req);return w
 }
 list:=`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
 if strings.Contains(call(read,list).Body.String(),"task_submit"){t.Fatal("write tools exposed to read credential")}
 if !strings.Contains(call(operator,list).Body.String(),"task_submit"){t.Fatal("operator tools unavailable")}
 if call(admin,list).Code!=401{t.Fatal("admin credential accepted")}
 submit:=`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"task_submit","arguments":{"device_id":"mac","timeout_seconds":60,"steps":[{"action":"set_mute","muted":true}]}}}`
 call(read,submit)
 if len(g.state.Jobs)!=0{t.Fatal("read credential submitted task")}
 w:=call(operator,submit)
 if w.Code!=200||len(g.state.Jobs)!=1||!strings.Contains(w.Body.String(),"queued"){t.Fatal(w.Body.String())}
 call(operator,submit)
 if len(g.state.Jobs)!=1{t.Fatal("concurrent task accepted")}
 for _,j:=range g.state.Jobs{
  raw,_:=json.Marshal(map[string]string{"task_id":j.ID})
  g.pilotToolCall("task_cancel",raw)
  if j.Status!="cancelled"{t.Fatal(j.Status)}
 }
}
