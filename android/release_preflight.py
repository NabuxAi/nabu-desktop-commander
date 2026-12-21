#!/usr/bin/env python3
"""Fail-closed preflight for direct Android releases; does not publish or store keys."""
import argparse
import base64
import hashlib
import json
import pathlib
import re
import subprocess
import tempfile
import time

PACKAGE = 'com.nabuxai.commander.android'
MAX_APK = 64 * 1024 * 1024

def require(condition, reason):
    if not condition:
        raise ValueError(reason)

def run(*argv, data=None):
    return subprocess.run(argv, input=data, stdout=subprocess.PIPE,
                          stderr=subprocess.PIPE, check=True, timeout=90).stdout

def inspect_apk(apk, aapt, apksigner, version, code, previous, expected_cert):
    require(0 < apk.stat().st_size <= MAX_APK, 'Invalid APK size')
    require(re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9._-]{0,100}\.apk', apk.name), 'Invalid asset name')
    require(re.fullmatch(r'(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)', version), 'Invalid version')
    require(0 < previous < code <= 2147483647, 'Version code must increase')
    require(re.fullmatch(r'[a-f0-9]{64}', expected_cert), 'Expected production certificate SHA-256 required')
    badging = run(aapt, 'dump', 'badging', str(apk)).decode()
    line = next((l for l in badging.splitlines() if l.startswith('package: ')), '')
    props = dict(re.findall(r"(\w+)='([^']*)'", line))
    require(props.get('name') == PACKAGE and props.get('versionCode') == str(code) and props.get('versionName') == version, 'APK package or version mismatch')
    require(not any(l.startswith(('application-debuggable', 'application-testOnly')) for l in badging.splitlines()), 'Debug or test-only APK')
    verified = run(apksigner, 'verify', '--verbose', '--print-certs', str(apk)).decode()
    certs = re.findall(r'^Signer #\d+ certificate SHA-256 digest: ([A-Fa-f0-9]{64})\s*$', verified, re.M)
    require(len(certs) == 1 and certs[0].lower() == expected_cert, 'Unexpected APK signer')
    require(re.search(r'^Verified using v[23] scheme.*: true\s*$', verified, re.M), 'APK signature v2/v3 required')

def make_manifest(apk, key, pinned_key, version, code, tag, output):
    require(tag == 'v' + version, 'Release tag/version mismatch')
    require(not output.exists(), 'Refusing to overwrite manifest')
    require(output.resolve() not in (apk.resolve(), key.resolve()), 'Output must be separate')
    pub = run('openssl', 'pkey', '-in', str(key), '-pubout', '-outform', 'DER')
    require(base64.b64encode(pub).decode() == pinned_key, 'Metadata key does not match pinned public key')
    info = run('openssl', 'pkey', '-pubin', '-inform', 'DER', '-text', '-noout', data=pub).decode()
    require('prime256v1' in info or 'NIST CURVE: P-256' in info, 'Metadata key must be P-256')
    payload = {'package': PACKAGE, 'version': version, 'version_code': code,
               'tag': tag, 'asset': apk.name, 'size': apk.stat().st_size,
               'sha256': hashlib.sha256(apk.read_bytes()).hexdigest(),
               'expires_epoch': int(time.time()) + 7 * 86400}
    raw = json.dumps(payload, separators=(',', ':'), sort_keys=True).encode()
    signature = run('openssl', 'dgst', '-sha256', '-sign', str(key), data=raw)
    with tempfile.TemporaryDirectory() as directory:
        pubfile = pathlib.Path(directory) / 'public.der'
        sigfile = pathlib.Path(directory) / 'signature'
        pubfile.write_bytes(pub); sigfile.write_bytes(signature)
        run('openssl', 'dgst', '-sha256', '-verify', str(pubfile), '-keyform', 'DER', '-signature', str(sigfile), data=raw)
    envelope = {'payload': base64.b64encode(raw).decode(), 'signature': base64.b64encode(signature).decode()}
    with output.open('x', encoding='utf-8') as f:
        f.write(json.dumps(envelope) + '\n')

def main():
    p = argparse.ArgumentParser(description=__doc__)
    for name in ('apk', 'key', 'output'):
        p.add_argument('--' + name, required=True, type=pathlib.Path)
    for name in ('aapt', 'apksigner', 'version', 'tag', 'expected-cert-sha256', 'pinned-key'):
        p.add_argument('--' + name, required=True)
    for name in ('version-code', 'previous-version-code'):
        p.add_argument('--' + name, required=True, type=int)
    a = p.parse_args()
    inspect_apk(a.apk, a.aapt, a.apksigner, a.version, a.version_code, a.previous_version_code, a.expected_cert_sha256)
    make_manifest(a.apk, a.key, a.pinned_key, a.version, a.version_code, a.tag, a.output)
    print('Release preflight passed; manifest written. No upload or release performed.')

if __name__ == '__main__':
    main()
