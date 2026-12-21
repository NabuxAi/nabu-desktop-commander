package main

import (
 "crypto/sha256"
 "encoding/base64"
 "encoding/hex"
 "encoding/json"
 "net/http"
 "slices"
 "strings"
 "time"
 "unicode"
)

type androidInboxItem struct {
 ID string
 Owner string
 Device string
 Name string
 Data []byte
 SHA string
 Expires time.Time
}
func safeAndroidInboxName(name string) bool {
 return name!="" && name!="." && name!=".." && len(name)<=160 && strings.TrimSpace(name)==name && !strings.ContainsAny(name,"/\\:") && strings.IndexFunc(name,unicode.IsControl)<0
}
func(g *Gateway) pruneAndroidInbox(now time.Time) {
 for id,item:=range g.androidInbox {
  d:=g.state.Devices[id]
  if !now.Before(item.Expires)||d==nil||d.Owner!=item.Owner {delete(g.androidInbox,id)}
 }
}
func(g *Gateway) sendAndroidInbox(w http.ResponseWriter,r *http.Request){
 owner:=workspaceSubject(r)
 if owner==""{fail(w,403,"owner workspace required");return}
 var in struct {
  DeviceID string `json:"device_id"`
  Name string `json:"name"`
  Data string `json:"data_base64"`
  SHA string `json:"sha256"`
 }
 if !decode(w,r,&in){return}
 if !safeAndroidInboxName(in.Name)||len(in.Data)>base64.StdEncoding.EncodedLen(androidFileMax){fail(w,400,"invalid name or file too large");return}
 b,e:=base64.StdEncoding.DecodeString(in.Data);if e!=nil||len(b)>androidFileMax{fail(w,400,"invalid payload");return}
 sum:=sha256.Sum256(b);if hex.EncodeToString(sum[:])!=in.SHA{fail(w,400,"checksum mismatch");return}
 g.mu.Lock();defer g.mu.Unlock()
 now:=time.Now()
 g.pruneAndroidInbox(now)
 d:=g.state.Devices[in.DeviceID]
 if d==nil||d.Owner!=owner||d.OS!="android"||!cloudOnline(d)||!slices.Contains(d.DesktopActions,"android_file"){fail(w,404,"online opted-in Android device required");return}
 if _,exists:=g.androidInbox[d.ID];exists{fail(w,429,"device already has a pending file");return}
 if len(g.androidInbox)>=64{fail(w,429,"temporary inbox full");return}
 item:=&androidInboxItem{ID:token()[:24],Owner:owner,Device:d.ID,Name:in.Name,Data:b,SHA:in.SHA,Expires:now.Add(androidFileTTL)}
 if g.androidInbox==nil{g.androidInbox=map[string]*androidInboxItem{}}
 g.androidInbox[d.ID]=item
 time.AfterFunc(androidFileTTL,func(){g.mu.Lock();defer g.mu.Unlock();if g.androidInbox[item.Device]==item{delete(g.androidInbox,item.Device)}})
 write(w,201,map[string]any{"id":item.ID,"expires":item.Expires,"status":"waiting_for_phone"})
}
// The phone explicitly opens its inbox. This is not a remote filesystem API.
func(g *Gateway) androidInboxRequest(w http.ResponseWriter,r *http.Request){
 if r.Header.Get("Origin")!=""{fail(w,403,"browser origin not supported");return}
 g.mu.Lock();defer g.mu.Unlock()
 d:=g.authDevice(r)
 if d==nil||d.OS!="android"||d.Owner==""||!slices.Contains(d.DesktopActions,"android_file"){fail(w,401,"Android file authorization required");return}
 g.pruneAndroidInbox(time.Now())
 item:=g.androidInbox[d.ID]
 if item==nil{write(w,200,json.RawMessage("null"));return}
 id:=r.PathValue("id")
 if id!=""&&id!=item.ID{fail(w,404,"file unavailable");return}
 if action:=r.PathValue("action");action!=""&&action!="ack"{fail(w,404,"unsupported action");return}
 if r.PathValue("action")=="ack"{
  delete(g.androidInbox,d.ID)
  write(w,200,map[string]string{"status":"removed"});return
 }
 out:=map[string]any{"id":item.ID,"name":item.Name,"size":len(item.Data),"sha256":item.SHA,"expires":item.Expires}
 if id!=""{out["data_base64"]=base64.StdEncoding.EncodeToString(item.Data)}
 write(w,200,out)
}
func(g *Gateway) cancelAndroidInbox(w http.ResponseWriter,r *http.Request){
 owner:=workspaceSubject(r)
 g.mu.Lock();defer g.mu.Unlock()
 d:=g.state.Devices[r.PathValue("device")]
 item:=g.androidInbox[r.PathValue("device")]
 if owner==""||d==nil||d.Owner!=owner||item==nil||item.Owner!=owner||item.ID!=r.PathValue("id"){fail(w,404,"file unavailable");return}
 delete(g.androidInbox,d.ID)
 write(w,200,map[string]string{"status":"removed"})
}
