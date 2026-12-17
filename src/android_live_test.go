package main
import(
 "bytes"
 "context"
 "encoding/base64"
 "encoding/json"
 "image"
 "image/jpeg"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
)
func TestAndroidLiveOwnerAndExpiry(t *testing.T){
 d:=&Device{ID:"phone",OS:"android",Owner:"alice",TokenHash:hash("secret"),LastSeen:time.Now()}
 other:=&Device{ID:"other",OS:"android",Owner:"bob",TokenHash:hash("other-secret"),LastSeen:time.Now()}
 g:=&Gateway{state:State{Devices:map[string]*Device{d.ID:d,other.ID:other}}}
 agent:=func(handler func(w http.ResponseWriter,r *http.Request),device,key,id,body string)*httptest.ResponseRecorder{
  r:=httptest.NewRequest("POST","/v1/agent/android-live",strings.NewReader(body));r.Header.Set("X-Device-ID",device);r.Header.Set("Authorization","Bearer "+key);r.SetPathValue("id",id)
  w:=httptest.NewRecorder();handler(w,r);return w
 }
 if agent(g.androidLiveStart,"phone","bad","","").Code!=401{t.Fatal("invalid token accepted")}
 if agent(g.androidLiveStart,"phone","secret","","").Code!=201{t.Fatal("start failed")}
 id:=g.androidLive[d.ID].ID
 var b bytes.Buffer
 if e:=jpeg.Encode(&b,image.NewRGBA(image.Rect(0,0,16,16)),nil);e!=nil{t.Fatal(e)}
 payload,_:=json.Marshal(map[string]string{"jpeg_base64":base64.StdEncoding.EncodeToString(b.Bytes())})
 if agent(g.androidLiveFrame,"other","other-secret",id,string(payload)).Code!=404{t.Fatal("cross-device frame accepted")}
 if agent(g.androidLiveFrame,"phone","secret",id,`{"jpeg_base64":"eA=="}`).Code!=400{t.Fatal("invalid image accepted")}
 if agent(g.androidLiveFrame,"phone","secret",id,string(payload)).Code!=200{t.Fatal("frame rejected")}
 if agent(g.androidLiveFrame,"phone","secret",id,string(payload)).Code!=429{t.Fatal("rate limit not applied")}
 view:=func(owner string)*httptest.ResponseRecorder{
  r:=httptest.NewRequest("GET","/v1/workspace/android-live/phone",nil);r.SetPathValue("device","phone");r=r.WithContext(context.WithValue(r.Context(),workspaceSubjectKey{},owner))
  w:=httptest.NewRecorder();g.workspaceAndroidLive(w,r);return w
 }
 if view("bob").Code!=404||view("").Code!=404{t.Fatal("cross-account view")}
 if !strings.Contains(view("alice").Body.String(),"jpeg_base64"){t.Fatal("owner frame missing")}
 g.androidLive[d.ID].Updated=time.Now().Add(-5*time.Second)
 if strings.TrimSpace(view("alice").Body.String())!="null"{t.Fatal("stale frame displayed")}
 if agent(g.androidLiveStop,"phone","secret",id,"").Code!=200||g.androidLive[d.ID]!=nil{t.Fatal("stop did not remove session")}
 if agent(g.androidLiveStart,"phone","secret","","").Code!=201{t.Fatal("restart failed")}
 g.androidLive[d.ID].Expires=time.Now().Add(-time.Second)
 if strings.TrimSpace(view("alice").Body.String())!="null"||g.androidLive[d.ID]!=nil{t.Fatal("expired session retained")}
}
