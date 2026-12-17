package main
import("context";"os";"testing";"time";"strings";"regexp";"strconv")
// Explicit opt-in only: a real installed Chrome and pinned MCP package are required.
func TestBrowserLiveMCP(t *testing.T){
 entry:=os.Getenv("NABU_BROWSER_LIVE_ENTRY");if entry==""{t.Skip("real Chrome MCP entry not supplied")}
 cfg:=Config{DeviceID:"ci-browser",BrowserEntry:entry,BrowserAllowedHosts:[]string{"example.org"}}
 ctx,cancel:=context.WithTimeout(context.Background(),120*time.Second);defer cancel()
 s,e:=startBrowser(ctx,cfg);if e!=nil{t.Fatal(e)};defer s.close()
 if _,e=s.tool(ctx,"list_pages",map[string]any{});e!=nil{t.Fatal(e)}
 c,e:=s.tool(ctx,"new_page",map[string]any{"url":"https://example.org"});if e!=nil{t.Fatal(e)}
 if !strings.Contains(browserText(c),"example.org"){t.Fatalf("unexpected tab result: %s",browserText(c))}
 m:=regexp.MustCompile(`(?m)^(\d+): https://example\.org/?(?:\s|$)`).FindStringSubmatch(browserText(c))
 if len(m)!=2{t.Fatalf("no page ID in response: %s",browserText(c))};id,e:=strconv.Atoi(m[1]);if e!=nil{t.Fatal(e)}
 args:=map[string]any{"pageId":id}
 c,e=s.tool(ctx,"take_snapshot",args);if e!=nil||!strings.Contains(browserText(c),"Example Domain"){t.Fatalf("snapshot: %s %v",browserText(c),e)}
 c,e=s.tool(ctx,"take_screenshot",map[string]any{"pageId":id,"format":"jpeg","quality":60});if e!=nil{t.Fatal(e)}
 shot,e:=browserScreenshot(c);if e!=nil||shot.SHA256==""{t.Fatal("invalid live screenshot",e)}
 t.Log("Real Chrome tab, snapshot and JPEG screenshot verified")
 if _,e=s.tool(ctx,"list_console_messages",args);e!=nil{t.Fatal(e)}
 if _,e=s.tool(ctx,"list_network_requests",args);e!=nil{t.Fatal(e)}
 if _,e=s.tool(ctx,"close_page",args);e!=nil{t.Fatal(e)}
}
