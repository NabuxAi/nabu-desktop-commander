package main
import("encoding/json";"net/http";"io")
func (g *Gateway) workspaceBrowser(w http.ResponseWriter,r *http.Request){
 if !publicBrowserEnabled(){fail(w,403,"browser module disabled");return}
 raw,e:=io.ReadAll(http.MaxBytesReader(w,r.Body,16384));var p BrowserCommand
 if e!=nil||decodeBrowser(raw,&p)!=nil{fail(w,400,"invalid browser request");return}
 v:=g.submitBrowser(workspaceSubject(r),p)
 if v["isError"]==true{write(w,400,v);return}
 // MCP text envelope is unwrapped for the workspace.
 var job map[string]any
 c,ok:=v["content"].([]map[string]string);if !ok||len(c)!=1||json.Unmarshal([]byte(c[0]["text"]),&job)!=nil{fail(w,500,"invalid browser response");return}
 write(w,201,job)
}
func (g *Gateway) workspaceBrowserResult(w http.ResponseWriter,r *http.Request){
 if !publicBrowserEnabled(){fail(w,403,"browser module disabled");return}
 g.mu.Lock();defer g.mu.Unlock()
 j:=g.state.Jobs[r.PathValue("id")]
 if workspaceSubject(r)==""||!g.jobVisible(r,j)||j.Operation!=browserOperation{fail(w,404,"browser request not found");return}
 out:=cloudJobStatus(j);g.mobileAttachmentLink(j,out);write(w,200,out)
}
