package main

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// The state is one file. It is read at every start and written again at every change, under the lock
// that every request needs. So what one account can leave in it is bounded: without that, one of
// them could stall the server for all, and a restart would not help.
const (
	jobsMax, jobsPruned             = 10000, 9000 // requests of all accounts
	jobsOwnerMax, jobsOwnerPruned   = 1000, 900   // requests of one account
	jobsOwnerBytes                  = 4 << 20     // stored text of one account
	desktopResultMax                = 16 << 10    // output of an operation that only opens something
	heartbeatText, heartbeatEntries = 200, 300    // one text of a heartbeat, one list of it
)

// jobSettled reports whether nothing can happen to a request any more.
func jobSettled(j *Job, now time.Time) bool {
	switch j.Status {
	case "queued":
		return now.Sub(j.Created) >= time.Hour // no device gets it any more
	case "running":
		return now.Sub(j.Started) >= 24*time.Hour // the device is gone
	}
	return true
}

func jobBytes(j *Job) int {
	n := len(j.Path) + len(j.Data) + len(j.Cwd)
	if j.Result != nil {
		n += len(j.Result.Stdout) + len(j.Result.Stderr) + len(j.Result.Error) + len(j.Result.Data)
	}
	return n
}

// makeJobRoom drops the oldest settled requests when this account or the whole table has too many,
// and reports whether one more fits. Work that waits or runs is never dropped, nor is the request
// that a live control session began with. g.mu held.
func (g *Gateway) makeJobRoom(owner string, now time.Time) bool {
	count, size := 0, 0
	for _, j := range g.state.Jobs {
		if owner != "" && j.Owner == owner {
			count++
			size += jobBytes(j)
		}
	}
	if len(g.state.Jobs) < jobsMax && count < jobsOwnerMax && size <= jobsOwnerBytes {
		return true
	}
	needed := map[string]bool{}
	for _, s := range g.state.ControlSessions {
		if s.Status != "ended" {
			needed[s.JobID] = true
		}
	}
	settled := []*Job{}
	for _, j := range g.state.Jobs {
		if jobSettled(j, now) && !needed[j.ID] {
			settled = append(settled, j)
		}
		// The counter of the month must not depend on what is still in the history.
		if _, ok := g.state.MonthlyUsage[j.Owner]; j.Owner != "" && !ok {
			if g.state.MonthlyUsage == nil {
				g.state.MonthlyUsage = map[string]monthlyUsage{}
			}
			g.state.MonthlyUsage[j.Owner] = g.usageFor(j.Owner, now)
		}
	}
	slices.SortFunc(settled, func(a, b *Job) int { return a.Created.Compare(b.Created) })
	drop := func(j *Job) {
		delete(g.state.Jobs, j.ID)
		if g.control != nil {
			delete(g.control.frames, j.ID)
		}
	}
	if count >= jobsOwnerMax || size > jobsOwnerBytes {
		for _, j := range settled {
			if count < jobsOwnerPruned && size <= jobsOwnerBytes*3/4 {
				break
			}
			if j.Owner == owner {
				drop(j)
				count--
				size -= jobBytes(j)
			}
		}
	}
	if len(g.state.Jobs) >= jobsMax {
		for _, j := range settled {
			if len(g.state.Jobs) < jobsPruned {
				break
			}
			drop(j)
		}
	}
	return len(g.state.Jobs) < jobsMax && (owner == "" || count < jobsOwnerMax)
}

// trimDesktopResult bounds what a device may say about an operation that only opens something.
func trimDesktopResult(in *Result) {
	cut := func(s string, most int) string {
		if len(s) <= most {
			return s
		}
		in.Truncated = true
		for most > 0 && !utf8.RuneStart(s[most]) {
			most--
		}
		return strings.Clone(s[:most])
	}
	in.Stdout, in.Stderr, in.Error = cut(in.Stdout, desktopResultMax), cut(in.Stderr, desktopResultMax), cut(in.Error, 4096)
	in.Data, in.SHA256 = "", ""
}

// trimHeartbeat drops what no real device sends: the lists of a heartbeat are stored too.
func trimHeartbeat(in *Heartbeat) {
	long := func(s string) bool { return len(s) > heartbeatText }
	for _, s := range []*string{&in.Host, &in.OS, &in.Arch} {
		if long(*s) {
			*s = ""
		}
	}
	for _, list := range []*[]string{&in.DesktopActions, &in.DesktopApps} {
		*list = slices.DeleteFunc(*list, long)
		*list = slices.Clone((*list)[:min(len(*list), heartbeatEntries)])
	}
}
