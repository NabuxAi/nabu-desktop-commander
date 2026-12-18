#!/usr/bin/env python3
"""Explicit operator-only NabuCRM task submission; no browser contents or secrets."""
import argparse
import json
import os
import re
import urllib.request

JOB = re.compile(r"[a-f0-9]{24}")
ACTIONS = {"qa", "scenario", "lighthouse"}
STATUSES = {"completed", "failed"}
MAX_REPORT = 64 * 1024

class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None

def validate_check(report):
    if not isinstance(report, dict):
        raise ValueError("check must be an object")
    job, action, status = (report.get(x) for x in ("request_id", "action", "status"))
    if not isinstance(job, str) or not JOB.fullmatch(job):
        raise ValueError("invalid request ID")
    if not isinstance(action, str) or action not in ACTIONS or not isinstance(status, str) or status not in STATUSES:
        raise ValueError("only completed or failed QA requests")
    return job, action, status

def build_payload(report):
    if not isinstance(report, dict):
        raise ValueError("report must be an object")
    if report.get("version") == 2 and report.get("action") == "multi_site_qa":
        checks = report.get("checks")
        if not isinstance(checks, list) or not 1 <= len(checks) <= 5:
            raise ValueError("batch requires 1–5 terminal checks")
        rows = [validate_check(check) for check in checks]
        ids = [row[0] for row in rows]
        if len(set(ids)) != len(ids):
            raise ValueError("duplicate request ID")
        failed = sum(row[2] == "failed" for row in rows)
        summary = "; ".join(f"{job}: {status}" for job, _, status in rows)
        return {
            "title": f"Browser QA batch: {ids[0]}",
            "description": f"{len(rows)} executed site checks, {failed} failed. {summary}. Review in the owning Commander workspace. No hostnames, URLs or website content attached.",
            "priority": "high" if failed else "normal",
        }
    job, action, status = validate_check(report)
    return {
        "title": f"Browser QA review: {job}",
        "description": f"Commander request {job}; action {action}; execution status {status}. Review results in the owning Commander workspace. No website content attached.",
        "priority": "high" if status == "failed" else "normal",
    }

def submit_payload(payload, business, project, token, opener=None):
    if min(business, project) < 1:
        raise ValueError("positive IDs required")
    if not token.startswith("nbdir_") or any(c.isspace() for c in token):
        raise ValueError("set a business-scoped NabuOS write token")
    url = f"https://os.nabuxai.com/api/os/v1/projects/{project}/tasks"
    req = urllib.request.Request(url, data=json.dumps(payload).encode(), headers={
        "Authorization": "Bearer " + token,
        "X-Business-Id": str(business),
        "Accept": "application/json",
        "Content-Type": "application/json",
    }, method="POST")
    # Never follow redirects with a write credential; no automatic retries.
    with (opener or urllib.request.build_opener(NoRedirect())).open(req, timeout=15) as response:
        if response.status != 201:
            raise RuntimeError("unexpected CRM status; verify the board before retrying")
        result = response.read(MAX_REPORT + 1)
        if len(result) > MAX_REPORT:
            raise RuntimeError("CRM response too large; verify the board")
        task = json.loads(result)["data"]["id"]
        if type(task) not in (int, str) or not str(task).isdigit() or int(task) < 1:
            raise RuntimeError("invalid task ID; verify the board")
        return int(task)

def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("report")
    parser.add_argument("--business", type=int, required=True)
    parser.add_argument("--project", type=int, required=True)
    parser.add_argument("--submit", action="store_true")
    a = parser.parse_args()
    if min(a.business, a.project) < 1:
        parser.error("positive IDs required")
    try:
        with open(a.report, "rb") as file:
            raw = file.read(MAX_REPORT + 1)
        if len(raw) > MAX_REPORT:
            raise ValueError("report too large")
        payload = build_payload(json.loads(raw))
        if not a.submit:
            print(json.dumps(payload, indent=2))
            return
        task = submit_payload(payload, a.business, a.project, os.environ.get("NABU_CRM_OS_TOKEN", ""))
    except (ValueError, OSError, RuntimeError, KeyError, TypeError) as error:
        # Never dump HTTP body, headers or credentials; unknown POST outcome is not retried.
        parser.exit(1, f"CRM report rejected or submission failed ({type(error).__name__}). Verify the board before retrying.\n")
    print(f"Created task {task}. Do not resubmit without checking the board.")

if __name__ == "__main__":
    main()
