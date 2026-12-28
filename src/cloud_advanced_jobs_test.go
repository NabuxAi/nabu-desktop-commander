package main

import (
 "encoding/json"
 "testing"
 "time"
)

func TestAdvancedJobTargets(t *testing.T){
 for _,target:=range []string{"../secret","/absolute","a/../b","a\\b","C:secret","a//b",""}{
  if advancedTargetValid("advanced_file_read",target){t.Fatalf("unsafe path accepted: %q",target)}
 }
 if !advancedTargetValid("advanced_file_read","docs/hello.txt")||!advancedTargetValid("advanced_file_list","."){t.Fatal("valid relative path rejected")}
 if advancedTargetValid("advanced_terminal","echo hello")||advancedTargetValid("advanced_terminal","/bin/sh"){t.Fatal("remote shell accepted")}
 if !advancedTargetValid("advanced_terminal","approved-build"){t.Fatal("alias rejected")}
 if advancedTargetValid("advanced_screenshot","unexpected"){t.Fatal("unexpected screenshot target")}
}

func TestAdvancedJobAuthorizationAndResultIsolation(t *testing.T){
 t.Setenv("NABU_CLOUD_ADVANCED_CONTROL","1")
 t.Setenv("NABU_CLOUD_MCP_MODE","")
 t.Setenv("NABU_MCP_SUBJECT_GRANTS",`{"alice":{"devices":["mac"]}}`)
 t.Setenv("NABU_CLOUD_ADVANCED_GRANTS",`{"alice":{"mac":["files"]},"bob":{"mac":["files"]}}`)
 d:=&Device{ID:"mac",Owner:"alice",OS:"darwin",LastSeen:time.Now(),FileEnabled:true,CloudAdvancedOptIns:[]CloudAdvancedCapability{cloudFiles}}
 j:=&Job{ID:"job",DeviceID:d.ID,Owner:"alice",CloudSubject:"alice",Operation:"advanced_file_read",Path:"test.txt",CloudAdvancedScope:cloudFiles.scope(),CloudAdvancedExpires:time.Now().Add(time.Minute),Started:time.Now(),Timeout:60,Status:"completed"}
 if !advancedJobDispatchAllowed(d,j){t.Fatal("valid dispatch rejected")}
 j.CloudAdvancedScope=cloudTerminal.scope()
 if advancedJobDispatchAllowed(d,j){t.Fatal("scope mismatch accepted")}
 j.CloudAdvancedScope=cloudFiles.scope()
 g:=&Gateway{state:State{Devices:map[string]*Device{d.ID:d},Jobs:map[string]*Job{j.ID:j}}}
 in:=Result{ExitCode:0,Stdout:"private fixture"}
 a,e:=g.prepareAdvancedResult(j,&in)
 if e!=nil||a==nil||in.Stdout!=""||a.result.Stdout!="private fixture"{t.Fatal("result not redacted")}
 g.cloudAdvancedResults=map[string]advancedTemporaryResult{j.ID:*a}
 grant:=cloudGrant{Devices:[]string{"mac"}}
 args:=json.RawMessage(`{"request_id":"job"}`)
 c:=cloudClaims{Subject:"alice",Scope:"openid commander:files"}
 if got:=g.readAdvancedResult(c,grant,args);got["isError"]==true{t.Fatal("owner denied")}
 c.Subject="bob"
 if got:=g.readAdvancedResult(c,grant,args);got["isError"]!=true{t.Fatal("cross-account result exposed")}
 c.Subject="alice";c.Scope="openid commander:terminal"
 if got:=g.readAdvancedResult(c,grant,args);got["isError"]!=true{t.Fatal("wrong scope accepted")}
 t.Setenv("NABU_CLOUD_ADVANCED_GRANTS","{}")
 if advancedJobDispatchAllowed(d,j){t.Fatal("revoked grant accepted")}
 g.pruneAdvancedResults(time.Now().Add(advancedResultTTL+time.Second))
 if len(g.cloudAdvancedResults)!=0{t.Fatal("expired result retained")}
}
