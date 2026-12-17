import base64
import json
import pathlib
import tempfile
import unittest
from unittest.mock import patch
import release_preflight as r

class ReleaseTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = pathlib.Path(self.tmp.name)
        self.apk = self.root / 'commander.apk'
        self.apk.write_bytes(b'fixture only, not a real APK')
        self.cert = 'a' * 64
        self.badging = b"package: name='com.nabuxai.commander.android' versionCode='2' versionName='0.2.0'\n"
        self.signature = ('Verified using v2 scheme (APK Signature Scheme v2): true\nSigner #1 certificate SHA-256 digest: '+ self.cert +'\n').encode()
    def check_apk(self, badging=None, signature=None, previous=1):
        with patch.object(r, 'run', side_effect=[badging or self.badging, signature or self.signature]):
            r.inspect_apk(self.apk, 'aapt', 'apksigner', '0.2.0', 2, previous, self.cert)
    def test_expected_apk(self): self.check_apk()
    def test_wrong_package(self):
        with self.assertRaises(ValueError): self.check_apk(self.badging.replace(b'com.nabuxai', b'com.example'))
    def test_debug(self):
        with self.assertRaises(ValueError): self.check_apk(self.badging+b'application-debuggable\n')
    def test_wrong_signer(self):
        with self.assertRaises(ValueError): self.check_apk(signature=self.signature.replace(self.cert.encode(), b'b'*64))
    def test_downgrade(self):
        with self.assertRaises(ValueError): self.check_apk(previous=2)
    def test_real_metadata_signature_and_wrong_pin(self):
        key=self.root/'test.pem'; output=self.root/'android-ota.json'
        r.run('openssl','ecparam','-name','prime256v1','-genkey','-noout','-out',str(key))
        pub=r.run('openssl','pkey','-in',str(key),'-pubout','-outform','DER')
        pin=base64.b64encode(pub).decode()
        with self.assertRaises(ValueError): r.make_manifest(self.apk,key,'bad-pin','0.2.0',2,'v0.2.0',output)
        self.assertFalse(output.exists())
        r.make_manifest(self.apk,key,pin,'0.2.0',2,'v0.2.0',output)
        manifest=json.loads(output.read_text()); payload=json.loads(base64.b64decode(manifest['payload']))
        self.assertEqual(payload['version_code'],2)
        with self.assertRaises(ValueError): r.make_manifest(self.apk,key,pin,'0.2.0',2,'v0.2.0',output)

if __name__=='__main__': unittest.main()
