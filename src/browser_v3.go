package main

import (
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "net"
 "net/netip"
 "slices"
 "strings"
 "time"
)

type BrowserStep struct {
 Action string `json:"action"`
 URL string `json:"url,omitempty"`
 UID string `json:"uid,omitempty"`
 Locator *BrowserLocator `json:"locator,omitempty"`
 Key string `json:"key,omitempty"`
 Text string `json:"text,omitempty"`
}
func stepCommand(p BrowserCommand,s BrowserStep)BrowserCommand{
 return BrowserCommand{DeviceID:p.DeviceID,PageID:p.PageID,Action:s.Action,URL:s.URL,UID:s.UID,Locator:s.Locator,Key:s.Key,Text:s.Text}
}
func validateBrowserSteps(p BrowserCommand)error{
 if len(p.Steps)<1||len(p.Steps)>12{return errors.New("scenario requires 1–12 steps")}
 for _,s:=range p.Steps{
  if !slices.Contains([]string{"navigate","snapshot","click","fill","mobile","desktop","expect_text","console","network","lighthouse","webmcp","press_key"},s.Action){return errors.New("unsupported scenario step")}
  if e:=validateBrowser(stepCommand(p,s));e!=nil{return e}
 }
 return nil
}
func runBrowserScenario(ctx context.Context,s *browserRPC,cfg Config,p BrowserCommand)(Result,error){
 if e:=validateBrowserSteps(p);e!=nil{return Result{},e}
 var out limited
 for i,step:=range p.Steps{
  q:=stepCommand(p,step)
  if q.URL!=""&&!browserHostAllowed(cfg,q.URL){return Result{},errors.New("scenario host denied")}
  child,cancel:=context.WithTimeout(ctx,12*time.Second)
  c,e:=runBrowserTypedTool(child,s,q);cancel()
  if e!=nil{return Result{ExitCode:1,Stdout:out.b.String(),Error:fmt.Sprintf("step %d (%s) failed",i+1,q.Action)},nil}
  // Job diagnostics may contain page text; the CRM export is metadata only.
  fmt.Fprintf(&out,"step %d (%s): passed\n",i+1,q.Action)
  if q.Action=="snapshot"||q.Action=="console"||q.Action=="network"||q.Action=="lighthouse"||q.Action=="webmcp"{fmt.Fprintf(&out,"%s\n",browserText(c))}
 }
 return Result{Stdout:out.b.String(),Truncated:out.truncated},nil
}
var browserDeniedRanges=[]netip.Prefix{
 netip.MustParsePrefix("0.0.0.0/8"),netip.MustParsePrefix("100.64.0.0/10"),netip.MustParsePrefix("192.0.0.0/24"),netip.MustParsePrefix("192.0.2.0/24"),netip.MustParsePrefix("198.18.0.0/15"),netip.MustParsePrefix("198.51.100.0/24"),netip.MustParsePrefix("203.0.113.0/24"),netip.MustParsePrefix("240.0.0.0/4"),netip.MustParsePrefix("2001:db8::/32"),netip.MustParsePrefix("64:ff9b::/96"),netip.MustParsePrefix("64:ff9b:1::/48"),netip.MustParsePrefix("2002::/16"),netip.MustParsePrefix("2001::/23"),netip.MustParsePrefix("3fff::/20"),netip.MustParsePrefix("198.97.190.0/24"),netip.MustParsePrefix("192.88.99.0/24"),
}
func browserPublicIP(ip netip.Addr)bool{
 ip=ip.Unmap()
 if !ip.IsValid()||!ip.IsGlobalUnicast()||ip.IsPrivate()||ip.IsLoopback()||ip.IsLinkLocalUnicast(){return false}
 for _,p:=range browserDeniedRanges{if p.Contains(ip){return false}}
 return true
}
// Resolve all allowlisted hosts, rejecting the entire set if any record is unsafe.
// The Chrome host resolver rules then use exact public addresses for this session.
func browserResolveHosts(ctx context.Context,hosts []string)(map[string][]netip.Addr,error){
 if _,e:=browserPatterns(hosts);e!=nil{return nil,e}
 child,cancel:=context.WithTimeout(ctx,8*time.Second);defer cancel()
 resolved:=make(map[string][]netip.Addr)
 for _,host:=range hosts{
  host=strings.ToLower(strings.TrimSpace(host))
  addresses,e:=net.DefaultResolver.LookupNetIP(child,"ip",host)
  if e!=nil||len(addresses)==0{return nil,errors.New("browser hostname resolution failed")}
  for _,ip:=range addresses{if !browserPublicIP(ip){return nil,errors.New("browser hostname resolves to non-public IP")}}
  resolved[host]=addresses
 }
 return resolved,nil
}
func browserCheckDNS(ctx context.Context,hosts []string)error{
 _,e:=browserResolveHosts(ctx,hosts);return e
}
type browserFrameSenderKey struct{}
type browserFrameSender func(context.Context,string)error
func runBrowserLive(ctx context.Context,j *Job,s *browserRPC,p BrowserCommand)(Result,error){
 send,ok:=ctx.Value(browserFrameSenderKey{}).(browserFrameSender);if !ok{return Result{},errors.New("live transport unavailable")}
 child,cancel:=context.WithTimeout(ctx,20*time.Second);defer cancel()
 n:=0
 for child.Err()==nil&&n<15{
  c,e:=s.tool(child,"take_screenshot",map[string]any{"pageId":p.PageID,"format":"jpeg","quality":40});if e!=nil{return Result{},e}
  r,e:=browserScreenshot(c);if e!=nil{return Result{},e}
  if e=send(child,r.Data);e!=nil{return Result{},errors.New("live viewer disconnected or stopped")}
  n++
  if !sleep(child,time.Second){break}
 }
 if n==0{return Result{},errors.New("no preview frames sent")}
 b,_:=json.Marshal(map[string]int{"frames":n});return Result{Stdout:string(b)},nil
}

