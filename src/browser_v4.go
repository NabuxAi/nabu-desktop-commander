package main

import (
 "context"
 "encoding/json"
 "errors"
 "regexp"
 "net/netip"
 "sort"
 "slices"
 "strings"
 "unicode"
)

// Stable, semantic targets are re-resolved from a fresh accessibility
// snapshot on every operation. No arbitrary CSS, XPath or JS is accepted.
type BrowserLocator struct {
 Role string `json:"role"`
 Name string `json:"name"`
}

var browserRoles = []string{"button","link","textbox","searchbox","combobox","checkbox","radio","switch","menuitem","tab","option","slider","spinbutton"}
var browserKeys = []string{"Tab","Shift+Tab","Enter","Escape","ArrowUp","ArrowDown","ArrowLeft","ArrowRight","Home","End","PageUp","PageDown","Backspace","Delete","Space"}
var browserSnapshotLine = regexp.MustCompile(`^\s*uid=([A-Za-z0-9_:-]{1,128}) ([A-Za-z][A-Za-z0-9]*) ("(?:[^"\\]|\\.)*")(?:\s|$)`)

func validBrowserKey(key string) bool {
 return slices.Contains(browserKeys,key)
}

func validBrowserLocator(l BrowserLocator, action string) bool {
 if !slices.Contains(browserRoles,l.Role)||len(l.Name)>256||strings.TrimSpace(l.Name)==""||strings.ContainsFunc(l.Name,unicode.IsControl) {return false}
 if action=="fill"&&!slices.Contains([]string{"textbox","searchbox","combobox","spinbutton"},l.Role){return false}
 return action=="click"||action=="fill"
}

func browserLocatorSchema() map[string]any {
 return map[string]any{"type":"object","additionalProperties":false,"required":[]string{"role","name"},"properties":map[string]any{
  "role":map[string]any{"type":"string","enum":browserRoles},
  "name":map[string]any{"type":"string","minLength":1,"maxLength":256},
 }}
}

func browserResolveLocator(snapshot []browserContent, locator BrowserLocator)(string,error){
 var matches []string
 for _,part:=range snapshot {
  if part.Type!="text"{continue}
  for _,line:=range strings.Split(part.Text,"\n"){
   m:=browserSnapshotLine.FindStringSubmatch(line)
   if len(m)!=4||m[2]!=locator.Role{continue}
   var name string
   if json.Unmarshal([]byte(m[3]),&name)!=nil||name!=locator.Name{continue}
   matches=append(matches,m[1])
  }
 }
 if len(matches)!=1{return "",errors.New("stable target missing or ambiguous; inspect a fresh snapshot")}
 return matches[0],nil
}

type browserToolCaller interface {
 tool(context.Context,string,map[string]any)([]browserContent,error)
}

func runBrowserTypedTool(ctx context.Context,s browserToolCaller,p BrowserCommand)([]browserContent,error){
 if p.Locator!=nil{
  snapshot,e:=s.tool(ctx,"take_snapshot",map[string]any{"pageId":p.PageID})
  if e!=nil{return nil,e}
  uid,e:=browserResolveLocator(snapshot,*p.Locator)
  if e!=nil{return nil,e}
  p.UID=uid
  p.Locator=nil
 }
 n,a:=browserToolArgs(p)
 if n==""{return nil,errors.New("unsupported typed operation")}
 return s.tool(ctx,n,a)
}

// Browser-level DNS pinning is defense in depth, not an OS firewall. A host
// that does not resolve to a validated public address never reaches Chrome.
func browserPinnedRules(resolved map[string][]netip.Addr)(string,error){
 if len(resolved)==0{return "",errors.New("no resolved browser hosts")}
 hosts:=make([]string,0,len(resolved))
 for host:=range resolved{hosts=append(hosts,host)}
 sort.Strings(hosts)
 if _,e:=browserPatterns(hosts);e!=nil{return "",e}
 rules:=make([]string,0,len(hosts)+1)
 for _,host:=range hosts{
  if host!=strings.ToLower(strings.TrimSpace(host)){return "",errors.New("noncanonical resolved host")}
  addresses:=resolved[host]
  if len(addresses)==0{return "",errors.New("missing public address")}
  chosen:=addresses[0].Unmap()
  for _,raw:=range addresses{
   ip:=raw.Unmap()
   if !browserPublicIP(ip){return "",errors.New("non-public browser address")}
   if ip.Is4()&&!chosen.Is4(){chosen=ip}
  }
  target:=chosen.String()
  if chosen.Is6(){target="["+target+"]"}
  rules=append(rules,"MAP "+host+" "+target)
 }
 return strings.Join(append(rules,"MAP * ~NOTFOUND"),", "),nil
}
