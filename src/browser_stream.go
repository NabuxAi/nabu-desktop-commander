package main
import("encoding/base64";"net/http";"time")
type browserStream struct{owner,device string;frame []byte;seen,viewUntil time.Time;stopped bool}
func (g *Gateway) liveJob(id string)*Job{
 j:=g.state.Jobs[id];if j==nil||j.Operation!=browserOperation{return nil}
 var p BrowserCommand
 if decodeBrowser([]byte(j.Path),&p)!=nil||p.Action!="live"||time.Since(j.Created)>3*time.Minute{return nil}
 d:=g.state.Devices[j.DeviceID];if d==nil||d.Owner!=j.Owner||!browserAdvertised(d)||!cloudOnline(d){return nil}
 return j
}
func(g *Gateway) pruneBrowserStreams(){
 for id:=range g.browserStreams{j:=g.liveJob(id);if j==nil||(j.Status!="running"&&j.Status!="queued"){delete(g.browserStreams,id)}}
}
func(g *Gateway) browserViewFrame(w http.ResponseWriter,r *http.Request){
 if !publicBrowserEnabled(){fail(w,403,"browser disabled");return}
 g.mu.Lock();defer g.mu.Unlock();g.pruneBrowserStreams()
 id:=r.PathValue("id");j:=g.liveJob(id)
 if j==nil||workspaceSubject(r)==""||j.Owner!=workspaceSubject(r)||(j.Status!="running"&&j.Status!="queued"){fail(w,404,"live preview unavailable");return}
 if g.browserStreams==nil{g.browserStreams=map[string]*browserStream{}}
 s:=g.browserStreams[id];if s==nil{if len(g.browserStreams)>=32{fail(w,429,"preview capacity reached");return};s=&browserStream{owner:j.Owner,device:j.DeviceID};g.browserStreams[id]=s;time.AfterFunc(3*time.Minute,func(){g.mu.Lock();defer g.mu.Unlock();if g.browserStreams[id]==s{delete(g.browserStreams,id)}})}
 if s.stopped{fail(w,409,"preview stopped");return}
 s.viewUntil=time.Now().Add(5*time.Second)
 if len(s.frame)==0||time.Since(s.seen)>3*time.Second{s.frame=nil;w.WriteHeader(204);return}
 w.Header().Set("Content-Type","image/jpeg");w.Header().Set("Cache-Control","no-store");_,_=w.Write(s.frame)
}
func(g *Gateway) browserStopFrame(w http.ResponseWriter,r *http.Request){
 g.mu.Lock();defer g.mu.Unlock()
 j:=g.liveJob(r.PathValue("id"));if j==nil||workspaceSubject(r)==""||j.Owner!=workspaceSubject(r){fail(w,404,"live preview unavailable");return}
 if g.browserStreams==nil{g.browserStreams=map[string]*browserStream{}}
 s:=g.browserStreams[j.ID];if s==nil{if len(g.browserStreams)>=32{fail(w,429,"preview capacity reached");return};s=&browserStream{owner:j.Owner,device:j.DeviceID};g.browserStreams[j.ID]=s;id:=j.ID;time.AfterFunc(3*time.Minute,func(){g.mu.Lock();defer g.mu.Unlock();if g.browserStreams[id]==s{delete(g.browserStreams,id)}})}
 s.stopped=true;s.frame=nil;s.viewUntil=time.Time{}
 write(w,200,map[string]bool{"stopped":true})
}
func(g *Gateway) browserReceiveFrame(w http.ResponseWriter,r *http.Request){
 var p struct{Data string `json:"data"`}
 if !decode(w,r,&p){return}
 if len(p.Data)>base64.StdEncoding.EncodedLen(mobileShareLimit){fail(w,400,"frame too large");return}
 frame,e:=base64.StdEncoding.DecodeString(p.Data);if e!=nil||!validBrowserJPEG(frame){fail(w,400,"invalid frame");return}
 g.mu.Lock();defer g.mu.Unlock()
 d:=g.authDevice(r);if d==nil{fail(w,401,"device required");return}
 j:=g.liveJob(r.PathValue("id"));if j==nil||j.DeviceID!=d.ID||j.Status!="running"||!publicBrowserEnabled(){fail(w,404,"live request unavailable");return}
 s:=g.browserStreams[j.ID];if s==nil||s.owner!=j.Owner||s.device!=d.ID||s.stopped||time.Now().After(s.viewUntil){fail(w,409,"viewer unavailable");return}
 if time.Since(s.seen)<500*time.Millisecond{fail(w,429,"frame rate exceeded");return}
 s.frame=frame;s.seen=time.Now();seen:=s.seen;id:=j.ID;time.AfterFunc(4*time.Second,func(){g.mu.Lock();defer g.mu.Unlock();if x:=g.browserStreams[id];x==s&&x.seen.Equal(seen){x.frame=nil}});write(w,200,map[string]bool{"accepted":true})
}
