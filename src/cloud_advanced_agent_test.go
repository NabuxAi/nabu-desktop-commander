package main

import (
 "slices"
 "testing"
)

func TestCloudAdvancedAgentOptIns(t *testing.T) {
 all := []CloudAdvancedCapability{cloudTerminal,cloudInput,cloudScreenshot,cloudFiles,cloudAudio}
 cfg := Config{AllowExec:true, AllowedExecutables:[]string{"approved"}, WorkspaceRoot:"workspace", FileRoot:"files", AllowRemoteInput:true, AllowRemoteAudio:true}
 if got:=cloudAdvancedLocalOptIns(cfg); len(got)!=0 {t.Fatal("legacy flags must not imply cloud opt-in")}
 cfg.CloudAdvancedOptIns=all
 want:=[]CloudAdvancedCapability{cloudTerminal,cloudInput,cloudFiles,cloudAudio}
 if got:=cloudAdvancedLocalOptIns(cfg); !slices.Equal(got,want) {t.Fatalf("got %v want %v",got,want)}
 cfg.AllowedExecutables=nil
 cfg.FileRoot=""
 cfg.AllowRemoteInput=false
 cfg.AllowRemoteAudio=false
 if got:=cloudAdvancedLocalOptIns(cfg); len(got)!=0 {t.Fatalf("local restrictions bypassed: %v",got)}
 cfg.CloudAdvancedOptIns=[]CloudAdvancedCapability{cloudAudio,"*"}
 cfg.AllowRemoteAudio=true
 if got:=cloudAdvancedLocalOptIns(cfg); len(got)!=0 {t.Fatalf("unknown opt-in accepted: %v",got)}
}

func TestCloudAdvancedHeartbeatNormalization(t *testing.T) {
 if got:=normalizeCloudAdvancedOptIns([]CloudAdvancedCapability{cloudAudio,cloudAudio}); !slices.Equal(got,[]CloudAdvancedCapability{cloudAudio}) {t.Fatal(got)}
 if got:=normalizeCloudAdvancedOptIns([]CloudAdvancedCapability{cloudAudio,"all"}); len(got)!=0 {t.Fatal(got)}
 if got:=normalizeCloudAdvancedOptIns(nil); len(got)!=0 {t.Fatal(got)}
}
