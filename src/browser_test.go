package main
import("encoding/json";"testing";"time";"strings";"image";"image/jpeg";"bytes";"encoding/base64")
func TestBrowserValidation(t *testing.T){
 for _,raw:=range []string{
  `{"device_id":"d","action":"new_tab","url":"file:///etc/passwd"}`,
  `{"device_id":"d","action":"new_tab","url":"https://user:pass@example.org"}`,
  `{"device_id":"d","action":"evaluate_script","page_id":1}`,
  `{"device_id":"d","action":"screenshot","page_id":1,"filePath":"/tmp/x"}`,
  `{"device_id":"d","action":"click","page_id":1,"uid":"--flag x"}`,
  `{"device_id":"d","action":"navigate","url":"https://example.org"}`,
  `{"device_id":"d","action":"tabs"}{}`,
 }{var p BrowserCommand;if decodeBrowser([]byte(raw),&p)==nil{t.Errorf("accepted %s",raw)}}
 var p BrowserCommand;if e:=decodeBrowser([]byte(`{"device_id":"d","action":"new_tab","url":"https://example.org"}`),&p);e!=nil{t.Fatal(e)}
 cfg:=Config{BrowserAllowedHosts:[]string{"example.org"}}
 if !browserHostAllowed(cfg,p.URL)||browserHostAllowed(cfg,"https://example.org.evil.test"){t.Fatal("incorrect host policy")}
}
func TestBrowserDispatch(t *testing.T){
 p:=BrowserCommand{DeviceID:"d",Action:"tabs"};b,_:=json.Marshal(p)
 d:=&Device{ID:"d",Owner:"owner",OS:"windows",DesktopActions:[]string{"browser:mcp"},LastSeen:time.Now()}
 j:=&Job{Operation:browserOperation,DeviceID:"d",Owner:"owner",Path:string(b),Created:time.Now()}
 if !browserDispatchAllowed(d,j){t.Fatal("valid dispatch denied")}
 j.Owner="other";if browserDispatchAllowed(d,j){t.Fatal("cross owner dispatch")};j.Owner="owner"
 j.Created=time.Now().Add(-3*time.Minute);if browserDispatchAllowed(d,j){t.Fatal("expired dispatch")}
 j.Created=time.Now();d.DesktopActions=nil;if browserDispatchAllowed(d,j){t.Fatal("disabled browser dispatch")}
}
func TestBrowserToolMapping(t *testing.T){
 n,a:=browserToolArgs(BrowserCommand{Action:"fill",PageID:2,UID:"1_2",Text:"--not-an-argument"})
 if n!="fill"||a["value"]!="--not-an-argument"||a["pageId"]!=2{t.Fatal(n,a)}
 n,a=browserToolArgs(BrowserCommand{Action:"performance",PageID:2});if n!="performance_start_trace"||a["autoStop"]!=true{t.Fatal(n,a)}
 if browserToolDefinition(false)["name"]!="browser_action"{t.Fatal("tool not registered")}
}
func TestBrowserScreenshot(t *testing.T){
 var b bytes.Buffer;if e:=jpeg.Encode(&b,image.NewRGBA(image.Rect(0,0,20,20)),nil);e!=nil{t.Fatal(e)}
 r,e:=browserScreenshot([]browserContent{{Type:"image",MimeType:"image/jpeg",Data:base64.StdEncoding.EncodeToString(b.Bytes())}});if e!=nil||r.SHA256==""||!strings.Contains(r.Stdout,"browser.jpg"){t.Fatal(r,e)}
 if _,e=browserScreenshot([]browserContent{{Type:"image",MimeType:"image/jpeg",Data:"not-base64"}});e==nil{t.Fatal("invalid image accepted")}
}
func TestBrowserPublicDisabled(t *testing.T){
 t.Setenv("NABU_PUBLIC_BROWSER_ENABLED","false")
 g:=&Gateway{};r,ok:=g.publicBrowserCall("owner",[]byte(`{"name":"browser_action","arguments":{}}`));if !ok||r.(map[string]any)["isError"]!=true{t.Fatal(r)}
}
