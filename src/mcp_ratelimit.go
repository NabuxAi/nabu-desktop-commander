package main

import (
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// 20 rejected credentials within 5 minutes put an address over the limit for 5 minutes. Hosted
// clients share a few addresses and anyone can make them send bad tokens, so "over the limit" never
// means "locked out": a token nobody has seen yet is still checked, only at a trickle.
const (
	mcpFailWindow   = 5 * time.Minute
	mcpFailBlock    = 5 * time.Minute
	mcpFailLimit    = 20
	mcpFailKeys     = 4096
	mcpTrickleEvery = 2 * time.Second
	mcpTrickleBurst = 5
	mcpRejectedTTL  = time.Minute
	mcpRejectedMax  = 4096
)

type mcpFailureWindow struct {
	count               int
	first, blockedUntil time.Time
	spent               int       // introspections used up while over the limit
	refilled            time.Time // when spent was last reduced
}

// mcpFailureLimiter counts rejected credentials per client address (Gateway.mcpFail) and remembers
// for a minute which bearers NabuAuth rejected. In memory only; the zero value is ready.
type mcpFailureLimiter struct {
	mu       sync.Mutex
	m        map[string]*mcpFailureWindow
	rejected map[string]time.Time // key: mcpBearerKey, value: when the entry ends
}

// mcpClientIP is the address the reverse proxy reports. The gateway listens on loopback only, so a
// request without the header comes from this host and is not limited. One IPv6 customer owns a whole
// /64, so that is the unit.
func mcpClientIP(r *http.Request) string {
	ip, err := netip.ParseAddr(strings.TrimSpace(r.Header.Get("X-Real-IP")))
	if err != nil {
		return ""
	}
	ip = ip.Unmap().WithZone("")
	if ip.Is6() {
		if p, err := ip.Prefix(64); err == nil {
			return p.String()
		}
	}
	return ip.String()
}

// fail counts one rejected credential. Failures while the address is over the limit do not extend it.
func (l *mcpFailureLimiter) fail(ip string, now time.Time) {
	if ip == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.m[ip]
	if w != nil && now.Before(w.blockedUntil) {
		return
	}
	if w == nil || !w.blockedUntil.IsZero() || now.Sub(w.first) >= mcpFailWindow {
		if w == nil {
			l.makeRoom(now)
		}
		w = &mcpFailureWindow{first: now}
		l.m[ip] = w
	}
	if w.count++; w.count >= mcpFailLimit {
		w.blockedUntil, w.spent, w.refilled = now.Add(mcpFailBlock), 0, now
	}
}

// makeRoom keeps the map bounded: finished windows go first, then any one entry.
func (l *mcpFailureLimiter) makeRoom(now time.Time) {
	if l.m == nil {
		l.m = map[string]*mcpFailureWindow{}
	}
	if len(l.m) < mcpFailKeys {
		return
	}
	for ip, w := range l.m {
		if !now.Before(w.blockedUntil) && now.Sub(w.first) >= mcpFailWindow {
			delete(l.m, ip)
		}
	}
	for ip := range l.m {
		if len(l.m) < mcpFailKeys {
			return
		}
		delete(l.m, ip)
	}
}

func (l *mcpFailureLimiter) blocked(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.m[ip]
	return w != nil && now.Before(w.blockedUntil)
}

// trickle reports whether an address over the limit may have one more unknown bearer introspected.
func (l *mcpFailureLimiter) trickle(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.m[ip]
	if w == nil || !now.Before(w.blockedUntil) {
		return true
	}
	if back := int(now.Sub(w.refilled) / mcpTrickleEvery); back > 0 {
		w.spent = max(0, w.spent-back)
		w.refilled = w.refilled.Add(time.Duration(back) * mcpTrickleEvery)
	}
	if w.spent >= mcpTrickleBurst {
		return false
	}
	w.spent++
	return true
}

// retryAfter is the wait to announce with a 429: the end of the block for a personal access token,
// the next free introspection for anything else.
func (l *mcpFailureLimiter) retryAfter(ip string, personal bool, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.m[ip]
	if !personal || w == nil || !now.Before(w.blockedUntil) {
		return mcpTrickleEvery
	}
	return w.blockedUntil.Sub(now)
}

// reject remembers that NabuAuth, or the policy, turned this bearer down.
func (l *mcpFailureLimiter) reject(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.rejected == nil {
		l.rejected = map[string]time.Time{}
	}
	if len(l.rejected) >= mcpRejectedMax {
		for k, end := range l.rejected {
			if !now.Before(end) {
				delete(l.rejected, k)
			}
		}
		for k := range l.rejected {
			if len(l.rejected) < mcpRejectedMax {
				break
			}
			delete(l.rejected, k)
		}
	}
	l.rejected[key] = now.Add(mcpRejectedTTL)
}

func (l *mcpFailureLimiter) wasRejected(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	end, ok := l.rejected[key]
	return ok && now.Before(end)
}
