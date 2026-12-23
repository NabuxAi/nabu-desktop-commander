package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// mcpTestNabu stands in for NabuAuth. It knows a few bearers, counts what it is asked, and fails the
// test when a request goes anywhere else or is made while the state is locked.
type mcpTestNabu struct {
	t       *testing.T
	g       *Gateway
	mu      sync.Mutex
	known   map[string]map[string]any // bearer -> introspection answer
	asked   int                       // introspection requests
	profile int                       // userinfo requests
	status  int                       // 0 means 200
	down    bool
	basic   string // user name of the last introspection with HTTP Basic
}

func (n *mcpTestNabu) RoundTrip(r *http.Request) (*http.Response, error) {
	if n.g.mu.TryLock() {
		n.g.mu.Unlock()
	} else {
		n.t.Error("the state was locked during a network call")
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	var body any
	switch r.URL.String() {
	case nabuIssuer + "/oauth/introspect":
		n.asked++
		n.basic, _, _ = r.BasicAuth()
		if err := r.ParseForm(); err != nil {
			n.t.Error(err)
		}
		if strings.HasPrefix(r.PostForm.Get("token"), accessTokenPrefix) {
			n.t.Error("a personal access token was sent to NabuAuth")
		}
		body = map[string]any{"active": false}
		if c := n.known[r.PostForm.Get("token")]; c != nil {
			body = c
		}
	case nabuIssuer + "/oauth/userinfo":
		n.profile++
		c := n.known[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		body = map[string]any{"sub": c["sub"], "client_id": c["client_id"], "name": "Ali"}
	default:
		n.t.Errorf("unexpected destination %s", r.URL)
	}
	if n.down {
		return nil, errors.New("unreachable")
	}
	status := n.status
	if status == 0 {
		status = 200
	}
	b, _ := json.Marshal(body)
	return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(b))}, nil
}

func (n *mcpTestNabu) count() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.asked
}

// issue makes NabuAuth accept a new bearer for sub, as it issues them today. Changes override claims.
func (n *mcpTestNabu) issue(sub string, changes map[string]any) string {
	c := map[string]any{"active": true, "sub": sub, "scope": "openid profile", "aud": cloudClient, "client_id": cloudClient,
		"token_use": "access", "exp": time.Now().Add(time.Hour).Unix()}
	for k, v := range changes {
		c[k] = v
	}
	bearer := token()
	n.mu.Lock()
	defer n.mu.Unlock()
	n.known[bearer] = c
	return bearer
}

// mcpTestGateway has one online computer each for alice and bob, and two finished jobs of bob: one on
// his computer and one from the time when he owned the computer of alice.
func mcpTestGateway(t *testing.T) (*Gateway, *mcpTestNabu) {
	t.Helper()
	old := sso
	t.Cleanup(func() { sso = old })
	sso = newNabuSSO()
	sso.secret, sso.allowed = token(), map[string]bool{}
	device := func(id, name, owner string) *Device {
		return &Device{ID: id, Name: name, Owner: owner, TokenHash: hash(token()), OS: "windows", LastSeen: time.Now(), DesktopActions: []string{"open_url"}}
	}
	g := &Gateway{state: State{
		Devices: map[string]*Device{"dev-a": device("dev-a", "Alice laptop", "alice"), "dev-b": device("dev-b", "Bob laptop", "bob")},
		Jobs: map[string]*Job{"job-b": {ID: "job-b", DeviceID: "dev-b", Owner: "bob", Operation: "open_url", Path: "https://bob.example/",
			Status: "completed", Created: time.Now(), Result: &Result{Stdout: "bob result"}},
			"job-old": {ID: "job-old", DeviceID: "dev-a", Owner: "bob", Operation: "open_url", Path: "https://bob.example/old", Status: "completed", Created: time.Now()}}},
		path: filepath.Join(t.TempDir(), "state.json"), admin: token(), notify: make(chan struct{})}
	n := &mcpTestNabu{t: t, g: g, known: map[string]map[string]any{}}
	sso.client.Transport = n
	return g, n
}

