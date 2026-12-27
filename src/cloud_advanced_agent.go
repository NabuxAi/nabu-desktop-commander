package main

import ("strings";"runtime";"os";"os/exec")

// An opt-in is configuration intent, not evidence of native OS permission,
// adapter health, valid OAuth scope, or a completed command.
func normalizeCloudAdvancedOptIns(in []CloudAdvancedCapability) []CloudAdvancedCapability {
 var out []CloudAdvancedCapability
 seen := map[CloudAdvancedCapability]bool{}
 for _, c := range in {
  if c.scope() == "" { return nil }
  if !seen[c] { out = append(out,c); seen[c] = true }
 }
 return out
}

// Existing local safety switches remain mandatory. The OS can still deny capture.
func cloudAdvancedLocalOptIns(cfg Config) []CloudAdvancedCapability {
 var out []CloudAdvancedCapability
 for _, c := range normalizeCloudAdvancedOptIns(cfg.CloudAdvancedOptIns) {
  allowed := false
  switch c {
  case cloudTerminal:
   allowed = cfg.AllowExec && !diagnosticsEnabled(cfg) && len(cfg.AllowedExecutables)>0 && strings.TrimSpace(cfg.WorkspaceRoot)!=""
   for _, executable := range cfg.AllowedExecutables {
    if strings.TrimSpace(executable)=="" { allowed=false }
   }
  case cloudInput:
   allowed = cfg.AllowRemoteInput
  case cloudFiles:
   allowed = strings.TrimSpace(cfg.FileRoot)!=""
  case cloudAudio:
   allowed = cfg.AllowRemoteAudio
  case cloudScreenshot:
   allowed = cfg.AllowRemoteScreenshot && (runtime.GOOS=="darwin"||runtime.GOOS=="windows")
   if cfg.AllowRemoteScreenshot && runtime.GOOS=="linux" && os.Getenv("DISPLAY")!="" {_,e:=exec.LookPath("import");_,p:=exec.LookPath("zenity");allowed=e==nil&&p==nil}
  }
  if allowed { out = append(out,c) }
 }
 return out
}
