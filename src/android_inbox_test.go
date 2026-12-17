package main
import(
 "context"
 "encoding/base64"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
)
func TestAndroidInboxOwnershipAndLifecycle(t *testing.T){
 d:=&Device{ID:"phone",OS:"android",Owner:"alice",TokenHash:hash("secret"),LastSeen:time.Now(),DesktopActions:[]string{"android_file"}}
 other:=&Device{ID:"other",OS:"android",Owner:"bob",TokenHash:hash("other-secret"),LastSeen:time.Now(),DesktopActions:[]string{"android_file"}}
 g:=&Gateway{state:State{Devices:map[string]*Device{d.ID:d,other.ID:other}}}
 payload:=`{"device_id":"phone","name":"note.txt","data_base64":"`+base64.StdEncoding.EncodeToString([]byte("hi"))+`","sha256":"`+hash("hi")+`"}`
 send:=func(owner,body string)int{
  r:=httptest.NewRequest("POST","/v1/workspace/android-inbox",strings.NewReader(body))
  r=r.WithContext(context.WithValue(r.Context(),workspaceSubjectKey{},owner));w:=httptest.NewRecorder();g.sendAndroidInbox(w,r);return w.Code
 }
 if send("bob",payload)!=404||send("",payload)!=403{t.Fatal("cross-account or admin send accepted")}
 if send("alice",strings.Replace(payload,"note.txt","../note.txt",1))!=400||send("alice",strings.Replace(payload,hash("hi"),hash("bad"),1))!=400{t.Fatal("invalid file accepted")}
 if send("alice",payload)!=201||send("alice",payload)!=429{t.Fatal("inbox bounds not enforced")}
 item:=g.androidInbox[d.ID]
 get:=func(device,key,id,action string)*httptest.ResponseRecorder{
  r:=httptest.NewRequest("POST","/v1/agent/android-inbox",nil);r.Header.Set("X-Device-ID",device);r.Header.Set("Authorization","Bearer "+key);r.SetPathValue("id",id);r.SetPathValue("action",action)
  w:=httptest.NewRecorder();g.androidInboxRequest(w,r);return w
 }
 if get("phone","bad",item.ID,"").Code!=401{t.Fatal("bad token accepted")}
 if w:=get("other","other-secret",item.ID,"");strings.Contains(w.Body.String(),"aGk="){t.Fatal("cross-device read")}
 if w:=get("phone","secret","","");strings.Contains(w.Body.String(),"data_base64"){t.Fatal("metadata request leaks bytes")}
 if w:=get("phone","secret",item.ID,"");w.Code!=200||!strings.Contains(w.Body.String(),"aGk="){t.Fatal("owner retrieval failed")}
 if get("phone","secret",item.ID,"ack").Code!=200||g.androidInbox[d.ID]!=nil{t.Fatal("ack did not remove")}
 if send("alice",payload)!=201{t.Fatal("second send failed")}
 g.androidInbox[d.ID].Expires=time.Now().Add(-time.Second)
 if w:=get("phone","secret","","");strings.TrimSpace(w.Body.String())!="null"{t.Fatal("expired inbox retained")}
}
