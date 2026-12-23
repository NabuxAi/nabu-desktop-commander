package main

import (
 "context"
 "crypto/sha256"
 "encoding/base64"
 "encoding/hex"
 "net/http/httptest"
 "testing"
 "time"
)
func TestAndroidFileStageAndIsolation(t *testing.T){
 d:=&Device{ID:"phone",OS:"android",Owner:"alice"}
 j:=&Job{ID:"job",DeviceID:d.ID,Owner:"alice",Operation:"android_file",Path:"selected_document",Status:"running",Started:time.Now(),Timeout:120}
 g:=&Gateway{state:State{Devices:map[string]*Device{d.ID:d},Jobs:map[string]*Job{j.ID:j}}}
 raw:=[]byte("selected document");sum:=sha256.Sum256(raw)
 r:=Result{Data:base64.StdEncoding.EncodeToString(raw),SHA256:hex.EncodeToString(sum[:])}
 bad:=r;bad.SHA256="wrong"
 if _,e:=g.stageAndroidFile(j,d,&bad);e==nil{t.Fatal("bad digest accepted")}
 f,e:=g.stageAndroidFile(j,d,&r);if e!=nil||f==nil||r.Data!=""{t.Fatalf("stage failed or payload retained: %v",e)}
 g.keepAndroidFile(j.ID,f)
 get:=func(owner string)*httptest.ResponseRecorder{
  req:=httptest.NewRequest("GET","/v1/workspace/jobs/job/android-file",nil)
  req.SetPathValue("id","job");req=req.WithContext(context.WithValue(req.Context(),workspaceSubjectKey{},owner))
  w:=httptest.NewRecorder();g.downloadAndroidFile(w,req);return w
 }
 if get("bob").Code!=404||get("").Code!=404{t.Fatal("cross-account or admin read permitted")}
 if w:=get("alice");w.Code!=200||w.Body.String()!=string(raw){t.Fatal("owner read failed")}
 f.expires=time.Now().Add(-time.Second)
 if get("alice").Code!=404{t.Fatal("expired payload served")}
}
func TestTaskerReportedStatusIsNotIndependentVerification(t *testing.T){
 j:=&Job{Operation:"android_tasker",Status:"completed",Result:&Result{Stdout:"Tasker reported success"}}
 out:=cloudJobStatus(j)
 if out["tasker_reported_status"]!="success"||out["task_completion_verified"]!=false{t.Fatal(out)}
 j.Status="failed";j.Result.Stdout="Tasker reported failure"
 out=cloudJobStatus(j)
 if out["tasker_reported_status"]!="failed"||out["tasker_handoff"]!=true{t.Fatal(out)}
}
