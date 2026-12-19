package main

import (
 "context"
 "net/netip"
 "strings"
 "testing"
)

func TestBrowserV4StableLocator(t *testing.T){
 locator:=BrowserLocator{Role:"button",Name:"Continue"}
 snapshot:=[]browserContent{{Type:"text",Text:"  uid=9_3 button \"Continue\"\n  uid=9_4 link \"Continue\"\n  uid=9_5 button \"Continue later\""}}
 if got,e:=browserResolveLocator(snapshot,locator);e!=nil||got!="9_3"{t.Fatal(got,e)}
 snapshot[0].Text+="\n  uid=10_1 button \"Continue\""
 if _,e:=browserResolveLocator(snapshot,locator);e==nil{t.Fatal("ambiguous match accepted")}
 if _,e:=browserResolveLocator(snapshot,BrowserLocator{Role:"button",Name:"Missing"});e==nil{t.Fatal("missing match accepted")}
}
func TestBrowserV4TypedValidation(t *testing.T){
 for _,raw:=range []string{
  `{"device_id":"d","action":"click","page_id":1,"locator":{"role":"button","name":"Continue"},"uid":"1_2"}`,
  `{"device_id":"d","action":"fill","page_id":1,"locator":{"role":"button","name":"Continue"},"text":"test"}`,
  `{"device_id":"d","action":"press_key","page_id":1,"key":"Control+L"}`,
  `{"device_id":"d","action":"click","page_id":1,"locator":{"role":"button","name":" "}}`,
  `{"device_id":"d","action":"tabs","key":"Enter"}`,
 }{var p BrowserCommand;if decodeBrowser([]byte(raw),&p)==nil{t.Errorf("accepted %s",raw)}}
 for _,raw:=range []string{
  `{"device_id":"d","action":"click","page_id":1,"locator":{"role":"button","name":"Continue"}}`,
  `{"device_id":"d","action":"press_key","page_id":1,"key":"Tab"}`,
  `{"device_id":"d","action":"scenario","page_id":1,"steps":[{"action":"click","locator":{"role":"button","name":"Continue"}},{"action":"press_key","key":"Enter"}]}`,
 }{var p BrowserCommand;if e:=decodeBrowser([]byte(raw),&p);e!=nil{t.Fatal(raw,e)}}
}
type browserV4Fake struct{calls []string; snapshot string; args map[string]any}
func(f *browserV4Fake)tool(_ context.Context,name string,args map[string]any)([]browserContent,error){
 f.calls=append(f.calls,name);f.args=args
 if name=="take_snapshot"{return []browserContent{{Type:"text",Text:f.snapshot}},nil}
 return []browserContent{},nil
}
func TestBrowserV4FreshResolution(t *testing.T){
 f:=&browserV4Fake{snapshot:"uid=22_9 button \"Continue\""}
 p:=BrowserCommand{DeviceID:"d",PageID:3,Action:"click",Locator:&BrowserLocator{Role:"button",Name:"Continue"}}
 if _,e:=runBrowserTypedTool(context.Background(),f,p);e!=nil{t.Fatal(e)}
 if len(f.calls)!=2||f.calls[0]!="take_snapshot"||f.calls[1]!="click"||f.args["uid"]!="22_9"||f.args["pageId"]!=3{t.Fatal(f.calls,f.args)}
 f.calls=nil;f.snapshot="uid=3_1 button \"Continue\"\nuid=3_2 button \"Continue\""
 if _,e:=runBrowserTypedTool(context.Background(),f,p);e==nil||len(f.calls)!=1{t.Fatal("ambiguous target triggered input",e,f.calls)}
}

func TestBrowserV4PinnedRules(t *testing.T){
 records:=map[string][]netip.Addr{
  "example.org":{netip.MustParseAddr("2606:4700::1111"),netip.MustParseAddr("93.184.216.34")},
  "assets.example.org":{netip.MustParseAddr("2606:4700::1001")},
 }
 rules,e:=browserPinnedRules(records)
 if e!=nil||!strings.Contains(rules,"MAP example.org 93.184.216.34")||!strings.Contains(rules,"MAP assets.example.org [2606:4700::1001]")||!strings.HasSuffix(rules,"MAP * ~NOTFOUND"){t.Fatal(rules,e)}
 records["example.org"]=append(records["example.org"],netip.MustParseAddr("127.0.0.1"))
 if _,e:=browserPinnedRules(records);e==nil{t.Fatal("mixed private/public DNS accepted")}
}
