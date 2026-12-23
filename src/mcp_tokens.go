package main

import (
	"errors"
	"log"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A personal access token is "nbc_" + 12 hex + "_" + 64 hex. The first part is its public name: it
// is the key in the state file and what logs carry. The second part is 256 random bits, so a plain
// SHA-256 is enough to store it.
var accessTokenPattern = regexp.MustCompile(`^nbc_[0-9a-f]{12}_[0-9a-f]{64}$`)

// accessTokenNoHash is compared when the id is unknown, so that path costs the same.
var accessTokenNoHash = strings.Repeat("0", 64)

// Records an owner may create within an hour, and may hold at all. The second number keeps one
// account from filling accessTokenMaxTotal with revoked tokens.
const accessTokenPerHour, accessTokenRecordsPerOwner = 20, 100

func accessTokensEnabled() bool { return os.Getenv(envMCPTokens) != "0" }

func parseAccessToken(plain string) (id string, ok bool) {
	if !accessTokenPattern.MatchString(plain) {
		return "", false
	}
	return plain[len(accessTokenPrefix) : len(accessTokenPrefix)+12], true
}

// newAccessToken makes a token and its record. The text exists only in the return value.
func newAccessToken(owner, label string, scopes []string, expires *time.Time, now time.Time) (plain string, t *AccessToken) {
	id := token()[:12]
	plain = accessTokenPrefix + id + "_" + token()
	return plain, &AccessToken{ID: id, Hash: hash(plain), Owner: owner, Label: label, Scopes: scopes, Created: now.UTC(), Expires: expires}
}

// normalizeAccessScopes sorts the scopes, removes doubles and always includes reading.
func normalizeAccessScopes(in []string) ([]string, error) {
	out := []string{capRead}
	for _, s := range in {
		if s != capRead && s != capAct && s != capControl {
			return nil, errors.New("unknown scope")
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	slices.Sort(out)
	return out, nil
}

func (t *AccessToken) expired(now time.Time) bool { return t.Expires != nil && !now.Before(*t.Expires) }

func (t *AccessToken) status(now time.Time) string {
	switch {
	case t.Revoked != nil:
		return "revoked"
	case t.expired(now):
		return "expired"
	}
	return "active"
}

// accessTokenPrincipal checks a personal access token against the state, on every request and
// without any cache: a revoked token fails at the next one. It takes g.mu and makes no outbound call.
func (g *Gateway) accessTokenPrincipal(plain, agent string, now time.Time) (mcpPrincipal, bool) {
	id, ok := parseAccessToken(plain)
	if !ok || !accessTokensEnabled() {
		return mcpPrincipal{}, false
	}
	sum := hash(plain)
	g.mu.Lock()
	defer g.mu.Unlock()
	t := g.state.AccessTokens[id]
	stored := accessTokenNoHash
	if t != nil {
		stored = t.Hash
	}
	if !equal(stored, sum) || t == nil || t.status(now) != "active" || !mcpSubjectAllowed(t.Owner, surfacePublic) {
		return mcpPrincipal{}, false
	}
	if t.LastUsed == nil || now.Sub(*t.LastUsed) >= accessTokenTouchEvery {
		used := now.UTC()
		t.LastUsed, t.LastAgent = &used, controlCleanText(agent, 80)
		if err := g.save(); err != nil { // a timestamp is not worth a failed request
			log.Printf("access token %s: could not record its use: %v", id, err)
		}
	}
	p := mcpPrincipal{Subject: t.Owner, Via: viaPAT, TokenID: t.ID, Scopes: slices.Clone(t.Scopes)}
	if t.Expires != nil {
		p.Expires = *t.Expires
	}
	return p, true
}

// pruneAccessTokens drops records that ended more than accessTokenRetention ago. g.mu is held.
func (g *Gateway) pruneAccessTokens(now time.Time) {
	for id, t := range g.state.AccessTokens {
		if t == nil || (t.Revoked != nil && now.Sub(*t.Revoked) > accessTokenRetention) ||
			(t.Expires != nil && now.Sub(*t.Expires) > accessTokenRetention) {
			delete(g.state.AccessTokens, id)
		}
	}
}

// mcpStateLoaded runs once after the state file was read, before the server listens.
func (g *Gateway) mcpStateLoaded() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pruneAccessTokens(time.Now())
}
