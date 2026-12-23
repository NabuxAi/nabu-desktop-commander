package main

import (
 "os"
 "slices"
 "time"
)

// Experimental capability enforcement is off by default and cannot change
// the navigation-only public MCP contract.
func cloudAdvancedControlEnabled() bool {
 return os.Getenv("NABU_CLOUD_ADVANCED_CONTROL") == "1" && os.Getenv("NABU_CLOUD_MCP_MODE") != "public"
}

func advancedComputerCapability(action string) CloudAdvancedCapability {
 switch action {
 case "move","click","drag","scroll","type","key":
  return cloudInput
 case "set_volume","set_mute","volume_status":
  return cloudAudio
 }
 return ""
}

func advancedComputerAllowed(d *Device, subject, scopes, action string) bool {
 return d != nil && advancedComputerGranted(d,subject,scopes,action,cloudOnline(d))
}

// advancedComputerGranted takes the online requirement from its caller: new
// work needs a live device, reading a finished request does not.
func advancedComputerGranted(d *Device, subject, scopes, action string, online bool) bool {
 cap := advancedComputerCapability(action)
 return d != nil && configuredCloudAdvancedGrants().permits(cloudAdvancedAccess{
  Subject:subject, DeviceID:d.ID, DeviceOwner:d.Owner, Scopes:scopes,
  Online:online, LocalOptIn:slices.Contains(d.CloudAdvancedOptIns,cap),
  AdapterReady:slices.Contains(d.DesktopActions,"control:"+action), Capability:cap,
 })
}

// Tagged jobs are rechecked at dispatch. The short deadline limits stale
// authorization; live OAuth revocation must still be implemented before release.
func advancedComputerDispatchAllowed(d *Device, j *Job, action string) bool {
 if j.CloudAdvancedScope == "" { return true }
 cap := advancedComputerCapability(action)
 return cloudAdvancedControlEnabled() && cap.scope() != "" &&
  j.CloudAdvancedScope == cap.scope() && time.Now().Before(j.CloudAdvancedExpires) &&
  j.CloudSubject == j.Owner && advancedComputerAllowed(d,j.Owner,j.CloudAdvancedScope,action)
}

func advancedComputerLocalAllowed(cfg Config, j *Job, action string) bool {
 if j.CloudAdvancedScope == "" { return true }
 cap := advancedComputerCapability(action)
 return cap.scope() != "" && j.CloudAdvancedScope == cap.scope() &&
  time.Now().Before(j.CloudAdvancedExpires) &&
  slices.Contains(cloudAdvancedLocalOptIns(cfg),cap)
}
