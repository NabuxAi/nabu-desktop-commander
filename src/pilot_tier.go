package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Hardware is what the tier choice is based on. Probing is best effort: a
// value that cannot be read stays zero, which only ever picks a smaller tier.
type Hardware struct {
	OS      string  `json:"os"`
	Arch    string  `json:"arch"`
	Cores   int     `json:"cores"`
	RAMGB   float64 `json:"ram_gb"`
	VRAMGB  float64 `json:"vram_gb"`
	Unified bool    `json:"unified_memory"`
}

// Tier names one model size. MinGB is the effective accelerator memory the
// 4-bit build needs with one screenshot in context. These numbers are initial
// estimates and must be replaced by measured values per released build.
type Tier struct {
	Name  string  `json:"name"`
	Model string  `json:"model"`
	MinGB float64 `json:"min_effective_gb"`
	Local bool    `json:"local"`
}

var pilotTiers = []Tier{
	{Name: "large", Model: "nabu-pilot-32b", MinGB: 24, Local: true},
	{Name: "base", Model: "nabu-pilot-8b", MinGB: 9, Local: true},
	{Name: "small", Model: "nabu-pilot-4b", MinGB: 5, Local: true},
	{Name: "nano", Model: "nabu-pilot-2b", MinGB: 3, Local: true},
}

// pilotOnline is the NabuGate alias used when no local tier fits, and as the
// escalation target when the local model keeps failing.
var pilotOnline = Tier{Name: "online", Model: "nabu-vision"}

const pilotEscalateAfter = 3

// effectiveGB is the memory the model can really use: dedicated VRAM, a share
// of Apple unified memory, or, on CPU only, just enough for the smallest tier
// because a screenshot per step is too slow on anything larger.
func effectiveGB(h Hardware) float64 {
	switch {
	case h.VRAMGB > 0:
		return h.VRAMGB
	case h.Unified:
		return h.RAMGB * 0.6
	case h.RAMGB >= 16:
		return 3
	}
	return 0
}

func pickTier(h Hardware) Tier {
	g := effectiveGB(h)
	for _, t := range pilotTiers {
		if g >= t.MinGB {
			return t
		}
	}
	return pilotOnline
}

// routeTier decides which model answers the next step. failures counts
// consecutive steps the local model got wrong (unparsable or no effect).
func routeTier(t Tier, failures int, online bool) (Tier, error) {
	if !t.Local && !online {
		return t, errors.New("no local model fits this machine and online use is disabled")
	}
	if online && (!t.Local || failures >= pilotEscalateAfter) {
		return pilotOnline, nil
	}
	return t, nil
}

func parseMemKB(meminfo string) float64 {
	for _, line := range strings.Split(meminfo, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == "MemTotal:" {
			n, _ := strconv.ParseFloat(f[1], 64)
			return n / (1 << 20)
		}
	}
	return 0
}

// parseMaxMiB reads `nvidia-smi --query-gpu=memory.total` output and returns
// the largest card in GiB. Cards are not summed: one model runs on one card.
func parseMaxMiB(out string) float64 {
	var best float64
	for _, line := range strings.Split(out, "\n") {
		if n, e := strconv.ParseFloat(strings.TrimSpace(line), 64); e == nil && n > best {
			best = n
		}
	}
	return best / 1024
}

func probeRun(name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	b, e := exec.CommandContext(ctx, name, args...).Output()
	if e != nil {
		return ""
	}
	return string(b)
}

func probeHardware() Hardware {
	h := Hardware{OS: runtime.GOOS, Arch: runtime.GOARCH, Cores: runtime.NumCPU()}
	bytesGB := func(s string) float64 {
		n, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
		return n / (1 << 30)
	}
	switch h.OS {
	case "linux":
		b, _ := os.ReadFile("/proc/meminfo")
		h.RAMGB = parseMemKB(string(b))
	case "darwin":
		h.RAMGB = bytesGB(probeRun("sysctl", "-n", "hw.memsize"))
		h.Unified = h.Arch == "arm64"
	case "windows":
		h.RAMGB = bytesGB(probeRun("powershell", "-NoProfile", "-Command", "(Get-CimInstance Win32_ComputerSystem).TotalPhysicalMemory"))
	}
	if !h.Unified {
		// Only NVIDIA is detected. AMD and Intel cards fall back to the CPU rule
		// until a reliable probe for them is added.
		h.VRAMGB = parseMaxMiB(probeRun("nvidia-smi", "--query-gpu=memory.total", "--format=csv,noheader,nounits"))
	}
	return h
}

func pilot(args []string) error {
	if len(args) > 0 && args[0] == "ink" {
		return inkAssist(args[1:])
	}
	if len(args) > 0 && args[0] == "run" {
		return pilotRun(args[1:])
	}
	if len(args) > 0 && args[0] == "export" {
		return pilotExport(args[1:])
	}
	if len(args) == 0 || args[0] != "tier" {
		return errors.New("usage: pilot tier [--online=false] | pilot run --task \"...\" | pilot export --in DIR --out FILE.jsonl")
	}
	f := flag.NewFlagSet("pilot tier", flag.ContinueOnError)
	online := f.Bool("online", true, "allow the NabuGate online model")
	if e := f.Parse(args[1:]); e != nil {
		return e
	}
	h := probeHardware()
	t, e := routeTier(pickTier(h), 0, *online)
	out := map[string]any{"hardware": h, "effective_gb": effectiveGB(h), "tier": t}
	if e != nil {
		out["error"] = e.Error()
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}
