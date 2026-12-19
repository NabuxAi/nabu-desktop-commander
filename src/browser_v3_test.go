package main
import("net/netip";"testing";"strings")
func TestBrowserV3HostRegression(t *testing.T){
 if !browserHostPattern.MatchString("example.org"){t.Fatal("valid hostname rejected")}
 for _,s:=range []string{"foo","example.org/","*.example.org","example..org"}{if browserHostPattern.MatchString(s){t.Fatal("invalid host",s)}}
}
func TestBrowserV3IP(t *testing.T){
 for _,s:=range []string{"127.0.0.1","10.0.0.1","169.254.169.254","100.64.0.1","::1","::ffff:127.0.0.1","fc00::1","192.0.2.1"}{if browserPublicIP(netip.MustParseAddr(s)){t.Fatal("private address accepted",s)}}
 if !browserPublicIP(netip.MustParseAddr("8.8.8.8")){t.Fatal("public address denied")}
}
func TestBrowserV3Scenario(t *testing.T){
 p:=BrowserCommand{DeviceID:"d",PageID:1,Action:"scenario",Steps:[]BrowserStep{{Action:"mobile"},{Action:"expect_text",Text:"Example Domain"}}}
 if e:=validateBrowser(p);e!=nil{t.Fatal(e)}
 p.Steps=append(p.Steps,BrowserStep{Action:"scenario"});if validateBrowser(p)==nil{t.Fatal("nested scenario allowed")}
 p.Steps=[]BrowserStep{{Action:"navigate",URL:"file:///etc/passwd"}};if validateBrowser(p)==nil{t.Fatal("file navigation accepted")}
 p.Steps=[]BrowserStep{{Action:"expect_text",Text:strings.Repeat("a",513)}};if validateBrowser(p)==nil{t.Fatal("unbounded assertion")}
}
func TestBrowserV3Visual(t *testing.T){
 x,y:=0,30;p:=BrowserCommand{DeviceID:"d",PageID:1,Action:"click_at",X:&x,Y:&y}
 if e:=validateBrowser(p);e!=nil{t.Fatal(e)}
 n,a:=browserToolArgs(p);if n!="click_at"||a["x"]!=&x{t.Fatal(n,a)}
 x=-1;if validateBrowser(p)==nil{t.Fatal("negative coordinate")}
}
