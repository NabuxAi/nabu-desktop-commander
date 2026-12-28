package main

import (
	"slices"
	"strings"
)

// Private MCP grants can refer to administrator-enrolled, unclaimed devices.
// Once an account claims one, stale mappings never override the new owner.
func (grant cloudGrant) visibleTo(d *Device, subject string) bool {
	return d != nil && subject != "" && grant.permits(d.ID) && (d.Owner == "" || d.Owner == subject)
}

func privateDeviceStatus(d *Device, c cloudClaims, grant cloudGrant) map[string]any {
	online := cloudOnline(d)
	actions := []string{}
	out := map[string]any{"id": d.ID, "name": d.Name, "os": d.OS, "online": online}
	if agentVersionPattern.MatchString(d.AgentVersion) {
		out["agent_version"] = d.AgentVersion
	}
	if online && hasCloudScope(c.Scope, "commander:control") {
		advanced := cloudAdvancedControlEnabled()
		if !advanced && grant.AllowMute && d.OS == "darwin" && d.ExecEnabled {
			actions = append(actions, "mute")
		}
		if grant.AllowAndroid && d.Owner == c.Subject && d.OS == "android" {
			for _, op := range []string{"android_tasker", "android_action"} {
				if slices.Contains(d.DesktopActions, op) {
					actions = append(actions, op)
				}
			}
			out["approved_tasks"] = d.DesktopApps
		} else if grant.AllowDeviceCommands && d.Owner == c.Subject {
			for _, a := range deviceCommands[d.OS] {
				if commandAllowed(d, DeviceCommand{DeviceID: d.ID, Action: a}) {
					actions = append(actions, a)
				}
			}
			for _, v := range d.DesktopActions {
				if a, ok := strings.CutPrefix(v, "control:"); ok && (!advanced || advancedComputerAllowed(d, c.Subject, c.Scope, a)) {
					actions = append(actions, a)
				}
			}
			if d.OS == "darwin" && d.PilotEnabled {
				actions = append(actions, "open_url")
				if !advanced {
					actions = append(actions, "set_mute")
					if d.PilotInputEnabled {
						actions = append(actions, "mouse_click", "keyboard_text")
					}
				}
			}
		}
		if grant.AllowBrowser && d.Owner == c.Subject && browserAdvertised(d) {
			actions = append(actions, "browser_action")
		}
	}
	out["available_actions"] = actions
	return out
}

// Old, unscoped private jobs may still be on disk during a policy change.
// They cannot substitute for the dedicated input/audio permission checks.
func legacyPrivateDispatchAllowed(d *Device, j *Job) bool {
	if j.CloudSubject == "" {
		return true
	}
	if d == nil || !cloudOnline(d) || (d.Owner != "" && d.Owner != j.CloudSubject) {
		return false
	}
	switch j.Operation {
	case "exec":
		grant, ok := cloudGrantFor(j.CloudSubject)
		return !cloudAdvancedControlEnabled() && ok && grant.AllowMute && grant.visibleTo(d, j.CloudSubject) && d.OS == "darwin" && d.ExecEnabled
	case "pilot":
		grant, ok := cloudGrantFor(j.CloudSubject)
		if !ok || !grant.AllowDeviceCommands || !grant.permits(d.ID) || d.Owner != j.CloudSubject ||
			!d.PilotEnabled || d.OS != "darwin" || len(j.PilotSteps) != 1 {
			return false
		}
		action := j.PilotSteps[0].Action
		if action == "open_url" {
			return true
		}
		return !cloudAdvancedControlEnabled() && (action == "set_mute" ||
			(d.PilotInputEnabled && (action == "mouse_click" || action == "keyboard_text")))
	}
	return true
}
