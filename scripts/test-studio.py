"""Exercise the actual executable, both MCP transports and optional Blender."""
import argparse
from contextlib import ExitStack
import hashlib
import json
import os
from pathlib import Path
import secrets
import shutil
import subprocess
import sys
import tempfile


def check(ok, what):
    if not ok:
        raise RuntimeError(what)


def contents(result):
    return json.loads(result["content"][0]["text"])


def run(cli, work, scene, require_blender, skip_blender):
    env = dict(os.environ, HOME=str(work), XDG_CONFIG_HOME=str(work))
    directory = work / "NabuCommander/Studio"
    blender = Path("/usr/bin/blender")
    if sys.platform == "darwin":
        directory = work / "Library/Application Support/NabuCommander/Studio"
        blender = Path("/Applications/Blender.app/Contents/MacOS/Blender")
    report = {"platform": sys.platform, "blender": "skipped"}
    local = ["--stdio", cli, "--", "studio", "--allow", "checks,notes"]
    def call(target, tool="", **args):
        opt = ["--tool", tool] if tool else []
        value = subprocess.run([cli, "mcp-client", *opt, *target], env=env,
                               text=True, capture_output=True, timeout=90, input=json.dumps(args))
        check(value.returncode == 0, value.stderr)
        return json.loads(value.stdout)

    report["stdio"] = call(local)
    report["utc"] = contents(call(local, "date"))["value"]
    start = "Nabu MCP test"
    first = contents(call(local, "create_note", text=start))
    path = directory / first["file"]
    check(path.read_text() == start and hashlib.sha256(path.read_bytes()).hexdigest() == first["sha256"], "create")
    finish = "ویرایش شد — Nabu MCP"
    with ExitStack() as stack:
        def start_server(caps, *extra):
            env["NABU_STUDIO_TOKEN"] = secrets.token_hex(32)
            process = subprocess.Popen([cli, "studio", "--allow", caps, "--listen", "127.0.0.1:0", *extra],
                                       stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                                       stderr=subprocess.PIPE, text=True, env=env)
            stack.enter_context(process)
            stack.callback(process.terminate)
            msg = process.stderr.readline()
            check(msg.startswith("Nabu Studio http://127.0.0.1:"), msg)
            env["NABU_STUDIO_PEER_TOKEN"] = env.pop("NABU_STUDIO_TOKEN")
            env["NABU_STUDIO_PEER_URL"] = msg.split()[-1]
            return ["--http", env["NABU_STUDIO_PEER_URL"]]
        downstream = start_server("checks,notes,blender")
        report["http"] = call(downstream)
        update = dict(note=first["note"], expected_sha256=first["sha256"], text=finish)
        second = contents(call(downstream, "edit_note", **update))
        check(path.read_text() == finish and hashlib.sha256(path.read_bytes()).hexdigest() == second["sha256"], "edit")
        report["note"] = dict(created_sha256=first["sha256"], edited_sha256=second["sha256"], readback=True)
        bad = subprocess.run([cli, "mcp-client", "--tool", "edit_note", *local], text=True, input=json.dumps(update),
                             capture_output=True, env=env, timeout=10)
        check(bad.returncode != 0 and path.read_text() == finish, "stale update must fail")
        report["stale_rejected"] = True
        front = start_server("peer", "--peer", downstream[-1])
        report["via_peer"] = contents(call(front, "peer_tools"))["tools"]
        check(report["via_peer"] == report["http"], "peer discovery mismatch")
        if skip_blender or not blender.exists():
            check(not require_blender, "Blender required")
            return report
        response = contents(call(front, "peer_scene", shape="torus", color="#814BFC"))
        result = contents(json.loads(response["value"]))
        file = directory / result["file"]
        check(file.stat().st_size == result["bytes"], "missing scene")
        probe = """import bpy
obj, = bpy.context.scene.objects
assert obj.name == "Nabu Torus" and obj.type == 'MESH' and len(obj.data.vertices)>100
assert obj.active_material.name == "Nabu #814BFC"
color = obj.active_material.node_tree.nodes.get("Principled BSDF").inputs["Base Color"].default_value
assert all(abs(color[i]-(((v/255+.055)/1.055)**2.4)) < 1e-5 for i,v in enumerate((129,75,252)))
print('NABU_READBACK_OK')
"""
        result = subprocess.run([blender, "--background", "--factory-startup", "--disable-autoexec", file,
                                 "--python-exit-code", "1", "--python-expr", probe], timeout=90,
                                capture_output=True, text=True, env=env)
        check(result.returncode == 0 and "NABU_READBACK_OK" in result.stdout, "Blender readback")
        report["blender"] = dict(route="MCP HTTP → Nabu peer → MCP HTTP → Blender",
                                 object="Nabu Torus", color="#814BFC", size=file.stat().st_size,
                                 verified_by_reopening=True, sha256=hashlib.sha256(file.read_bytes()).hexdigest())
        if scene:
            with scene.open("xb") as dest, file.open("rb") as source:
                shutil.copyfileobj(source, dest)
    return report


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("binary", type=Path)
    p.add_argument("--scene", type=Path)
    mode = p.add_mutually_exclusive_group()
    mode.add_argument("--require-blender", action="store_true")
    mode.add_argument("--skip-blender", action="store_true")
    args = p.parse_args()
    with tempfile.TemporaryDirectory() as tmp:
        print(json.dumps(run(str(args.binary.resolve()), Path(tmp).resolve(), args.scene, args.require_blender, args.skip_blender),
                         indent=2, ensure_ascii=False))