// mcpTestPAT stores a personal access token for owner and returns its text.
func mcpTestPAT(t *testing.T, g *Gateway, owner string, scopes ...string) (string, *AccessToken) {
	t.Helper()
	scopes, err := normalizeAccessScopes(scopes)
	if err != nil {
		t.Fatal(err)
	}
	plain, rec := newAccessToken(owner, "test", scopes, nil, time.Now())
	if g.state.AccessTokens == nil {
		g.state.AccessTokens = map[string]*AccessToken{}
	}
	g.state.AccessTokens[rec.ID] = rec
	return plain, rec
}

type mcpTestAnswer struct {
	*httptest.ResponseRecorder
	Result struct {
		IsError         bool
		ProtocolVersion string
		Content         []struct{ Text string }
		Tools           []struct{ Name string }
		Meta            map[string][]string `json:"_meta"`
	}
	Error struct {
		Code    int
		Message string
	}
}

func (a mcpTestAnswer) text() string {
	if len(a.Result.Content) == 0 {
		return ""
	}
	return a.Result.Content[0].Text
}

// mcpTestRaw posts one message. headers are name, value pairs; an empty value is not sent.
func mcpTestRaw(h http.HandlerFunc, bearer, body string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	if bearer != "" {
		r.Header.Set("Authorization", "Bearer "+bearer)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i+1] != "" {
			r.Header.Set(headers[i], headers[i+1])
		}
	}
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

// mcpTestSend posts one message and reads the JSON-RPC answer.
func mcpTestSend(t *testing.T, h http.HandlerFunc, bearer, body string, headers ...string) mcpTestAnswer {
	t.Helper()
	a := mcpTestAnswer{ResponseRecorder: mcpTestRaw(h, bearer, body, headers...)}
	if a.Body.Len() > 0 {
		if err := json.Unmarshal(a.Body.Bytes(), &a); err != nil {
			t.Fatalf("%d %s: %v", a.Code, a.Body, err)
		}
	}
	return a
}

func mcpTestTool(name, args string) string {
	return `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"` + name + `","arguments":` + args + `}}`
}

func mcpTestMethod(name string) string { return `{"jsonrpc":"2.0","id":7,"method":"` + name + `"}` }

// mcpTestLog collects everything the package logs during a test.
type mcpTestLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *mcpTestLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *mcpTestLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func mcpTestLogs(t *testing.T) *mcpTestLog {
	l, old := &mcpTestLog{}, log.Writer()
	log.SetOutput(l)
	t.Cleanup(func() { log.SetOutput(old) })
	return l
}

func mcpTestRequest(bearer string, headers ...string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	r.Header.Set("Authorization", "Bearer "+bearer)
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	return r
}

func TestMCPPrincipalScopesFilled(t *testing.T) {
	g, n := mcpTestGateway(t)
	check := func(bearer string, s mcpSurface, via mcpVia, want ...string) {
		t.Helper()
		p, result := g.resolveMCPPrincipal(mcpTestRequest(bearer), s)
		slices.Sort(p.Scopes)
		slices.Sort(want)
		if result != mcpAuthOK || p.Via != via || !slices.Equal(p.Scopes, want) {
			t.Fatalf("%v: result %v, principal %+v, want scopes %v", via, result, p, want)
		}
		for _, c := range []string{capRead, capAct, capControl} {
			if p.can(c) != slices.Contains(want, c) {
				t.Fatalf("%v: can(%s) = %v", via, c, p.can(c))
			}
		}
	}
	for _, scopes := range [][]string{{capRead}, {capRead, capAct}, {capRead, capControl}, {capRead, capAct, capControl}} {
		plain, _ := mcpTestPAT(t, g, "alice", scopes...)
		check(plain, surfacePublic, viaPAT, scopes...)
	}
	check(n.issue("alice", nil), surfacePublic, viaOAuth, capRead, capAct, capControl)
	t.Setenv(envMCPControlScope, "commander:control")
	check(n.issue("alice", nil), surfacePublic, viaOAuth, capRead, capAct)
	check(n.issue("alice", map[string]any{"scope": "openid profile commander:control"}), surfacePublic, viaOAuth, capRead, capAct, capControl)
	t.Setenv(envMCPControlScope, "")

	read, pilot := token(), token()
	t.Setenv("NABU_MCP_READ_TOKEN", read)
	t.Setenv("NABU_MCP_PILOT_TOKEN", pilot)
	check(read, surfaceGrant, viaStaticRead, capRead)
	check(pilot, surfaceGrant, viaStaticPilot, capRead, capAct)
	for _, tok := range []string{read, pilot} { // the environment's tokens mean nothing in public mode
		if _, result := g.resolveMCPPrincipal(mcpTestRequest(tok), surfacePublic); result != mcpAuthInvalid {
			t.Fatal("a static token was accepted in public mode")
		}
	}
	t.Setenv("NABU_MCP_READ_TOKEN", g.admin)
	if _, ok := g.staticMCPPrincipal(g.admin); ok {
		t.Fatal("the administrator token was accepted as a read token")
	}
}

