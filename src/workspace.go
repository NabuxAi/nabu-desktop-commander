package main

import (
	"context"
	"net/http"
	"strings"
	"time"
)

type workspaceSubjectKey struct{}

func workspaceOnly(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		owner := sso.subject(r)
		if owner == "" {
			fail(w, http.StatusUnauthorized, "sign in to NabuAuth")
			return
		}
		if expected := r.Header.Get("X-Nabu-Account"); expected != "" && expected != owner {
			fail(w, http.StatusConflict, "active account changed; reload workspace")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet && r.Header.Get("Origin") != nabuOrigin {
			fail(w, http.StatusForbidden, "invalid origin")
			return
		}
		handler(w, r.WithContext(context.WithValue(r.Context(), workspaceSubjectKey{}, owner)))
	}
}

func workspaceSubject(r *http.Request) string {
	owner, _ := r.Context().Value(workspaceSubjectKey{}).(string)
	return owner
}

func deviceVisible(r *http.Request, device *Device) bool {
	owner := workspaceSubject(r)
	return device != nil && (owner == "" || device.Owner == owner)
}

func (g *Gateway) jobVisible(r *http.Request, job *Job) bool {
	owner := workspaceSubject(r)
	return job != nil && (owner == "" || (job.Owner == owner && deviceVisible(r, g.state.Devices[job.DeviceID])))
}

func (g *Gateway) canAddDevice(owner string) bool {
	if len(g.state.Devices) >= 1000 {
		return false
	}
	if owner == "" {
		return true
	}
	count := 0
	for _, device := range g.state.Devices {
		if device.Owner == owner {
			count++
		}
	}
	return count < 20
}

func (g *Gateway) pairingCode(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	device := g.state.Devices[r.PathValue("id")]
	if device == nil {
		fail(w, http.StatusNotFound, "device not found")
		return
	}
	if device.Owner != "" {
		fail(w, http.StatusConflict, "device already belongs to an account")
		return
	}
	old := *device
	code := token()[:32]
	expires := time.Now().UTC().Add(time.Hour)
	device.PairHash = hash(code)
	device.PairExpires = &expires
	if !g.persist(w) {
		*device = old
		return
	}
	write(w, http.StatusCreated, map[string]any{"code": code, "expires": expires})
}

func (g *Gateway) claimDevice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &in) {
		return
	}
	code := strings.TrimSpace(in.Code)
	if len(code) != 32 {
		fail(w, http.StatusBadRequest, "enter the 32-character pairing code")
		return
	}
	owner := workspaceSubject(r)
	g.mu.Lock()
	defer g.mu.Unlock()
	pairHash := hash(code)
	now := time.Now()
	for _, device := range g.state.Devices {
		if device.Owner != "" || device.PairExpires == nil || !device.PairExpires.After(now) || !equal(device.PairHash, pairHash) {
			continue
		}
		if !g.canAddDevice(owner) {
			fail(w, http.StatusTooManyRequests, "device limit reached")
			return
		}
		old := *device
		device.Owner = owner
		device.PairHash = ""
		device.PairExpires = nil
		if !g.persist(w) {
			*device = old
			return
		}
		write(w, http.StatusOK, map[string]string{"device_id": device.ID})
		return
	}
	fail(w, http.StatusNotFound, "pairing code invalid or expired")
}
