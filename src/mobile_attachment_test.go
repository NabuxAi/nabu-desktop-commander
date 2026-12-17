package main

import (
 "crypto/sha256"
 "encoding/base64"
 "encoding/hex"
 "encoding/json"
 "net/http/httptest"
 "testing"
 "time"
)
func TestTemporaryMobileAttachment(t *testing.T){
 d:=&Device{ID:"phone",Owner:"owner",OS:"android"}
 g:=&Gateway{state:State{Devices:map[string]*Device{d.ID:d},Jobs:map[string]*Job{}},mobileAttachments:map[string]mobileAttachment{}}
 cmd,_:=json.Marshal(DeviceCommand{DeviceID:d.ID,Action:"file_share"})
 j:=&Job{ID:"request",DeviceID:d.ID,Owner:d.Owner,Operation:"mobile_action",Path:string(cmd),Started:time.Now(),Timeout:90}
 data:=[]byte("test document")
 sum:=sha256.Sum256(data)
 r:=Result{Stdout:`{"name":"test.txt","size_bytes":13}`,Data:base64.StdEncoding.EncodeToString(data),SHA256:hex.EncodeToString(sum[:])}
 invalid:=r;invalid.SHA256="wrong"
 if _,e:=g.prepareMobileAttachment(j,&invalid);e==nil{t.Fatal("invalid hash accepted")}
 invalid=r;invalid.Stdout=`{"name":"../test.txt","size_bytes":13}`
 if _,e:=g.prepareMobileAttachment(j,&invalid);e==nil{t.Fatal("unsafe name accepted")}
 a,e:=g.prepareMobileAttachment(j,&r)
 if e!=nil||a==nil||r.Data!=""||string(a.data)!=string(data){t.Fatal("attachment validation or data clearing failed",e)}
 g.mobileAttachments[j.ID]=*a
 out:=map[string]any{};g.mobileAttachmentLink(j,out)
 if out["attachment_url"]==nil{t.Fatal("missing download link")}
 req:=httptest.NewRequest("GET","/v1/workspace/jobs/request/attachment",nil);req.SetPathValue("id",j.ID)
 w:=httptest.NewRecorder();g.workspaceMobileAttachment(w,req)
 if w.Code!=404{t.Fatal("anonymous file access permitted")}
 a.expires=time.Now().Add(-time.Second);g.mobileAttachments[j.ID]=*a
 out=map[string]any{};g.mobileAttachmentLink(j,out)
 if out["attachment_url"]!=nil||len(g.mobileAttachments)!=0{t.Fatal("expired attachment retained")}
}