func TestMCPResolveAnonymous(t *testing.T) {
	g, n := mcpTestGateway(t)
	for _, v := range []string{"", "Bearer ", "Basic abc"} {
		r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		r.Header.Set("Authorization", v)
		if p, result := g.resolveMCPPrincipal(r, surfacePublic); result != mcpAuthAnonymous || p.Subject != "" {
			t.Fatalf("%q: %v %+v", v, result, p)
		}
	}
	if n.count() != 0 {
		t.Fatal("NabuAuth was asked about nothing")
	}
}

func TestMCPResolveOAuthClaims(t *testing.T) {
	g, n := mcpTestGateway(t)
	t.Setenv(envMCPClientIDs, cloudClient+", nabu-commander-claude")
	for name, c := range map[string]struct {
		changes map[string]any
		want    mcpAuthResult
	}{
		"as issued today":        {nil, mcpAuthOK},
		"bound to the resource":  {map[string]any{"aud": cloudResource}, mcpAuthOK},
		"audience list":          {map[string]any{"aud": []string{"https://other.example/", cloudResource}}, mcpAuthOK},
		"second listed client":   {map[string]any{"client_id": "nabu-commander-claude", "aud": "nabu-commander-claude"}, mcpAuthOK},
		"unlisted client":        {map[string]any{"client_id": "nabu-crm", "aud": "nabu-crm"}, mcpAuthInvalid},
		"unlisted, bound":        {map[string]any{"client_id": "nabu-crm", "aud": cloudResource}, mcpAuthInvalid},
		"audience of another":    {map[string]any{"aud": "nabu-commander-claude"}, mcpAuthInvalid},
		"client id among others": {map[string]any{"aud": []string{cloudClient, "nabu-crm"}}, mcpAuthInvalid},
		"no audience":            {map[string]any{"aud": nil}, mcpAuthInvalid},
		"inactive":               {map[string]any{"active": false}, mcpAuthInvalid},
		"expired":                {map[string]any{"exp": time.Now().Unix()}, mcpAuthInvalid},
		"identity token":         {map[string]any{"token_use": "id"}, mcpAuthInvalid},
		"no profile scope":       {map[string]any{"scope": "openid"}, mcpAuthInvalid},
		"no subject":             {map[string]any{"sub": ""}, mcpAuthInvalid},
		"a client as subject":    {map[string]any{"sub": "client:nabu"}, mcpAuthInvalid},
	} {
		p, result := g.resolveMCPPrincipal(mcpTestRequest(n.issue("alice", c.changes)), surfacePublic)
		if result != c.want || (result == mcpAuthOK) != (p.Subject == "alice") {
			t.Errorf("%s: result %v, principal %+v", name, result, p)
		}
	}
	for _, short := range []string{"short", strings.Repeat("x", mcpBearerMax+1)} {
		before := n.count()
		if _, result := g.resolveMCPPrincipal(mcpTestRequest(short), surfacePublic); result != mcpAuthInvalid || n.count() != before {
			t.Error("a bearer of an impossible length was not refused at once")
		}
	}
}

