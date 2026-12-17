package main

import (
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
)

func TestAccountSwitchIsScopedAndRotatesCookie(t *testing.T) {
 a := newNabuSSO()
 a.secret = strings.Repeat("x",32)
 a.allowed = nil
 expiry := time.Now().Add(time.Hour)
 first := nabuSession{"account-a",expiry}
 second := nabuSession{"account-b",expiry}
 a.sessions["old"] = first
 a.accounts["old"] = map[string]nabuAccount{
  "account-a": {first,"Personal"},
  "account-b": {second,"Work"},
  "expired": {nabuSession{"expired",time.Now().Add(-time.Minute)},"Expired"},
 }
 send := func(account, origin string) *httptest.ResponseRecorder {
  req := httptest.NewRequest("POST","/auth/nabu/switch",strings.NewReader(`{"account":"`+account+`"}`))
  req.Header.Set("Content-Type","application/json")
  req.Header.Set("Origin",origin)
  req.AddCookie(&http.Cookie{Name:"__Host-nabu-session",Value:"old"})
  out := httptest.NewRecorder()
  a.switchAccount(out,req)
  return out
 }
 for _, tc := range []struct{account,origin string}{
  {"account-b","https://other.example"},{"unknown",nabuOrigin},{"expired",nabuOrigin},
 } {
  if got := send(tc.account,tc.origin).Code; got != 403 { t.Fatalf("unexpected status %d",got) }
 }
 out := send("account-b",nabuOrigin)
 if out.Code != 200 { t.Fatalf("switch failed: %s",out.Body.String()) }
 cookies := out.Result().Cookies()
 if len(cookies)!=1 || cookies[0].Value=="old" || !cookies[0].Secure || !cookies[0].HttpOnly { t.Fatal("session cookie not safely rotated") }
 req := httptest.NewRequest("GET","/auth/nabu/status",nil)
 req.AddCookie(cookies[0])
 if got := a.subject(req); got!="account-b" { t.Fatalf("active subject: %q",got) }
 req = httptest.NewRequest("GET","/auth/nabu/status",nil)
 req.AddCookie(&http.Cookie{Name:"__Host-nabu-session",Value:"old"})
 if a.subject(req)!="" {t.Fatal("old session remains usable")}
 if _,ok:=a.accounts[cookies[0].Value]["account-a"]; !ok {t.Fatal("previous account not retained")}
}
