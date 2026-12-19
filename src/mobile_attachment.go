package main

import (
 "crypto/sha256"
 "encoding/base64"
 "encoding/hex"
 "encoding/json"
 "errors"
 "mime"
 "net/http"
 "strings"
 "time"
)

const mobileShareLimit = 512 * 1024
const mobileShareTTL = 10 * time.Minute
const mobileShareBudget = 16 * 1024 * 1024

type mobileAttachment struct {
 owner string
 device string
 name string
 data []byte
 expires time.Time
}
func (g *Gateway) pruneMobileAttachments(now time.Time) int {
 n:=0
 for id,a:=range g.mobileAttachments{
  if !now.Before(a.expires)||g.state.Devices[a.device]==nil{delete(g.mobileAttachments,id);continue}
  n+=len(a.data)
 }
 return n
}
func (g *Gateway) prepareMobileAttachment(j *Job,in *Result)(*mobileAttachment,error){
 if j.Operation!="mobile_action"&&j.Operation!="browser_action"{return nil,nil}
 var attachmentExpected bool
 if j.Operation=="browser_action" {
  var cmd BrowserCommand
  if decodeBrowser([]byte(j.Path),&cmd)!=nil{return nil,errors.New("invalid browser request")}
  attachmentExpected=cmd.Action=="screenshot"
 }else{
  var cmd DeviceCommand
  if json.Unmarshal([]byte(j.Path),&cmd)!=nil{return nil,errors.New("invalid mobile request")}
  attachmentExpected=cmd.Action=="file_share"||cmd.Action=="screen_snapshot"
 }
 if !attachmentExpected{
  if in.Data!=""||in.SHA256!=""{return nil,errors.New("unexpected mobile attachment")}
  return nil,nil
 }
 if in.ExitCode!=0||in.Error!=""{
  if in.Data!=""||in.SHA256!=""{return nil,errors.New("failed request cannot include attachment")}
  return nil,nil
 }
 if time.Since(j.Started)>time.Duration(j.Timeout+60)*time.Second{return nil,errors.New("attachment request expired")}
 if len(in.Data)>base64.StdEncoding.EncodedLen(mobileShareLimit){return nil,errors.New("attachment exceeds limit")}
 data,e:=base64.StdEncoding.DecodeString(in.Data);if e!=nil||len(data)>mobileShareLimit{return nil,errors.New("invalid attachment encoding or size")}
 if j.Operation=="browser_action" && !validBrowserJPEG(data){return nil,errors.New("invalid browser screenshot")}
 sum:=sha256.Sum256(data)
 if hex.EncodeToString(sum[:])!=in.SHA256{return nil,errors.New("attachment integrity check failed")}
 var info struct{Name string `json:"name"`;Size int `json:"size_bytes"`}
 if json.Unmarshal([]byte(in.Stdout),&info)!=nil||info.Name==""||len(info.Name)>240||strings.ContainsAny(info.Name,"/\\\r\n\x00")||info.Size!=len(data){return nil,errors.New("invalid attachment metadata")}
 if g.pruneMobileAttachments(time.Now())+len(data)>mobileShareBudget{return nil,errors.New("temporary attachment capacity reached")}
 a:=&mobileAttachment{owner:j.Owner,device:j.DeviceID,name:info.Name,data:data,expires:time.Now().Add(mobileShareTTL)}
 // Never persist document bytes with ordinary job history.
 in.Data=""
 return a,nil
}
func (g *Gateway) workspaceMobileAttachment(w http.ResponseWriter,r *http.Request){
 g.mu.Lock()
 g.pruneMobileAttachments(time.Now())
 a,ok:=g.mobileAttachments[r.PathValue("id")]
 d:=g.state.Devices[a.device]
 if !ok||workspaceSubject(r)==""||a.owner!=workspaceSubject(r)||d==nil||d.Owner!=a.owner{
  g.mu.Unlock();fail(w,404,"attachment unavailable");return
 }
 g.mu.Unlock()
 w.Header().Set("Content-Type","application/octet-stream")
 w.Header().Set("Content-Disposition",mime.FormatMediaType("attachment",map[string]string{"filename":a.name}))
 w.Header().Set("Cache-Control","no-store")
 w.WriteHeader(200);_,_=w.Write(a.data)
}
func (g *Gateway) mobileAttachmentLink(j *Job,out map[string]any){
 g.pruneMobileAttachments(time.Now())
 a,ok:=g.mobileAttachments[j.ID]
 if ok&&a.owner==j.Owner{
  out["attachment_url"]=nabuOrigin+"/v1/workspace/jobs/"+j.ID+"/attachment"
  out["attachment_expires"]=a.expires
 }
}
