package main

import "testing"

func TestCloudAdvancedCapabilityIsolation(t *testing.T) {
 caps := []CloudAdvancedCapability{cloudTerminal, cloudInput, cloudScreenshot, cloudFiles, cloudAudio, cloudSSH}
 for _, cap := range caps {
  t.Run(string(cap), func(t *testing.T) {
   grants := cloudAdvancedGrants{"alice": {"mac": {cap}}}
   a := cloudAdvancedAccess{Subject:"alice", DeviceID:"mac", DeviceOwner:"alice", Scopes:"openid profile "+cap.scope(), Online:true, LocalOptIn:true, AdapterReady:true, Capability:cap}
   if !grants.permits(a) { t.Fatal("explicit matching grant rejected") }
   for _, other := range caps {
    if other == cap { continue }
    b:=a; b.Capability=other; b.Scopes=other.scope()
    if grants.permits(b) { t.Fatalf("grant leaked from %s to %s", cap, other) }
   }
   cases:=map[string]func(*cloudAdvancedAccess){
    "other account":func(b *cloudAdvancedAccess){b.Subject="bob"},
    "other device":func(b *cloudAdvancedAccess){b.DeviceID="windows"},
    "ownership changed":func(b *cloudAdvancedAccess){b.DeviceOwner="bob"},
    "offline":func(b *cloudAdvancedAccess){b.Online=false},
    "local opt-out":func(b *cloudAdvancedAccess){b.LocalOptIn=false},
    "adapter missing":func(b *cloudAdvancedAccess){b.AdapterReady=false},
    "scope missing":func(b *cloudAdvancedAccess){b.Scopes="openid profile"},
    "scope prefix":func(b *cloudAdvancedAccess){b.Scopes=cap.scope()+":other"},
    "unknown operation":func(b *cloudAdvancedAccess){b.Capability="*"},
   }
   for name, mutate:=range cases {
    t.Run(name,func(t *testing.T){b:=a;mutate(&b);if grants.permits(b){t.Fatal("unexpected access")}})
   }
   if (cloudAdvancedGrants(nil)).permits(a) {t.Fatal("missing grant permitted")}
  })
 }
}

func TestCloudAdvancedGrantParsing(t *testing.T) {
 for _, raw := range []string{"", "null", "{", `{"alice":{"mac":["*"]}}`, `{"alice":{"mac":["terminal","terminal"]}}`, `{"alice":{"":[]}}`, `{"":{"mac":["files"]}}`, `{"alice":{"mac":null}}`} {
  if _,err:=parseCloudAdvancedGrants(raw);err==nil { t.Fatalf("accepted invalid grants: %s",raw) }
 }
 if _,err:=parseCloudAdvancedGrants(`{"alice":{"mac":["terminal","input","screenshot","files","audio"]}}`);err!=nil {t.Fatal(err)}
 t.Setenv("NABU_CLOUD_ADVANCED_GRANTS","{")
 if configuredCloudAdvancedGrants()!=nil {t.Fatal("malformed environment did not fail closed")}
}
