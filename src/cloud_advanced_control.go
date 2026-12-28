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
	case "move", "click", "drag", "scroll", "type", "key":
		return cloudInput
	case "set_volume", "set_mute", "volume_status":
		return cloudAudio
	}
	return ""
}

func advancedComputerAllowed(d *Device, subject, scopes, action string) bool {
	cap := advancedComputerCapability(action)
	return d != nil && slices.Contains([]string{"darwin", "windows", "linux"}, d.OS) && configuredCloudAdvancedGrants().permits(cloudAdvancedAccess{
		Subject: subject, DeviceID: d.ID, DeviceOwner: d.Owner, Scopes: scopes,
		Online: cloudOnline(d), LocalOptIn: slices.Contains(d.CloudAdvancedOptIns, cap),
		AdapterReady: slices.Contains(d.DesktopActions, "control:"+action), Capability: cap,
	})
}

// Tagged jobs are rechecked at dispatch. The short deadline limits stale
// authorization; live OAuth revocation must still be implemented before release.
func advancedComputerDispatchAllowed(d *Device, j *Job, action string) bool {
	if j.CloudAdvancedScope == "" {
		return !cloudAdvancedControlEnabled()
	}
	cap := advancedComputerCapability(action)
	return cloudAdvancedControlEnabled() && cap.scope() != "" &&
		j.CloudAdvancedScope == cap.scope() && time.Now().Before(j.CloudAdvancedExpires) &&
		currentPrivateGrant(d, j) && advancedComputerAllowed(d, j.Owner, j.CloudAdvancedScope, action)
}

func validAdvancedEnvelope(cfg Config, j *Job, timeout int) bool {
	return cfg.DeviceID != "" && cfg.DeviceID == j.DeviceID && j.Owner != "" && j.Owner == j.CloudSubject &&
		j.Status == "running" && j.Timeout == timeout && len(j.Argv) == 0 && j.Cwd == "" && j.Data == "" &&
		j.ExpectedHash == "" && len(j.PilotSteps) == 0 && j.Result == nil && time.Until(j.Created) <= 5*time.Second &&
		!j.CloudAdvancedExpires.After(j.Created.Add(90*time.Second)) && time.Now().Before(j.CloudAdvancedExpires)
}

func advancedComputerLocalAllowed(cfg Config, j *Job, action string) bool {
	if j.CloudAdvancedScope == "" {
		return true
	}
	cap := advancedComputerCapability(action)
	return cap.scope() != "" && j.CloudAdvancedScope == cap.scope() &&
		j.Operation == "desktop_control" && validAdvancedEnvelope(cfg, j, 90) &&
		slices.Contains(cloudAdvancedLocalOptIns(cfg), cap)
}
