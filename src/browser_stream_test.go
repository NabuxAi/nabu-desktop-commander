package main

import (
 "bytes"
 "context"
 "encoding/base64"
 "encoding/json"
 "image"
 "image/jpeg"
 "net/http"
 "net/http/httptest"
 "testing"
 "time"
)
func TestBrowserStreamAuthorizationAndStop(t *testing.T){
 t.Setenv("NABU_PUBLIC_BROWSER_ENABLED","true")
 d:=&Device{ID:"d",Owner:"alice",OS:"windows",TokenHash:hash("device-secret"),LastSeen:time.Now(),DesktopActions:[]string{"browser:mcp"}}
 b,_:=json.Marshal(BrowserCommand{DeviceID:d.ID,Action:"live",PageID:1})
 j:=&Job{ID:"job",DeviceID:d.ID,Owner:d.Owner,Operation:browserOperation,Path:string(b),Status:"running",Created:time.Now(),Started:time.Now(),Timeout:180}
 g:=&Gateway{state:State{Devices:map[string]*Device{d.ID:d},Jobs:map[string]*Job{j.ID:j}}}
 request:=func(owner,method string)*http.Request{r:=httptest.NewRequest(method,"/preview",nil);r.SetPathValue("id",j.ID);return r.WithContext(context.WithValue(r.Context(),workspaceSubjectKey{},owner))}
 view:=func(owner string)int{w:=httptest.NewRecorder();g.browserViewFrame(w,request(owner,"GET"));return w.Code}
 if got:=view("bob");got!=404{t.Fatal("cross account view",got)}
 if got:=view("alice");got!=204{t.Fatal("viewer lease",got)}
 var img bytes.Buffer;if e:=jpeg.Encode(&img,image.NewRGBA(image.Rect(0,0,16,16)),nil);e!=nil{t.Fatal(e)}
 raw,_:=json.Marshal(map[string]string{"data":base64.StdEncoding.EncodeToString(img.Bytes())})
 upload:=func(key string)int{r:=httptest.NewRequest("POST","/frame",bytes.NewReader(raw));r.SetPathValue("id",j.ID);r.Header.Set("X-Device-ID",d.ID);r.Header.Set("Authorization","Bearer "+key);w:=httptest.NewRecorder();g.browserReceiveFrame(w,r);return w.Code}
 if got:=upload("wrong");got!=401{t.Fatal("unauthorized upload",got)}
 if got:=upload("device-secret");got!=200{t.Fatal("authorized upload",got)}
 if got:=view("alice");got!=200{t.Fatal("frame not returned",got)}
 g.browserStreams[j.ID].viewUntil=time.Now().Add(-time.Second)
 if got:=upload("device-secret");got!=409{t.Fatal("expired viewer accepted",got)}
 w:=httptest.NewRecorder();g.browserStopFrame(w,request("bob","POST"));if w.Code!=404{t.Fatal("cross account stop",w.Code)}
 w=httptest.NewRecorder();g.browserStopFrame(w,request("alice","POST"));if w.Code!=200{t.Fatal("stop rejected",w.Code)}
 if got:=view("alice");got!=409{t.Fatal("stopped preview reopened",got)}
 if got:=upload("device-secret");got!=409{t.Fatal("stopped frame accepted",got)}
 if len(g.browserStreams[j.ID].frame)!=0{t.Fatal("frame retained after stop")}
}
