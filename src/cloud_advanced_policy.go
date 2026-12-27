package main

import (
 "encoding/json"
 "errors"
 "os"
 "strings"
)

// CloudAdvancedCapability is a closed vocabulary. Each capability requires
// an independent grant; no wildcard or implied access is accepted.
type CloudAdvancedCapability string

const (
 cloudTerminal CloudAdvancedCapability = "terminal"
 cloudSSH CloudAdvancedCapability = "ssh"
 cloudInput CloudAdvancedCapability = "input"
 cloudScreenshot CloudAdvancedCapability = "screenshot"
 cloudFiles CloudAdvancedCapability = "files"
 cloudAudio CloudAdvancedCapability = "audio"
)

func (c CloudAdvancedCapability) scope() string {
 switch c {
 case cloudTerminal, cloudInput, cloudScreenshot, cloudFiles, cloudAudio, cloudSSH:
  return "commander:" + string(c)
 default:
  return ""
 }
}

// subject -> device ID -> capabilities. Configuration is server-side only.
// Missing, malformed, or unrelated grants deny access.
type cloudAdvancedGrants map[string]map[string][]CloudAdvancedCapability

func parseCloudAdvancedGrants(raw string) (cloudAdvancedGrants, error) {
 var grants cloudAdvancedGrants
 if err := json.Unmarshal([]byte(raw), &grants); err != nil || grants == nil {
  return nil, errors.New("invalid advanced capability grants")
 }
 for subject, devices := range grants {
  if strings.TrimSpace(subject) == "" || devices == nil {
   return nil, errors.New("invalid advanced capability subject")
  }
  for id, caps := range devices {
   if strings.TrimSpace(id) == "" || caps == nil {
    return nil, errors.New("invalid advanced capability device")
   }
   seen := map[CloudAdvancedCapability]bool{}
   for _, cap := range caps {
    if cap.scope() == "" || seen[cap] {
     return nil, errors.New("unknown or duplicate advanced capability")
    }
    seen[cap] = true
   }
  }
 }
 return grants, nil
}

type cloudAdvancedAccess struct {
 Subject, DeviceID, DeviceOwner, Scopes string
 Online, LocalOptIn, AdapterReady bool
 Capability CloudAdvancedCapability
}

// Authorization predicate is deliberately side-effect free. Callers must
// recheck against current ownership/heartbeat before dispatch, not just
// when the job is enqueued. An adapter must independently enforce local policy.
func (g cloudAdvancedGrants) permits(a cloudAdvancedAccess) bool {
 scope := a.Capability.scope()
 if scope == "" || a.Subject == "" || a.DeviceID == "" ||
  a.Subject != a.DeviceOwner || !a.Online || !a.LocalOptIn || !a.AdapterReady {
  return false
 }
 found := false
 for _, s := range strings.Fields(a.Scopes) {
  if s == scope { found = true; break }
 }
 if !found { return false }
 for _, c := range g[a.Subject][a.DeviceID] {
  if c == a.Capability { return true }
 }
 return false
}

func configuredCloudAdvancedGrants() cloudAdvancedGrants {
 grants, err := parseCloudAdvancedGrants(os.Getenv("NABU_CLOUD_ADVANCED_GRANTS"))
 if err != nil { return nil }
 return grants
}
