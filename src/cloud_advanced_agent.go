package main

import "strings"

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

// Existing local safety switches remain mandatory. Screen capture has no
// cloud-specific consent adapter yet and is never advertised by this phase.
func cloudAdvancedLocalOptIns(cfg Config) []CloudAdvancedCapability {
 var out []CloudAdvancedCapability
 for _, c := range normalizeCloudAdvancedOptIns(cfg.CloudAdvancedOptIns) {
  allowed := false
  switch c {
  case cloudTerminal:
   allowed = cfg.AllowExec && len(cfg.AllowedExecutables)>0 && strings.TrimSpace(cfg.WorkspaceRoot)!=""
   for _, executable := range cfg.AllowedExecutables {
    if strings.TrimSpace(executable)=="" { allowed=false }
   }
  case cloudInput:
   allowed = cfg.AllowRemoteInput
  case cloudFiles:
   allowed = strings.TrimSpace(cfg.FileRoot)!=""
  case cloudAudio:
   allowed = cfg.AllowRemoteAudio
  }
  if allowed { out = append(out,c) }
 }
 return out
}
