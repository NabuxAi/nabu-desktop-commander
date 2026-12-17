package main
import("context";"os";"testing";"time";"strings")
// Explicit opt-in only: a real installed Chrome and pinned MCP package are required.
func TestBrowserLiveMCP(t *testing.T){
 entry:=os.Getenv("NABU_BROWSER_LIVE_ENTRY");if entry==""{t.Skip("real Chrome MCP entry not supplied")}
 cfg:=Config{DeviceID:"ci-browser",BrowserEntry:entry,BrowserAllowedHosts:[]string{"example.org"}}
 ctx,cancel:=context.WithTimeout(context.Background(),120*time.Second);defer cancel()
 s,e:=startBrowser(ctx,cfg);if e!=nil{t.Fatal(e)};defer s.close()
 if _,e=s.tool(ctx,"list_pages",map[string]any{});e!=nil{t.Fatal(e)}
 c,e:=s.tool(ctx,"new_page",map[string]any{"url":"https://example.org"});if e!=nil{t.Fatal(e)}
 if !strings.Contains(browserText(c),"example.org"){t.Fatalf("unexpected tab result: %s",browserText(c))}
 // The agent uses the official pageId-routing API. Parse the returned page list
 // manually in staging for screenshot and audit acceptance.
}
