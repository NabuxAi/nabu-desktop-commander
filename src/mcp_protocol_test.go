package main

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mcpTestInitialize(version string) string {
	return `{"jsonrpc":"2.0","id":7,"method":"initialize","params":{"protocolVersion":"` + version + `"}}`
}

func TestMCPNegotiateVersion(t *testing.T) {
	for _, fallback := range []string{mcpHTTPFallback, mcpStaticFallback, mcpStdioFallback} {
		for _, v := range mcpHTTPVersions {
			if got := negotiateMCPVersion(v, mcpHTTPVersions, fallback); got != v {
				t.Errorf("%s: %s", v, got)
			}
		}
		for _, v := range []string{"", "2024-11-05", "2026-07-28", "latest"} {
			if got := negotiateMCPVersion(v, mcpHTTPVersions, fallback); got != fallback {
				t.Errorf("%q: %s, want %s", v, got, fallback)
			}
		}
	}
	for _, params := range []string{"", "null", "[]", `{"protocolVersion":7}`} {
		b, _ := json.Marshal(mcpInitializeResult(json.RawMessage(params), mcpHTTPFallback, "x"))
		want := `{"capabilities":{"tools":{}},"protocolVersion":"2025-06-18","serverInfo":{"name":"x","version":"` + version + `"}}`
		if string(b) != want {
			t.Errorf("%q: %s", params, b)
		}
	}
}

// The three HTTP entrances and the local command answer initialize through the same function.
func TestMCPEveryEntranceNegotiates(t *testing.T) {
	g, _ := mcpTestGateway(t)
	static := token()
	t.Setenv("NABU_MCP_READ_TOKEN", static)
	for _, x := range []struct {
		name, bearer, fallback string
		handler                http.HandlerFunc
	}{{"public", "", mcpHTTPFallback, g.publicCloudMCP}, {"grant", "", mcpHTTPFallback, g.mcpHTTP}, {"static", static, mcpStaticFallback, g.mcpHTTP}} {
		for _, v := range append([]string{"2026-07-28"}, mcpHTTPVersions...) {
			want := negotiateMCPVersion(v, mcpHTTPVersions, x.fallback)
			if a := mcpTestSend(t, x.handler, x.bearer, mcpTestInitialize(v)); a.Code != 200 || a.Result.ProtocolVersion != want {
				t.Errorf("%s, %s: %d %s", x.name, v, a.Code, a.Body)
			}
		}
	}
}

func TestMCPStdioInitialize(t *testing.T) {
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in"), filepath.Join(dir, "out")
	asked := []string{"2025-11-25", "2025-03-26", "2024-11-05", "2026-07-28"}
	lines := ""
	for _, v := range asked {
		lines += mcpTestInitialize(v) + "\n"
	}
	if err := os.WriteFile(in, []byte(lines), 0600); err != nil {
		t.Fatal(err)
	}
	stdin, err := os.Open(in)
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	stdout, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer stdout.Close()
	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = stdin, stdout
	defer func() { os.Stdin, os.Stdout = oldIn, oldOut }()
	t.Setenv("NABULINK_ADMIN_TOKEN", token())
	if err := mcp(nil); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	scan := bufio.NewScanner(strings.NewReader(string(b)))
	for _, v := range asked {
		var a mcpTestAnswer
		if !scan.Scan() || json.Unmarshal(scan.Bytes(), &a) != nil || a.Result.ProtocolVersion != negotiateMCPVersion(v, mcpHTTPVersions, mcpStdioFallback) {
			t.Fatalf("%s: %s", v, scan.Text())
		}
	}
}

func TestMCPVersionHeader(t *testing.T) {
	g, _ := mcpTestGateway(t)
	static := token()
	t.Setenv("NABU_MCP_READ_TOKEN", static)
	list := mcpTestMethod("tools/list")
	for name, send := range map[string]func(body, header string) mcpTestAnswer{
		"public": func(b, v string) mcpTestAnswer {
			return mcpTestSend(t, g.publicCloudMCP, "", b, "MCP-Protocol-Version", v)
		},
		"grant": func(b, v string) mcpTestAnswer { return mcpTestSend(t, g.mcpHTTP, "", b, "MCP-Protocol-Version", v) },
		"static": func(b, v string) mcpTestAnswer {
			return mcpTestSend(t, g.mcpHTTP, static, b, "MCP-Protocol-Version", v)
		},
	} {
		for _, v := range append([]string{""}, mcpHTTPVersions...) {
			if a := send(list, v); a.Code != 200 {
				t.Errorf("%s, header %q: %d", name, v, a.Code)
			}
		}
		if a := send(mcpTestInitialize("2025-11-25"), "2026-07-28"); a.Code != 200 {
			t.Errorf("%s: initialize must ignore the header: %d", name, a.Code)
		}
		r := mcpTestRaw(map[string]http.HandlerFunc{"public": g.publicCloudMCP, "grant": g.mcpHTTP, "static": g.mcpHTTP}[name],
			map[string]string{"static": static}[name], list, "MCP-Protocol-Version", "2026-07-28")
		if r.Code != 400 || !strings.Contains(r.Body.String(), `"supported":["2025-03-26","2025-06-18","2025-11-25"]`) || strings.Contains(r.Body.String(), "jsonrpc") {
			t.Errorf("%s: %d %s", name, r.Code, r.Body)
		}
	}
	t.Setenv(envMCPLegacyLenient, "1")
	if a := mcpTestSend(t, g.publicCloudMCP, "", list, "MCP-Protocol-Version", "2026-07-28"); a.Code != 200 {
		t.Error("the way back to 0.6 still checks the header", a.Code)
	}
}
