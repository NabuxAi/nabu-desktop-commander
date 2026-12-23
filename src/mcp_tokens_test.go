package main

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAccessTokenFormat(t *testing.T) {
	now := time.Now()
	plain, rec := newAccessToken("alice", "laptop", []string{capRead}, nil, now)
	id, ok := parseAccessToken(plain)
	if !ok || len(plain) != 81 || id != rec.ID || rec.Hash != hash(plain) || rec.Owner != "alice" || !strings.HasPrefix(plain, "nbc_"+rec.ID+"_") {
		t.Fatalf("%+v", rec)
	}
	if other, _ := newAccessToken("alice", "laptop", nil, nil, now); other == plain {
		t.Fatal("two tokens are equal")
	}
	for _, bad := range []string{"", "nbc_", plain[:80], plain + "0", strings.ToUpper(plain), " " + plain, plain + "\n", "nbc-" + plain[4:], token()} {
		if _, ok := parseAccessToken(bad); ok {
			t.Errorf("accepted %d characters of the wrong form", len(bad))
		}
	}
}

func TestAccessTokenScopes(t *testing.T) {
	for _, x := range []struct{ in, want []string }{
		{nil, []string{capRead}},
		{[]string{capAct, capAct}, []string{capAct, capRead}},
		{[]string{capControl, capRead, capAct}, []string{capAct, capControl, capRead}},
	} {
		if got, err := normalizeAccessScopes(x.in); err != nil || !slices.Equal(got, x.want) {
			t.Errorf("%v: %v %v", x.in, got, err)
		}
	}
	for _, bad := range []string{"", "openid", "commander:*", "Commander:Act"} {
		if _, err := normalizeAccessScopes([]string{capAct, bad}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestAccessTokenPrincipal(t *testing.T) {
	g, _ := mcpTestGateway(t)
	now := time.Now()
	accepted := func(plain string, at time.Time) bool {
		p, ok := g.accessTokenPrincipal(plain, "agent", at)
		if ok != (p.Subject != "") {
			t.Fatal("a refused token has a subject")
		}
		return ok
	}
	plain, rec := mcpTestPAT(t, g, "alice", capAct)
	p, ok := g.accessTokenPrincipal(plain, "agent", now)
	if !ok || p.Subject != "alice" || p.Via != viaPAT || p.TokenID != rec.ID || p.actor() != "pat:"+rec.ID || !p.Expires.IsZero() {
		t.Fatalf("%+v", p)
	}
	p.Scopes[0] = capControl // a caller's copy, not the record
	if slices.Contains(rec.Scopes, capControl) {
		t.Fatal("the principal shares memory with the record")
	}
	if accepted(plain[:80]+map[bool]string{true: "1", false: "0"}[plain[80] == '0'], now) {
		t.Fatal("a wrong secret with a known id was accepted")
	}
	if accepted(accessTokenPrefix+strings.Repeat("0", 12)+plain[16:], now) {
		t.Fatal("an unknown id was accepted")
	}
	end := now.Add(time.Hour)
	rec.Expires = &end
	if !accepted(plain, end.Add(-time.Second)) || accepted(plain, end) {
		t.Fatal("wrong end of an expiring token")
	}
	rec.Expires = nil
	sso.allowed["bob"] = true
	if accepted(plain, now) {
		t.Fatal("an account that may not use this server was accepted")
	}
	sso.allowed["alice"] = true
	t.Setenv(envMCPTokens, "0")
	if accepted(plain, now) {
		t.Fatal("accepted although tokens are switched off")
	}
	t.Setenv(envMCPTokens, "")
	rec.Owner = "client:x"
	sso.allowed = nil
	if accepted(plain, now) {
		t.Fatal("a client was accepted as an owner")
	}
	rec.Owner = ""
	if accepted(plain, now) {
		t.Fatal("a token without an owner was accepted")
	}
	rec.Owner, rec.Revoked = "alice", &now
	if accepted(plain, now) {
		t.Fatal("a revoked token was accepted")
	}
	if _, ok := (&Gateway{}).accessTokenPrincipal(plain, "", now); ok {
		t.Fatal("a gateway without tokens accepted one")
	}
}

func TestAccessTokenLastUsedThrottled(t *testing.T) {
	g, _ := mcpTestGateway(t)
	plain, rec := mcpTestPAT(t, g, "alice")
	start := time.Now()
	use := func(after time.Duration, agent string) {
		t.Helper()
		if _, ok := g.accessTokenPrincipal(plain, agent, start.Add(after)); !ok {
			t.Fatal("refused")
		}
	}
	use(0, "Claude-User\r\n\x00/"+strings.Repeat("x", 200))
	if rec.LastUsed == nil || len(rec.LastAgent) != 80 || strings.ContainsAny(rec.LastAgent, "\r\n\x00") || !strings.HasPrefix(rec.LastAgent, "Claude-User") {
		t.Fatalf("%v %q", rec.LastUsed, rec.LastAgent)
	}
	if err := os.Remove(g.path); err != nil {
		t.Fatal("the first use was not written:", err)
	}
	use(accessTokenTouchEvery-time.Second, "other")
	if _, err := os.Stat(g.path); err == nil || rec.LastAgent == "other" {
		t.Fatal("the second use was written too early")
	}
	use(accessTokenTouchEvery, "other")
	if _, err := os.Stat(g.path); err != nil || rec.LastAgent != "other" {
		t.Fatal("a later use was not written", err)
	}
	logs := mcpTestLogs(t)
	g.path = mcpTestBrokenPath(t)
	use(3*accessTokenTouchEvery, "x") // a failed write of a timestamp must not refuse the owner
	if s := logs.String(); !strings.Contains(s, rec.ID) || strings.Contains(s, plain[17:]) {
		t.Fatal("the log line must name the token and not contain it:", s)
	}
}

// mcpTestBrokenPath is a state path that cannot be written: its folder is a file.
func mcpTestBrokenPath(t *testing.T) string {
	t.Helper()
	file := t.TempDir() + "/file"
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	return file + "/state.json"
}

func TestAccessTokenPrune(t *testing.T) {
	now := time.Now()
	at := func(d time.Duration) *time.Time { x := now.Add(d); return &x }
	old, recent := -accessTokenRetention-time.Minute, -accessTokenRetention+time.Minute
	g := &Gateway{state: State{AccessTokens: map[string]*AccessToken{
		"active": {ID: "active", Created: *at(10 * old)}, "revoked": {ID: "revoked", Revoked: at(recent)}, "expired": {ID: "expired", Expires: at(recent)},
		"old-revoked": {ID: "old-revoked", Revoked: at(old)}, "old-expired": {ID: "old-expired", Expires: at(old)}, "damaged": nil}}}
	g.mcpStateLoaded()
	if len(g.state.AccessTokens) != 3 || g.state.AccessTokens["active"] == nil || g.state.AccessTokens["revoked"] == nil || g.state.AccessTokens["expired"] == nil {
		t.Fatalf("%v", g.state.AccessTokens)
	}
	(&Gateway{}).mcpStateLoaded()
}
