package main

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"time"
)

const sshOp = "ssh_task"
const sshResultOp = "ssh_result"
const sshTimeout = 360

var sshRequestID = regexp.MustCompile(`^[0-9a-f]{24}$`)

func publicSSHEnabled() bool { return os.Getenv("NABU_PUBLIC_SSH_ENABLED") == "true" }

func sshTools() []any {
	field := map[string]string{"type": "string"}
	action := map[string]any{"type": "string", "enum": []string{"check", "status", "deploy"}}
	start := cloudTool(sshOp, "Request one locally confirmed SSH task on a linked desktop advertising ssh:<action>. Use the exact ssh_profile from device_status. The operator chooses this alias locally. Deploy may change a live service. Check ssh_result before any retry.", map[string]any{"device_id": field, "profile": field, "action": action}, []string{"device_id", "profile", "action"}, false)
	read := cloudTool(sshResultOp, "Read the status of your SSH task. Success is a process exit code; verify the live service separately.", map[string]any{"request_id": field}, []string{"request_id"}, true)
	for _, tool := range []map[string]any{start, read} {
		schemes := []map[string]any{{"type": "oauth2", "scopes": []string{"openid", "profile", cloudSSH.scope()}}}
		tool["securitySchemes"] = schemes
		tool["_meta"] = map[string]any{"securitySchemes": schemes}
	}
	start["annotations"] = map[string]bool{"readOnlyHint": false, "destructiveHint": true, "openWorldHint": true, "idempotentHint": false}
	return []any{start, read}
}

func validSSHAction(action string) bool {
	return action == "check" || action == "status" || action == "deploy"
}

func validSSHJob(j *Job) bool {
	return j != nil && j.Operation == sshOp && sshRequestID.MatchString(j.ID) && j.DeviceID != "" && j.Owner != "" &&
		j.Owner == j.CloudSubject && j.CloudAdvancedScope == cloudSSH.scope() && len(j.SSHSession) == 64 &&
		sshAlias.MatchString(j.SSHProfile) && validSSHAction(j.Path) && j.Timeout == sshTimeout && time.Until(j.Created) <= 5*time.Second &&
		time.Now().Before(j.CloudAdvancedExpires) && !j.CloudAdvancedExpires.After(j.Created.Add(time.Minute)) &&
		len(j.Argv) == 0 && j.Cwd == "" && j.Data == "" && j.ExpectedHash == "" && len(j.PilotSteps) == 0 && j.Result == nil
}

func sshDeviceAllowed(d *Device, owner, scopes, action string) bool {
	return publicSSHEnabled() && d != nil && validSSHAction(action) && configuredCloudAdvancedGrants().permits(cloudAdvancedAccess{
		Subject: owner, DeviceID: d.ID, DeviceOwner: d.Owner, Scopes: scopes, Capability: cloudSSH, Online: cloudOnline(d),
		LocalOptIn: slices.Contains(d.DesktopActions, "ssh:"+action), AdapterReady: len(d.SSHSession) == 64 && slices.Contains([]string{"windows", "darwin", "linux"}, d.OS),
	})
}

func sshDispatchAllowed(d *Device, j *Job) bool {
	if j.Operation != sshOp {
		return true
	}
	return validSSHJob(j) && d != nil && d.ID == j.DeviceID && d.SSHProfile == j.SSHProfile && d.SSHSession == j.SSHSession && sshDeviceAllowed(d, j.Owner, j.CloudAdvancedScope, j.Path)
}

func sshStatus(j *Job) map[string]any {
	out := cloudJobStatus(j)
	out["profile"] = j.SSHProfile
	out["action"] = j.Path
	if j.Result != nil && validSSHResult(*j.Result) && j.Result.Error != "" {
		out["error"] = j.Result.Error
	}
	return cloudText(out)
}

func (g *Gateway) sshCall(owner string, auth downloadAuth, name string, args json.RawMessage) map[string]any {
	if !publicSSHEnabled() || owner == "" || !time.Now().Before(auth.expires) {
		return cloudError("SSH unavailable")
	}
	if !publicCloudScope(auth.scopes, cloudSSH.scope()) {
		r := cloudError("Sign in with the SSH permission.")
		r["_meta"] = map[string]any{"mcp/www_authenticate": []string{`Bearer resource_metadata="` + nabuOrigin + `/.well-known/oauth-protected-resource/mcp", scope="openid profile commander:ssh", error="insufficient_scope"`}}
		return r
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if name == sshResultOp {
		var a struct {
			Request string `json:"request_id"`
		}
		if pilotDecode(args, &a) != nil || !sshRequestID.MatchString(a.Request) {
			return cloudError("expected only request_id")
		}
		j := g.state.Jobs[a.Request]
		if j == nil || j.Operation != sshOp || j.Owner != owner || j.CloudSubject != owner || j.CloudAdvancedScope != cloudSSH.scope() {
			return cloudError("request unavailable")
		}
		d := g.state.Devices[j.DeviceID]
		if d == nil || d.Owner != owner || !slices.Contains(configuredCloudAdvancedGrants()[owner][j.DeviceID], cloudSSH) {
			return cloudError("request unavailable")
		}
		return sshStatus(j)
	}
	var a struct {
		Device  string `json:"device_id"`
		Profile string `json:"profile"`
		Action  string `json:"action"`
	}
	if name != sshOp || pilotDecode(args, &a) != nil || !sshAlias.MatchString(a.Profile) || !validSSHAction(a.Action) || a.Device == "" {
		return cloudError("expected device_id, matching profile and a fixed action")
	}
	d := g.state.Devices[a.Device]
	if !sshDeviceAllowed(d, owner, auth.scopes, a.Action) || d.SSHProfile != a.Profile {
		return cloudError("SSH task unavailable for this device")
	}
	if len(g.state.Jobs) >= 10000 {
		return cloudError("job history full")
	}
	for _, j := range g.state.Jobs {
		if j.DeviceID == d.ID && j.Operation == sshOp && ((j.Status == "queued" && validSSHJob(j)) || (j.Status == "running" && time.Since(j.Started) < (sshTimeout+60)*time.Second)) {
			return cloudError("this device already has an active SSH task")
		}
	}
	now := time.Now().UTC()
	expires := now.Add(time.Minute)
	if auth.expires.Before(expires) {
		expires = auth.expires
	}
	j := &Job{ID: token()[:24], DeviceID: d.ID, Owner: owner, CloudSubject: owner, Operation: sshOp, Path: a.Action, SSHSession: d.SSHSession, SSHProfile: d.SSHProfile, CloudAdvancedScope: cloudSSH.scope(), CloudAdvancedExpires: expires, Timeout: sshTimeout, Created: now, Status: "queued"}
	if !validSSHJob(j) {
		return cloudError("authorization expired")
	}
	if err := g.persistScopedCommand(j); err != nil {
		return cloudError(err.Error())
	}
	return sshStatus(j)
}
