package main

import (
    "crypto/ed25519"
    "crypto/sha256"
    "encoding/base64"
    "encoding/hex"
    "encoding/json"
    "os"
    "path/filepath"
    "testing"
    "time"
)

func fixture(t *testing.T) (string, ed25519.PublicKey) {
    t.Helper()
    pub, key, err := ed25519.GenerateKey(nil)
    if err != nil { t.Fatal(err) }
    t.Setenv("OTA_SIGNING_SEED", base64.StdEncoding.EncodeToString(key.Seed()))
    t.Setenv("OTA_PUBLIC_KEY", base64.StdEncoding.EncodeToString(pub))
    dir := t.TempDir()
    for _, platform := range []string{"darwin", "linux", "windows"} {
        for _, arch := range []string{"amd64", "arm64"} {
            name := "nabu-commander-"+platform+"-"+arch+".zip"
            if err := os.WriteFile(filepath.Join(dir,name), []byte("test artifact "+name),0600); err != nil { t.Fatal(err) }
        }
    }
    original := os.Args
    t.Cleanup(func(){os.Args=original})
    os.Args=[]string{"sign-ota","v0.0.1",dir}
    return dir,pub
}
func TestSignedSixTargetManifest(t *testing.T) {
    dir,pub:=fixture(t)
    main()
    raw,err:=os.ReadFile(filepath.Join(dir,"ota-manifest.json"))
    if err!=nil {t.Fatal(err)}
    var envelope map[string]string
    if err=json.Unmarshal(raw,&envelope);err!=nil {t.Fatal(err)}
    payload,err:=base64.StdEncoding.DecodeString(envelope["payload"]);if err!=nil {t.Fatal(err)}
    signature,err:=base64.StdEncoding.DecodeString(envelope["signature"]);if err!=nil {t.Fatal(err)}
    if !ed25519.Verify(pub,payload,signature) {t.Fatal("bad manifest signature")}
    var manifest struct {Version string; Expires time.Time; Assets map[string]asset}
    if err=json.Unmarshal(payload,&manifest);err!=nil {t.Fatal(err)}
    if manifest.Version!="0.0.1" || len(manifest.Assets)!=6 || !manifest.Expires.After(time.Now()) {t.Fatalf("invalid manifest: %+v",manifest)}
    for id,a:=range manifest.Assets {
        if a.Name!="nabu-commander-"+id+".zip" {t.Fatal("wrong asset name",id)}
        data,err:=os.ReadFile(filepath.Join(dir,a.Name));if err!=nil {t.Fatal(err)}
        h:=sha256.Sum256(data)
        if a.SHA256!=hex.EncodeToString(h[:]) || a.Size!=int64(len(data)) {t.Fatal("asset checksum mismatch",id)}
    }
    payload[0]^=1
    if ed25519.Verify(pub,payload,signature) {t.Fatal("tampered payload accepted")}
}
func TestRefuseWrongKey(t *testing.T) {
    dir,_:=fixture(t)
    t.Setenv("OTA_PUBLIC_KEY",base64.StdEncoding.EncodeToString(make([]byte,ed25519.PublicKeySize)))
    defer func(){
        if recover()==nil {t.Fatal("mismatched key accepted")}
        if _,err:=os.Stat(filepath.Join(dir,"ota-manifest.json"));!os.IsNotExist(err){t.Fatal("manifest written after rejection")}
    }()
    main()
}
func TestRefuseMissingTarget(t *testing.T) {
    dir,_:=fixture(t)
    if err:=os.Remove(filepath.Join(dir,"nabu-commander-windows-arm64.zip"));err!=nil {t.Fatal(err)}
    defer func(){
        if recover()==nil {t.Fatal("incomplete release accepted")}
        if _,err:=os.Stat(filepath.Join(dir,"ota-manifest.json"));!os.IsNotExist(err){t.Fatal("manifest written for incomplete release")}
    }()
    main()
}
