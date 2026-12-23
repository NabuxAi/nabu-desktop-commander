package main

import "time"

// Called under the gateway lock, after authenticating the polling device.
// Once a queued advanced job loses its local/server grant, it must not
// become executable again if the grant is later restored. A job that is still
// granted but was not picked up in time becomes "expired", not "cancelled".
// This does not implement live OAuth token introspection or cancel running
// operations.
func (g *Gateway) cancelDeniedAdvancedQueue(d *Device) error {
	now := time.Now().UTC()
	previous := map[*Job]Job{}
	for _, j := range g.state.Jobs {
		if j.DeviceID != d.ID || j.Status != "queued" || j.CloudAdvancedScope == "" {
			continue
		}
		// The dispatch checks include the deadline, so ask them about a copy
		// that is not late: what remains is whether the grant still stands.
		probe := *j
		probe.CloudAdvancedExpires = now.Add(time.Minute)
		granted := advancedJobDispatchAllowed(d, &probe) && desktopControlDispatchAllowed(d, &probe)
		if granted && now.Before(j.CloudAdvancedExpires) {
			continue
		}
		previous[j] = *j
		j.Status = "cancelled"
		if granted {
			j.Status = "expired"
		}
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
