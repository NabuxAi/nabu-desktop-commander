package main

import (
 "crypto/sha256"
 "encoding/base64"
 "encoding/hex"
 "errors"
 "net/http"
 "time"
)

const androidFileMax=128*1024
const androidFileTTL=10*time.Minute
type androidFile struct { bytes []byte; owner,device string; expires time.Time }

// Called with g.mu held. Never persist Android file bytes in the job history.
func (g *Gateway) stageAndroidFile(j *Job,d *Device,r *Result)(*androidFile,error){
 if j.Owner==""||d.Owner!=j.Owner||d.OS!="android"||j.CloudSubject!=""||j.Path!="selected_document" {return nil,errors.New("file transfer requires owner workspace")}
 if time.Since(j.Started)>time.Duration(j.Timeout+60)*time.Second{return nil,errors.New("file request expired")}
 if r.ExitCode!=0||r.Error!=""{
  if r.Data!=""||r.SHA256!=""{return nil,errors.New("unexpected failed file payload")}
  return nil,nil
 }
 if len(r.Data)>base64.StdEncoding.EncodedLen(androidFileMax){return nil,errors.New("file exceeds 128 KiB")}
 b,e:=base64.StdEncoding.DecodeString(r.Data);if e!=nil||len(b)>androidFileMax{return nil,errors.New("invalid file payload")}
 sum:=sha256.Sum256(b)
 if hex.EncodeToString(sum[:])!=r.SHA256{return nil,errors.New("file checksum mismatch")}
 now:=time.Now()
 for id,f:=range g.androidFiles {if !now.Before(f.expires){delete(g.androidFiles,id)}}
 if len(g.androidFiles)>=64{return nil,errors.New("temporary file store full")}
 r.Data=""
 r.Stdout="Selected file received; available for 10 minutes"
 return &androidFile{bytes:b,owner:j.Owner,device:d.ID,expires:now.Add(androidFileTTL)},nil
}
func(g *Gateway) keepAndroidFile(id string,f *androidFile){
 if f==nil{return}
 if g.androidFiles==nil{g.androidFiles=map[string]*androidFile{}}
 g.androidFiles[id]=f
 time.AfterFunc(time.Until(f.expires),func(){g.mu.Lock();defer g.mu.Unlock();if g.androidFiles[id]==f{delete(g.androidFiles,id)}})
}
func(g *Gateway) downloadAndroidFile(w http.ResponseWriter,r *http.Request){
 owner:=workspaceSubject(r)
 g.mu.Lock()
 id:=r.PathValue("id");f:=g.androidFiles[id];j:=g.state.Jobs[id]
 if owner==""||f==nil||j==nil||j.Operation!="android_file"||j.Owner!=owner||f.owner!=owner||!deviceVisible(r,g.state.Devices[f.device])||!time.Now().Before(f.expires){
  g.mu.Unlock();fail(w,404,"file unavailable or expired");return
 }
 b:=f.bytes
 g.mu.Unlock()
 w.Header().Set("Content-Type","application/octet-stream")
 w.Header().Set("Content-Disposition",`attachment; filename="selected-document.bin"`)
 w.Header().Set("Cache-Control","no-store")
 _,_=w.Write(b)
}
