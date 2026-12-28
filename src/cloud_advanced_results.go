package main

import (
 "bytes"
 "encoding/base64"
 "encoding/json"
 "errors"
 "image/jpeg"
 "time"
)

const advancedResultTTL=5*time.Minute
const advancedResultBudget=16*1024*1024

type advancedTemporaryResult struct {
 result Result
 expires time.Time
 size int
}

func (g *Gateway) pruneAdvancedResults(now time.Time)int{
 used:=0
 for id,a:=range g.cloudAdvancedResults{
  j:=g.state.Jobs[id]
  if j==nil||g.state.Devices[j.DeviceID]==nil||!now.Before(a.expires){delete(g.cloudAdvancedResults,id);continue}
  used+=a.size
 }
 return used
}

// Call under the Gateway lock. Do not persist output bytes, stdout or stderr.
func (g *Gateway) prepareAdvancedResult(j *Job,in *Result)(*advancedTemporaryResult,error){
 if advancedJobCapability(j.Operation)=="" && j.Operation!=downloadsOp{return nil,nil}
 if time.Since(j.Started)>time.Duration(j.Timeout+60)*time.Second{return nil,errors.New("result expired")}
 if len(in.Stdout)>maxOutput||len(in.Stderr)>maxOutput||len(in.Error)>4096{return nil,errors.New("result exceeds limit")}
 if j.Operation=="advanced_screenshot" && in.ExitCode==0 && in.Error==""{
  if len(in.Data)>base64.StdEncoding.EncodedLen(maxCloudScreenshotBytes){return nil,errors.New("image too large")}
  raw,e:=base64.StdEncoding.DecodeString(in.Data)
  if e!=nil||len(raw)>maxCloudScreenshotBytes{return nil,errors.New("invalid image")}
  meta,e:=jpeg.DecodeConfig(bytes.NewReader(raw))
  if e!=nil||meta.Width<1||meta.Height<1||meta.Width>1280||meta.Height>1280{return nil,errors.New("invalid image dimensions")}
 }else if in.Data!=""{return nil,errors.New("unexpected result attachment")}
 size:=len(in.Stdout)+len(in.Stderr)+len(in.Error)+len(in.Data)
 if g.pruneAdvancedResults(time.Now())+size>advancedResultBudget{return nil,errors.New("temporary result capacity reached")}
 a:=&advancedTemporaryResult{result:*in,expires:time.Now().Add(advancedResultTTL),size:size}
 *in=Result{ExitCode:in.ExitCode,Truncated:in.Truncated}
 if a.result.Error!=""{in.Error="advanced request failed"}
 return a,nil
}

func (g *Gateway) storeAdvancedResult(id string,a *advancedTemporaryResult){
 if a==nil{return}
 if g.cloudAdvancedResults==nil{g.cloudAdvancedResults=map[string]advancedTemporaryResult{}}
 g.cloudAdvancedResults[id]=*a
 expires:=a.expires
 time.AfterFunc(advancedResultTTL,func(){g.mu.Lock();defer g.mu.Unlock();if v,ok:=g.cloudAdvancedResults[id];ok&&v.expires.Equal(expires){delete(g.cloudAdvancedResults,id)}})
}

func (g *Gateway) readAdvancedResult(c cloudClaims,grant cloudGrant,args json.RawMessage)map[string]any{
 if !cloudAdvancedControlEnabled(){return cloudError("experimental capability disabled")}
 var a struct{ID string `json:"request_id"`}
 if pilotDecode(args,&a)!=nil||a.ID==""{return cloudError("invalid request")}
 g.mu.Lock();defer g.mu.Unlock()
 j:=g.state.Jobs[a.ID]
 if j==nil||advancedJobCapability(j.Operation)==""||!grant.permits(j.DeviceID)||!advancedStatusAllowed(g.state.Devices[j.DeviceID],j,c){return cloudError("request unavailable")}
 g.pruneAdvancedResults(time.Now())
 status:=cloudJobStatus(j)
 result,ok:=g.cloudAdvancedResults[j.ID]
 if !ok {
  if j.Status=="completed" {status["status"]="expired"}
  return cloudText(status)
 }
 status["expires"]=result.expires
 if result.result.Data!=""{
  b,_:=json.Marshal(status)
  return map[string]any{"content":[]map[string]string{{"type":"text","text":string(b)},{"type":"image","mimeType":"image/jpeg","data":result.result.Data}}}
 }
 status["result"]=result.result
 return cloudText(status)
}

func advancedToolDefinitions()[]map[string]any{
 specs:=[]struct{name,description string}{
 {"advanced_terminal","Run a locally configured command alias after local approval; no remote shell or arguments"},
 {"advanced_file_list","List an approved relative workspace folder after local approval"},
 {"advanced_file_read","Read an approved relative workspace file after local approval"},
 {"advanced_screenshot","Capture a single desktop image after local approval"},
 }
 out:=[]map[string]any{}
 for _,s:=range specs{
  props:=map[string]any{"device_id":map[string]string{"type":"string"}}
  required:=[]string{"device_id"}
  if s.name!="advanced_screenshot"{props["target"]=map[string]string{"type":"string"};required=append(required,"target")}
  tool:=cloudTool(s.name,s.description,props,required,false)
  schemes:=[]map[string]any{{"type":"oauth2","scopes":[]string{"openid",advancedJobCapability(s.name).scope()}}}
  tool["securitySchemes"]=schemes;tool["_meta"]=map[string]any{"securitySchemes":schemes}
  out=append(out,tool)
 }
 out=append(out,cloudTool("advanced_result","Read temporary result of your own advanced request; matching capability scope required",map[string]any{"request_id":map[string]string{"type":"string"}},[]string{"request_id"},true))
 return out
}
