package main

import "time"

// Called under the gateway lock, after authenticating the polling device.
// Once a queued advanced job loses its local/server grant, it must not
// become executable again if the grant is later restored. This does not
// implement live OAuth token introspection or cancel running operations.
func (g *Gateway) cancelDeniedAdvancedQueue(d *Device) error {
	now := time.Now().UTC()
	previous := map[*Job]Job{}
	for _, j := range g.state.Jobs {
		if j.DeviceID != d.ID || j.Status != "queued" || j.CloudAdvancedScope == "" {
			continue
		}
		if advancedJobDispatchAllowed(d, j) && desktopControlDispatchAllowed(d, j) && now.Before(j.CloudAdvancedExpires) {
			continue
		}
		previous[j] = *j
		j.Status = "cancelled"
		j.Finished = now
		j.Data = ""
	}
	if len(previous) == 0 {
		return nil
	}
	if err := g.save(); err != nil {
		for j, old := range previous {
			*j = old
		}
		return err
	}
	return nil
}

// The private MCP adapter needs both a current subject/device mapping and
// the independent capability grant. Never retain the caller's OAuth token.
func currentPrivateGrant(d *Device, j *Job) bool {
	if d == nil || j.DeviceID != d.ID || j.Owner == "" || j.Owner != d.Owner || j.Owner != j.CloudSubject {
		return false
	}
	grant, ok := cloudGrantFor(j.CloudSubject)
	return ok && grant.permits(d.ID) && (j.Operation != "desktop_control" || grant.AllowDeviceCommands)
}

func advancedUploadAllowed(d *Device, j *Job) bool {
	if advancedJobCapability(j.Operation) != "" {
		return advancedJobDispatchAllowed(d, j)
	}
	if j.Operation == "desktop_control" && j.CloudAdvancedScope != "" {
		return desktopControlDispatchAllowed(d, j)
	}
	return true
}

// Called under g.mu on authenticated heartbeats and removal. A later
// re-authorization must not bring back private bytes from a revoked grant.
func (g *Gateway) purgeRevokedResults(deviceID string) {
	d := g.state.Devices[deviceID]
	for id := range g.cloudAdvancedResults {
		j := g.state.Jobs[id]
		if j == nil {
			delete(g.cloudAdvancedResults, id)
			continue
		}
		if j.DeviceID != deviceID {
			continue
		}
		if j.Operation == downloadsOp {
			if !downloadsDeviceAllowed(d, j.Owner, j.CloudAdvancedScope) {
				delete(g.cloudAdvancedResults, id)
			}
			continue
		}
		if !cloudAdvancedControlEnabled() || !currentPrivateGrant(d, j) ||
			!advancedDeviceAllowed(d, j.Owner, j.CloudAdvancedScope, j.Operation) {
			delete(g.cloudAdvancedResults, id)
		}
	}
}
