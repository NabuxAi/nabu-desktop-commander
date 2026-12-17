#!/usr/bin/env python3
"""Explicit operator-only NabuCRM task submission; no browser contents or secrets in payload."""
import argparse
import json
import os
import re
import urllib.request

class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None

def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("report")
    parser.add_argument("--business", type=int, required=True)
    parser.add_argument("--project", type=int, required=True)
    parser.add_argument("--submit", action="store_true")
    a = parser.parse_args()
    if min(a.business, a.project) < 1:
        parser.error("positive IDs required")
    with open(a.report, encoding="utf-8") as f:
        report = json.load(f)
    job = report.get("request_id", "")
    if not isinstance(job,str) or not re.fullmatch(r"[a-f0-9]{24}", job):
        parser.error("invalid request ID")
    action = report.get("action")
    status = report.get("status")
    if action not in ("qa","scenario","lighthouse") or status not in ("completed","failed"):
        parser.error("only completed or failed QA requests")
    payload = {"title": f"Browser QA review: {job}", "description": f"Commander request {job}; action {action}; execution status {status}. Review results in the owning Commander workspace. No website content attached.", "priority": "high" if status == "failed" else "normal"}
    if not a.submit:
        print(json.dumps(payload,indent=2))
        return
    token = os.environ.get("NABU_CRM_OS_TOKEN","")
    if not token.startswith("nbdir_"):
        parser.error("set a business-scoped NabuOS write token")
    url = f"https://os.nabuxai.com/api/os/v1/projects/{a.project}/tasks"
    req = urllib.request.Request(url, data=json.dumps(payload).encode(), headers={"Authorization":"Bearer "+token,"X-Business-Id":str(a.business),"Accept":"application/json","Content-Type":"application/json"}, method="POST")
    with urllib.request.build_opener(NoRedirect()).open(req,timeout=15) as response:
        if response.status != 201:
            raise RuntimeError("unexpected CRM status")
        task = json.load(response)["data"]["id"]
        print(f"Created task {int(task)}. Do not resubmit without checking the board.")
if __name__ == "__main__":
    main()
