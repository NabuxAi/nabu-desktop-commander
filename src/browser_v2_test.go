package main
import("testing";"strings")
func TestBrowserV2Patterns(t *testing.T){
 p,e:=browserPatterns([]string{"Example.org","assets.example.org"});if e!=nil||len(p)!=4||p[0]!="https://example.org/*"{t.Fatal(p,e)}
 for _,h:=range []string{"*.example.org","127.0.0.1","localhost","foo.local","foo.internal","example.org:8443","example.org/path","example.org."}{if _,e:=browserPatterns([]string{h});e==nil{t.Errorf("accepted %s",h)}}
 c:=Config{BrowserAllowedHosts:[]string{"example.org"}};if browserHostAllowed(c,"https://example.org:8443/"){t.Fatal("non-default port accepted")}
}
func TestBrowserV2Tools(t *testing.T){
 for action,want:=range map[string]string{"lighthouse":"lighthouse_audit","webmcp":"list_webmcp_tools"}{n,a:=browserToolArgs(BrowserCommand{Action:action,PageID:4});if n!=want||a["pageId"]!=4{t.Fatal(n,a)}}
 if !strings.Contains(browserToolDefinition(true)["description"].(string),"isolated"){t.Fatal("missing isolation warning")}
}
