package main

import (
 "bytes"
 "encoding/json"
 "errors"
 "io"
 "time"
)

func pilotToolDefinitions() []any {
 var defs []any
 _=json.Unmarshal([]byte(`[
 {"name":"task_submit","description":"Queue a bounded macOS task. Requires local opt-in and per-task approval. Supports URL open, verified mute, wait, and explicit coordinates/text when native input is locally configured. No visual targeting. Queued does not mean executed.","inputSchema":{"type":"object","additionalProperties":false,"required":["device_id","steps","timeout_seconds"],"properties":{"device_id":{"type":"string"},"timeout_seconds":{"type":"integer","minimum":10,"maximum":180},"steps":{"type":"array","minItems":1,"maxItems":20,"items":{"type":"object","additionalProperties":false,"required":["action"],"properties":{"action":{"enum":["open_url","set_mute","mouse_click","keyboard_text","wait"]},"url":{"type":"string"},"muted":{"type":"boolean"},"x":{"type":"integer","minimum":0,"maximum":20000},"y":{"type":"integer","minimum":0,"maximum":20000},"text":{"type":"string","maxLength":512},"seconds":{"type":"integer","minimum":1,"maximum":10}}}}}}},
 {"name":"task_status","description":"Read the state and reported per-step result of a Pilot task.","inputSchema":{"type":"object","additionalProperties":false,"required":["task_id"],"properties":{"task_id":{"type":"string"}}}},
 {"name":"task_cancel","description":"Cancel a queued Pilot task before dispatch. Does not claim to interrupt a running task.","inputSchema":{"type":"object","additionalProperties":false,"required":["task_id"],"properties":{"task_id":{"type":"string"}}}}
 ]`),&defs)
 return defs
}
func pilotDecode(raw json.RawMessage,out any) error {
 d:=json.NewDecoder(bytes.NewReader(raw));d.DisallowUnknownFields()
 if e:=d.Decode(out);e!=nil{return e}
 if d.Decode(new(any))!=io.EOF{return errors.New("trailing JSON")}
 return nil
}
func pilotReply(v any,e error) map[string]any{
 if e!=nil{return map[string]any{"isError":true,"content":[]map[string]string{{"type":"text","text":e.Error()}}}}
 b,_:=json.Marshal(v);return map[string]any{"content":[]map[string]string{{"type":"text","text":string(b)}}}
}
func (g *Gateway) pilotToolCall(name string,raw json.RawMessage) any {
 if name=="task_submit"{
  var p PilotPlan;if e:=pilotDecode(raw,&p);e!=nil{return pilotReply(nil,errors.New("invalid Pilot plan"))}
  j,e:=g.queuePilot(p);return pilotReply(j,e)
 }
 var p struct{ ID string `json:"task_id"` }
 if e:=pilotDecode(raw,&p);e!=nil{return pilotReply(nil,errors.New("invalid task ID"))}
 g.mu.Lock();defer g.mu.Unlock()
 j:=g.state.Jobs[p.ID];if j==nil||j.Operation!="pilot"{return pilotReply(nil,errors.New("Pilot task not found"))}
 if name=="task_cancel" {
  if j.Status!="queued"{return pilotReply(nil,errors.New("only queued tasks can be cancelled"))}
  j.Status="cancelled";if e:=g.save();e!=nil{j.Status="queued";return pilotReply(nil,errors.New("state persistence failed"))};g.signal()
 }
 snapshot:=*j
 if snapshot.Status=="queued"&&time.Since(snapshot.Created)>=2*time.Minute{snapshot.Status="expired"}
 if snapshot.Status=="running"&&time.Since(snapshot.Started)>time.Duration(snapshot.Timeout+60)*time.Second{snapshot.Status="unknown"}
 return pilotReply(snapshot,nil)
}
