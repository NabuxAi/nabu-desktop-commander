package main

import (
	"fmt"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

const mcpTestIP = "203.0.113.7"

// mcpTestOverLimit uses up the failures of one address with bearers nobody issued.
func mcpTestOverLimit(t *testing.T, g *Gateway, ip string) {
	t.Helper()
	for i := range mcpFailLimit {
		if a := mcpTestSend(t, g.publicCloudMCP, token(), mcpTestTool("device_status", "{}"), "X-Real-IP", ip); a.Code != 401 {
			t.Fatalf("failure %d: %d %s", i+1, a.Code, a.Body)
		}
	}
	if !g.mcpFail.blocked(ip, time.Now()) {
		t.Fatal("the address is not over the limit")
	}
}

func TestMCPLimiterValidOAuthPassesFromBlockedAddress(t *testing.T) {
	g, n := mcpTestGateway(t)
	mcpTestOverLimit(t, g, mcpTestIP)
	if a := mcpTestSend(t, g.publicCloudMCP, token(), mcpTestTool("device_status", "{}"), "X-Real-IP", mcpTestIP); a.Code != 401 { // the 21st
		t.Fatal(a.Code, a.Body)
	}
	before, valid := n.count(), n.issue("alice", nil)
	a := mcpTestSend(t, g.publicCloudMCP, valid, mcpTestTool("device_status", "{}"), "X-Real-IP", mcpTestIP)
	if a.Code != 200 || !strings.Contains(a.text(), "Alice laptop") || n.count() != before+1 {
		t.Fatal("a valid token was locked out", a.Code, a.Body, n.count()-before)
	}
	// Use up the burst. Then an unknown bearer gets 429 and NabuAuth hears nothing of it.
	limited := mcpTestAnswer{}
	for range mcpTrickleBurst {
		limited = mcpTestSend(t, g.publicCloudMCP, token(), mcpTestMethod("tools/list"), "X-Real-IP", mcpTestIP)
	}
	before = n.count()
	if limited.Code == 401 {
		limited = mcpTestSend(t, g.publicCloudMCP, token(), mcpTestMethod("tools/list"), "X-Real-IP", mcpTestIP)
	}
	if limited.Code != 429 || limited.Header().Get("Retry-After") != "2" || limited.Error.Code != -32000 || n.count() != before {
		t.Fatal(limited.Code, limited.Header(), limited.Body, n.count()-before)
	}
	// Whoever is already known keeps working, and so does every other address.
	if a = mcpTestSend(t, g.publicCloudMCP, valid, mcpTestTool("device_status", "{}"), "X-Real-IP", mcpTestIP); a.Code != 200 {
		t.Fatal("a cached token was locked out", a.Code)
	}
	if a = mcpTestSend(t, g.publicCloudMCP, token(), mcpTestMethod("tools/list"), "X-Real-IP", "198.51.100.1"); a.Code != 401 {
		t.Fatal("another address was limited", a.Code)
	}
	if a = mcpTestSend(t, g.publicCloudMCP, "", mcpTestMethod("tools/list"), "X-Real-IP", mcpTestIP); a.Code != 200 {
		t.Fatal("anonymous discovery was limited", a.Code)
	}
}

func TestMCPLimiterNegativeCache(t *testing.T) {
	g, n := mcpTestGateway(t)
	bad := token()
	first := mcpTestSend(t, g.publicCloudMCP, bad, mcpTestTool("device_status", "{}"), "X-Real-IP", mcpTestIP)
	second := mcpTestSend(t, g.publicCloudMCP, bad, mcpTestTool("device_status", "{}"), "X-Real-IP", mcpTestIP)
	if n.count() != 1 {
		t.Fatalf("NabuAuth was asked %d times", n.count())
	}
	if first.Code != 401 || second.Code != 401 || first.Body.String() != second.Body.String() || fmt.Sprint(first.Header()) != fmt.Sprint(second.Header()) {
		t.Fatal("the remembered answer differs from the fresh one", first.Body, second.Body)
	}
	mcpTestOverLimit(t, g, "198.51.100.2")
	before := n.count()
	for range 10 { // over the limit it is still a plain 401, and costs nothing of the trickle
		if a := mcpTestSend(t, g.publicCloudMCP, bad, mcpTestTool("device_status", "{}"), "X-Real-IP", "198.51.100.2"); a.Code != 401 {
			t.Fatal(a.Code)
		}
	}
	if n.count() != before {
		t.Fatal("a rejected bearer was introspected again")
	}

	var l mcpFailureLimiter
	now := time.Now()
	l.reject("k", now)
	if !l.wasRejected("k", now.Add(59*time.Second)) || l.wasRejected("k", now.Add(time.Minute)) || l.wasRejected("other", now) {
		t.Fatal("wrong life of a rejected bearer")
	}
	for range mcpRejectedMax + 10 {
		l.reject(token(), now)
	}
	if len(l.rejected) > mcpRejectedMax {
		t.Fatalf("the negative cache grew to %d entries", len(l.rejected))
	}
}

func TestMCPLimiterPersonalTokens(t *testing.T) {
	g, n := mcpTestGateway(t)
	good, _ := mcpTestPAT(t, g, "alice")
	bad := accessTokenPrefix + strings.Repeat("0", 12) + "_" + token()
	for i, want := range append(make([]int, mcpFailLimit), 429) {
		if want == 0 {
			want = 401
		}
		a := mcpTestSend(t, g.publicCloudMCP, bad, mcpTestTool("device_status", "{}"), "X-Real-IP", mcpTestIP)
		wait, _ := strconv.Atoi(a.Header().Get("Retry-After"))
		if a.Code != want || (want == 429 && (wait < 200 || wait > 300)) { // the rest of the five minutes
			t.Fatalf("attempt %d: %d %v", i+1, a.Code, a.Header())
		}
	}
	if a := mcpTestSend(t, g.publicCloudMCP, good, mcpTestTool("device_status", "{}"), "X-Real-IP", mcpTestIP); a.Code != 200 {
		t.Fatal("a valid personal token was locked out", a.Code)
	}
	if n.count() != 0 {
		t.Fatal("NabuAuth was asked about a personal token")
	}
	for range mcpFailLimit * 2 { // no proxy header: a caller on this host, never limited
		if a := mcpTestSend(t, g.publicCloudMCP, bad, mcpTestTool("device_status", "{}")); a.Code != 401 {
			t.Fatal(a.Code)
		}
	}
}

func TestMCPLimiterWindows(t *testing.T) {
	var l mcpFailureLimiter
	start := time.Now()
	fail := func(ip string, times int, at time.Time) {
		for range times {
			l.fail(ip, at)
		}
	}
	fail("a", mcpFailLimit-1, start)
	l.fail("a", start.Add(mcpFailWindow)) // the old failures are forgotten
	if l.blocked("a", start.Add(mcpFailWindow)) {
		t.Fatal("failures of two windows were added up")
	}
	fail("b", mcpFailLimit, start)
	fail("b", 100, start.Add(4*time.Minute)) // more failures do not extend the block
	if !l.blocked("b", start.Add(mcpFailBlock-time.Second)) || l.blocked("b", start.Add(mcpFailBlock)) {
		t.Fatal("wrong end of the block")
	}
	fail("c", mcpFailLimit, start)
	passed := 0
	for ms := 0; ms < 20_000; ms += 100 {
		if l.trickle("c", start.Add(time.Duration(ms)*time.Millisecond)) {
			passed++
		}
	}
	if passed != mcpTrickleBurst+9 { // the burst, then one at 2, 4 ... 18 seconds
		t.Fatalf("%d bearers passed in 20 seconds", passed)
	}
	for i := range mcpFailKeys + 50 {
		l.fail(fmt.Sprint("ip", i), start)
	}
	if len(l.m) > mcpFailKeys {
		t.Fatalf("%d addresses are kept", len(l.m))
	}
}

func TestMCPClientIP(t *testing.T) {
	for in, want := range map[string]string{"": "", "unknown": "", "203.0.113.7, 10.0.0.1": "", " 203.0.113.7 ": "203.0.113.7", "::ffff:203.0.113.7": "203.0.113.7",
		"2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64", "2001:db8:1:2::9": "2001:db8:1:2::/64", "fe80::1%eth0": "fe80::/64"} {
		r := httptest.NewRequest("POST", "/mcp", nil)
		r.Header.Set("X-Real-IP", in)
		r.Header.Set("X-Forwarded-For", "192.0.2.1") // a client can write this one
		if got := mcpClientIP(r); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// NABU_MCP_LEGACY_LENIENT=1 is the way back: a credential counts for tools/call only, an outage reads
// as a refusal, and nobody is ever limited. How an anonymous call is refused has its own switch.
func TestMCPLegacyLenientRestores(t *testing.T) {
	g, n := mcpTestGateway(t)
	t.Setenv(envMCPLegacyLenient, "1")
	bad := token()
	for body, want := range map[string]int{mcpTestInitialize("2025-06-18"): 200, mcpTestMethod("ping"): 200, mcpTestMethod("tools/list"): 200,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`: 202} {
		if a := mcpTestSend(t, g.publicCloudMCP, bad, body, "X-Real-IP", mcpTestIP); a.Code != want || a.Error.Code != 0 || a.Header().Get("WWW-Authenticate") != "" {
			t.Fatal(body, a.Code, a.Body)
		}
	}
	if n.count() != 0 {
		t.Fatal("a bearer was checked although it does not count")
	}
	for i := range 3 * mcpFailLimit {
		if a := mcpTestSend(t, g.publicCloudMCP, bad, mcpTestTool("device_status", "{}"), "X-Real-IP", mcpTestIP); a.Code != 401 || n.count() != i+1 {
			t.Fatal("limited or answered from memory", i, a.Code, n.count())
		}
	}
	n.down = true
	if a := mcpTestSend(t, g.publicCloudMCP, bad, mcpTestTool("device_status", "{}")); a.Code != 401 || len(a.Result.Meta["mcp/www_authenticate"]) != 1 {
		t.Fatal(a.Code, a.Body)
	}
}