func TestMCPIntrospectionCache(t *testing.T) {
	g, n := mcpTestGateway(t)
	bearer := n.issue("alice", nil)
	for range 3 {
		if p, result := g.resolveMCPPrincipal(mcpTestRequest(bearer), surfacePublic); result != mcpAuthOK || p.Subject != "alice" {
			t.Fatal(result, p)
		}
	}
	if n.count() != 1 {
		t.Fatalf("NabuAuth was asked %d times", n.count())
	}
	sso.allowed["bob"] = true // alice may no longer use this server
	if _, result := g.resolveMCPPrincipal(mcpTestRequest(bearer), surfacePublic); result != mcpAuthInvalid {
		t.Fatal("the cache overruled the list of allowed accounts")
	}

	var c mcpIntrospectionCache
	now := time.Now()
	c.put("long", mcpPrincipal{Expires: now.Add(time.Hour)}, now)
	c.put("short", mcpPrincipal{Expires: now.Add(5 * time.Second)}, now)
	for _, x := range []struct {
		key   string
		after time.Duration
		want  bool
	}{{"long", 29 * time.Second, true}, {"long", 30 * time.Second, false}, {"short", 4 * time.Second, true}, {"short", 5 * time.Second, false}} {
		if _, ok := c.get(x.key, now.Add(x.after)); ok != x.want {
			t.Errorf("%s after %v: %v", x.key, x.after, ok)
		}
	}
	for range mcpSeenMax + 10 {
		c.put(token(), mcpPrincipal{Expires: now.Add(time.Hour)}, now)
	}
	if len(c.m) > mcpSeenMax {
		t.Fatalf("the cache grew to %d entries", len(c.m))
	}
}

func TestMCPNabuAuthOutage(t *testing.T) {
	g, n := mcpTestGateway(t)
	valid := n.issue("alice", nil)
	for _, broken := range []func(){func() { n.down = true }, func() { n.down, n.status = false, 502 }, func() { n.status = 429 }} {
		broken()
		for range mcpFailLimit + 1 { // an outage is nobody's failed sign-in
			for _, body := range []string{mcpTestTool("device_status", "{}"), mcpTestMethod("initialize")} {
				a := mcpTestSend(t, g.publicCloudMCP, valid, body, "X-Real-IP", "203.0.113.9")
				if a.Code != 503 || a.Header().Get("Retry-After") != "5" || a.Error.Code != -32603 || a.Header().Get("Cache-Control") != "no-store" {
					t.Fatal(a.Code, a.Header(), a.Body)
				}
			}
		}
	}
	n.status = 0
	if a := mcpTestSend(t, g.publicCloudMCP, valid, mcpTestTool("device_status", "{}"), "X-Real-IP", "203.0.113.9"); a.Code != 200 || !strings.Contains(a.text(), "Alice laptop") {
		t.Fatal("the token does not work after the outage", a.Code, a.Body)
	}
}

func TestMCPPrincipalClaims(t *testing.T) {
	now := time.Now()
	oauth := mcpPrincipal{Subject: "alice", Via: viaOAuth, ClientID: cloudClient, Audience: cloudResource, OAuthScope: "openid x", Scopes: []string{capRead, capAct}, Expires: now.Add(time.Hour)}
	if c := oauth.claims(); !c.valid(now) || c.Subject != "alice" || c.Scope != "openid x" || c.Exp != oauth.Expires.Unix() {
		t.Fatalf("%+v", c)
	}
	for _, x := range []struct {
		scopes []string
		want   string
	}{{[]string{capRead}, "openid profile"}, {[]string{capRead, capControl}, "openid profile"}, {[]string{capRead, capAct}, "openid profile commander:control"}} {
		if c := (mcpPrincipal{Subject: "alice", Via: viaPAT, Scopes: x.scopes}).claims(); !c.valid(now) || c.Scope != x.want {
			t.Fatalf("%v: %+v", x.scopes, c)
		}
	}
}
