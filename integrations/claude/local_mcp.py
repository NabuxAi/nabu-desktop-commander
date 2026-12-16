#!/usr/bin/env python3
"""Read-only local MCP bridge for desktop clients; credentials remain on the Mac."""
import json, pathlib, sys, urllib.request, urllib.error
URL="http://127.0.0.1:8791/mcp"
KEY=pathlib.Path.home()/"Library/Application Support/NabuCommander/local-mcp-read-token"
TOOL={"name":"device_status","description":"Read enrolled device online status from the local Nabu Commander gateway.","inputSchema":{"type":"object","properties":{},"additionalProperties":False},"annotations":{"readOnlyHint":True,"destructiveHint":False}}
class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self,*args,**kwargs): return None
def handle(q):
    if not isinstance(q,dict) or q.get("jsonrpc")!="2.0": return {"jsonrpc":"2.0","id":None,"error":{"code":-32600,"message":"Invalid request"}}
    if q.get("id") is None: return None
    r={"jsonrpc":"2.0","id":q["id"]}; p=q.get("params") or {}; m=q.get("method")
    if m=="initialize":
        v=p.get("protocolVersion","2025-03-26")
        r["result"]={"protocolVersion":v if v in ("2024-11-05","2025-03-26","2025-06-18","2025-11-25") else "2025-03-26","capabilities":{"tools":{}},"serverInfo":{"name":"nabu-commander-local","version":"0.1.0"}}
    elif m=="ping":r["result"]={}
    elif m=="tools/list":r["result"]={"tools":[TOOL]}
    elif m=="tools/call" and p.get("name")=="device_status" and p.get("arguments",{})=={}:
        try:
            token=KEY.read_text().strip()
            if len(token)<32: raise ValueError("missing token")
            req=urllib.request.Request(URL,data=json.dumps(q).encode(),headers={"Authorization":"Bearer "+token,"Content-Type":"application/json"},method="POST")
            with urllib.request.build_opener(NoRedirect()).open(req,timeout=5) as resp: data=json.loads(resp.read(1048576))
            r["result"]=data["result"]
        except (OSError,ValueError,KeyError,urllib.error.URLError):
            r["result"]={"isError":True,"content":[{"type":"text","text":"Local Commander gateway unavailable. Check the Mac app. No operation executed."}]}
    else:r["error"]={"code":-32601,"message":"Unsupported method or tool"}
    return r
for line in sys.stdin:
    try: r=handle(json.loads(line))
    except (ValueError,TypeError,AttributeError):r={"jsonrpc":"2.0","id":None,"error":{"code":-32700,"message":"Invalid request"}}
    if r is not None: print(json.dumps(r),flush=True)
