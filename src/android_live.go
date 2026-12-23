package main
import(
 "bytes"
 "encoding/base64"
 "encoding/json"
 "image/jpeg"
 "net/http"
 "time"
)
const androidLiveTTL=60*time.Second
type androidLiveSession struct {
 ID,Owner,Device string
 Expires,Updated time.Time
 Frame []byte
}
func(g *Gateway) pruneAndroidLive(now time.Time){
 for id,s:=range g.androidLive{
  d:=g.state.Devices[id]
  if d==nil||d.Owner!=s.Owner||!cloudOnline(d)||!now.Before(s.Expires){delete(g.androidLive,id)}
 }
}
func(g *Gateway) androidLiveStart(w http.ResponseWriter,r *http.Request){
 if r.Header.Get("Origin")!=""{fail(w,403,"browser origin not supported");return}
 g.mu.Lock();defer g.mu.Unlock()
 d:=g.authDevice(r);now:=time.Now();g.pruneAndroidLive(now)
 if d==nil||d.OS!="android"||d.Owner==""||!cloudOnline(d){fail(w,401,"online Android device required");return}
 if g.androidLive[d.ID]!=nil||len(g.androidLive)>=32{fail(w,429,"live session limit");return}
 s:=&androidLiveSession{ID:token()[:24],Owner:d.Owner,Device:d.ID,Expires:now.Add(androidLiveTTL)}
 if g.androidLive==nil{g.androidLive=map[string]*androidLiveSession{}}
 g.androidLive[d.ID]=s
 time.AfterFunc(androidLiveTTL,func(){g.mu.Lock();defer g.mu.Unlock();if g.androidLive[d.ID]==s{delete(g.androidLive,d.ID)}})
 write(w,201,map[string]any{"id":s.ID,"expires":s.Expires})
}
func(g *Gateway) androidLiveFrame(w http.ResponseWriter,r *http.Request){
 if r.Header.Get("Origin")!=""{fail(w,403,"browser origin not supported");return}
 var in struct{ JPEG string `json:"jpeg_base64"` }
 if !decode(w,r,&in){return}
 if len(in.JPEG)>base64.StdEncoding.EncodedLen(androidFileMax){fail(w,400,"frame too large");return}
 b,e:=base64.StdEncoding.DecodeString(in.JPEG);if e!=nil||len(b)>androidFileMax{fail(w,400,"invalid frame");return}
 cfg,e:=jpeg.DecodeConfig(bytes.NewReader(b));if e!=nil||cfg.Width<1||cfg.Height<1||cfg.Width>720||cfg.Height>720{fail(w,400,"invalid JPEG dimensions");return}
 g.mu.Lock();defer g.mu.Unlock()
 d:=g.authDevice(r);now:=time.Now();g.pruneAndroidLive(now)
 if d==nil{fail(w,401,"unauthorized");return}
 s:=g.androidLive[d.ID]
 if s==nil||s.ID!=r.PathValue("id")||s.Owner!=d.Owner{fail(w,404,"session expired");return}
 if !s.Updated.IsZero()&&now.Sub(s.Updated)<750*time.Millisecond{fail(w,429,"frame rate limit");return}
 s.Frame=b;s.Updated=now
 write(w,200,map[string]string{"status":"accepted"})
}
func(g *Gateway) androidLiveStop(w http.ResponseWriter,r *http.Request){
 if r.Header.Get("Origin")!=""{fail(w,403,"browser origin not supported");return}
 g.mu.Lock();defer g.mu.Unlock()
 d:=g.authDevice(r)
 if d==nil{fail(w,401,"unauthorized");return}
 if s:=g.androidLive[d.ID];s!=nil&&s.ID==r.PathValue("id")&&s.Owner==d.Owner{delete(g.androidLive,d.ID)}
 write(w,200,map[string]string{"status":"stopped"})
}
func(g *Gateway) workspaceAndroidLive(w http.ResponseWriter,r *http.Request){
 owner:=workspaceSubject(r);now:=time.Now()
 g.mu.Lock();defer g.mu.Unlock();g.pruneAndroidLive(now)
 d:=g.state.Devices[r.PathValue("device")]
 if owner==""||d==nil||d.Owner!=owner||d.OS!="android"{fail(w,404,"device unavailable");return}
 s:=g.androidLive[d.ID]
 if s==nil||s.Owner!=owner||s.Updated.IsZero()||now.Sub(s.Updated)>4*time.Second{write(w,200,json.RawMessage("null"));return}
 write(w,200,map[string]any{"jpeg_base64":base64.StdEncoding.EncodeToString(s.Frame),"expires":s.Expires})
}
