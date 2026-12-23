#!/usr/bin/env python3
"""Sign Android OTA metadata with an offline P-256 key. Never commit private keys."""
import argparse, base64, hashlib, json, pathlib, re, subprocess, time
p=argparse.ArgumentParser()
p.add_argument("--apk",required=True,type=pathlib.Path)
p.add_argument("--key",required=True,type=pathlib.Path)
p.add_argument("--version",required=True)
p.add_argument("--version-code",required=True,type=int)
p.add_argument("--tag",required=True)
p.add_argument("--output",type=pathlib.Path,required=True)
a=p.parse_args()
assert re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+",a.version)
assert re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+",a.tag)
assert re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9._-]{0,100}\.apk",a.apk.name)
assert 0<a.version_code<=2147483647 and 0<a.apk.stat().st_size<=64*1024*1024
digest=hashlib.sha256()
with a.apk.open("rb") as f:
    for chunk in iter(lambda:f.read(65536),b""):digest.update(chunk)
manifest={"package":"com.nabuxai.commander.android","version":a.version,"version_code":a.version_code,"tag":a.tag,"asset":a.apk.name,"size":a.apk.stat().st_size,"sha256":digest.hexdigest(),"expires_epoch":int(time.time())+7*86400}
raw=json.dumps(manifest,separators=(",",":"),sort_keys=True).encode()
signature=subprocess.run(["openssl","dgst","-sha256","-sign",str(a.key)],input=raw,check=True,stdout=subprocess.PIPE).stdout
a.output.write_text(json.dumps({"payload":base64.b64encode(raw).decode(),"signature":base64.b64encode(signature).decode()})+"\n")
