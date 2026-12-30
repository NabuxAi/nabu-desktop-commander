package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func mcp(args []string) error {
	f := flag.NewFlagSet("mcp", flag.ContinueOnError)
	server := f.String("server", "http://127.0.0.1:8787", "gateway URL")
	writeAllowed := f.Bool("enable-jobs", false, "explicitly allow queuing device operations")
	yolo := f.Bool("yolo", false, "non-interactive operations on an explicitly selected enrolled device")
	device := f.String("device", "", "device ID required with --yolo")
	if e := f.Parse(args); e != nil {
		return e
	}
	if *yolo {
		if *device == "" || strings.ContainsAny(*device, "/\\") {
			return errors.New("--yolo requires --device with an enrolled device ID")
		}
		*writeAllowed = true
	}
	secret := os.Getenv("NABULINK_ADMIN_TOKEN")
	if len(secret) < 32 {
		return errors.New("set NABULINK_ADMIN_TOKEN")
	}
	c, e := newClient(*server, "", secret)
	if e != nil {
		return e
	}
	prop := func(t string) map[string]any { return map[string]any{"type": t} }
	schema := func(p map[string]any, required ...string) map[string]any {
		if required == nil {
			required = []string{}
		}
		return map[string]any{"type": "object", "properties": p, "required": required, "additionalProperties": false}
	}
	tool := func(n, d string, s any) map[string]any {
		return map[string]any{"name": n, "description": d, "inputSchema": s}
	}
	tools := []map[string]any{tool("list_devices", "List authorized devices and online status", schema(map[string]any{})), tool("list_jobs", "List recent operation history", schema(map[string]any{})), tool("get_job", "Get operation result", schema(map[string]any{"job_id": prop("string")}, "job_id"))}
	if *writeAllowed {
		tools = append(tools, tool("queue_operation", "Queue a command or read-only file operation on an explicitly enrolled device. Requires local device permission. Use only authorized workspaces.", schema(map[string]any{"device_id": prop("string"), "operation": map[string]any{"type": "string", "enum": []string{"exec", "list", "read"}}, "argv": map[string]any{"type": "array", "items": prop("string")}, "cwd": prop("string"), "path": prop("string"), "timeout_seconds": prop("integer")}, "device_id", "operation", "timeout_seconds")), tool("cancel_queued_job", "Cancel a queued operation, not a running process", schema(map[string]any{"job_id": prop("string")}, "job_id")))
	}
	if *writeAllowed {
		tools = append(tools, quizReelTool(schema))
	}
	scan := bufio.NewScanner(os.Stdin)
	scan.Buffer(make([]byte, 4096), maxBody)
	out := json.NewEncoder(os.Stdout)
	for scan.Scan() {
		var req rpcRequest
		if e := json.Unmarshal(scan.Bytes(), &req); e != nil {
			out.Encode(map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "parse error"}})
			continue
		}
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}
		resp := map[string]any{"jsonrpc": "2.0", "id": req.ID}
		var result any
		var rpcErr any
		switch req.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			json.Unmarshal(req.Params, &p)
			v := "2024-11-05"
			if p.ProtocolVersion == "2025-03-26" || p.ProtocolVersion == "2025-06-18" || p.ProtocolVersion == "2025-11-25" {
				v = p.ProtocolVersion
			}
			result = map[string]any{"protocolVersion": v, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "nabu-desktop-commander", "version": version}}
		case "ping":
			result = map[string]any{}
		case "tools/list":
			result = map[string]any{"tools": tools}
		case "tools/call":
			var p struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			err := json.Unmarshal(req.Params, &p)
			var data any
			method, path := "GET", ""
			var body any
			if err == nil {
				switch p.Name {
				case "list_devices":
					path = "/v1/devices"
				case "list_jobs":
					path = "/v1/jobs"
				case "get_job", "cancel_queued_job":
					id, _ := p.Arguments["job_id"].(string)
					if id == "" || strings.ContainsAny(id, "/\\") {
						err = errors.New("invalid job id")
						break
					}
					path = "/v1/jobs/" + url.PathEscape(id)
					if p.Name == "cancel_queued_job" {
						if !*writeAllowed {
							err = errors.New("job operations disabled")
							break
						}
						if *yolo {
							var j Job
							ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
							err = c.call(ctx, "GET", path, nil, &j)
							cancel()
							if err != nil {
								break
							}
							if j.DeviceID != *device {
								err = errors.New("job outside YOLO scope")
								break
							}
						}
						method = "POST"
						path += "/cancel"
					}
				case "queue_operation":
					if !*writeAllowed {
						err = errors.New("job operations disabled")
						break
					}
					if *yolo && p.Arguments["device_id"] != *device {
						err = errors.New("device outside YOLO scope")
						break
					}
					method = "POST"
					path = "/v1/jobs"
					body = p.Arguments
				case "render_quiz_reel":
					if !*writeAllowed {
						err = errors.New("job operations disabled")
						break
					}
					if *yolo && p.Arguments["device_id"] != *device {
						err = errors.New("device outside YOLO scope")
						break
					}
					method, path = "POST", "/v1/jobs"
					body, err = quizReelJob(p.Arguments)
				default:
					err = errors.New("unknown tool")
				}
			}
			if err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				err = c.call(ctx, method, path, body, &data)
				cancel()
			}
			message := ""
			if err != nil {
				message = err.Error()
			} else {
				b, _ := json.MarshalIndent(data, "", "  ")
				message = string(b)
			}
			result = map[string]any{"content": []map[string]string{{"type": "text", "text": message}}, "isError": err != nil}
		default:
			rpcErr = map[string]any{"code": -32601, "message": fmt.Sprintf("method not found: %s", req.Method)}
		}
		if rpcErr != nil {
			resp["error"] = rpcErr
		} else {
			resp["result"] = result
		}
		if e := out.Encode(resp); e != nil {
			return e
		}
	}
	return scan.Err()
}
