package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// The local stdio client can only submit marks to an explicitly active Ink
// overlay owned by its OS user. It never uses an enrollment or an admin token.
func inkTool() map[string]any {
	choice := func(names ...string) any { return map[string]any{"type": "string", "enum": names} }
	coord := map[string]any{"type": "integer", "minimum": 0, "maximum": 1000, "default": 500}
	colors := choice("red", "blue", "green", "yellow", "purple", "white", "orange", "pink", "teal", "black", "brown", "gray")
	props := map[string]any{
		"shape": choice("circle", "box", "arrow", "line", "heart", "star", "house", "sun", "flower", "tree", "smile", "alien", "clear"),
		"color": colors, "fill": colors, "x": coord, "y": coord,
		"size": choice("small", "medium", "large"),
	}
	return map[string]any{"name": "draw", "description": "Draw a temporary mark on the primary screen with Nabu Pilot MCP drawing enabled locally. Coordinates 0 to 1000 from top left. Defaults to a red outline, centered, medium. Set fill to an interior color for a closed shape. Clear only removes remote marks.", "inputSchema": map[string]any{"type": "object", "properties": props, "required": []string{"shape"}, "additionalProperties": false}}
}

func parseInkTool(raw json.RawMessage) (string, error) {
	var params struct {
		Name      string
		Arguments map[string]json.RawMessage
	}
	invalid := errors.New("expected draw with one valid shape, optional color, x, y, size and fill")
	if json.Unmarshal(raw, &params) != nil || params.Name != "draw" {
		return "", invalid
	}
	var shape, fill string
	color, size, x, y := "red", "medium", 500, 500
	args := map[string]any{"shape": &shape, "fill": &fill, "color": &color, "size": &size, "x": &x, "y": &y}
	for k, v := range params.Arguments {
		ptr, ok := args[k]
		if !ok || string(v) == "null" || json.Unmarshal(v, ptr) != nil {
			return "", invalid
		}
	}
	for _, field := range []string{shape, color, size, fill} {
		if strings.ContainsAny(field, " \t\r\n") {
			return "", invalid
		}
	}
	if shape == "clear" && len(params.Arguments) == 1 {
		return "clear", nil
	}
	command := fmt.Sprintf("%s %s %d %d %s", shape, color, x, y, size)
	if _, exists := params.Arguments["fill"]; exists {
		if fill == "" {
			return "", invalid
		}
		command += " " + fill
	}
	if !inkPattern.MatchString(command) {
		return "", invalid
	}
	return command, nil
}

func inkStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	scan := bufio.NewScanner(in)
	enc := json.NewEncoder(out)
	for scan.Scan() {
		if len(scan.Bytes()) == 0 {
			continue
		}
		var q rpcRequest
		resp := map[string]any{"jsonrpc": "2.0", "id": nil}
		fail := func(code int, msg string) { resp["error"] = map[string]any{"code": code, "message": msg} }
		if json.Unmarshal(scan.Bytes(), &q) != nil {
			fail(-32700, "parse error")
		} else if q.JSONRPC != "2.0" || q.Method == "" {
			fail(-32600, "invalid request")
		} else if len(q.ID) == 0 || string(q.ID) == "null" {
			continue
		} else {
			resp["id"] = q.ID
			switch q.Method {
			case "initialize":
				var init struct{ ProtocolVersion string }
				_ = json.Unmarshal(q.Params, &init)
				switch init.ProtocolVersion {
				case "2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25":
				default:
					init.ProtocolVersion = "2025-11-25"
				}
				resp["result"] = map[string]any{"protocolVersion": init.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "nabu-ink", "version": version}}
			case "ping":
				resp["result"] = map[string]any{}
			case "tools/list":
				resp["result"] = map[string]any{"tools": []any{inkTool()}}
			case "tools/call":
				path, err := parseInkTool(q.Params)
				if err != nil {
					fail(-32602, err.Error())
					break
				}
				res := inkJob(ctx, &Job{Operation: "draw", Path: path, Created: time.Now()}, Config{AllowScreenDraw: true})
				msg := res.Stdout
				if res.ExitCode != 0 {
					msg = res.Error
				}
				resp["result"] = map[string]any{"isError": res.ExitCode != 0, "content": []map[string]string{{"type": "text", "text": msg}}}
			default:
				fail(-32601, "method not found")
			}
		}
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return scan.Err()
}
