package main

import (
	"context"
	"errors"
)

// W0 stub, owned by W1-agent-control.
type controlRuntimeKey struct{} // context key of the *controlRuntime that agent() passes to execute()
// controlRuntime owns the lease, the consent prompt, the indicator, the audit log and the sync
// loop of one agent process.
type controlRuntime struct{}

// startControlRuntime never returns nil. With control.mode off it only reports "off".
func startControlRuntime(ctx context.Context, cfgPath string, cfg Config, c *Client) *controlRuntime {
	return &controlRuntime{}
}

// close ends the lease (reason agent_exit), hides the indicator, releases all input. Idempotent.
func (rt *controlRuntime) close() {}

// executeControl runs one control job. The runtime comes from ctx (controlRuntimeKey). Without a
// runtime in ctx the answer stays exactly the one below, for good: TestW0ContractInert pins it.
func executeControl(ctx context.Context, j *Job, cfg Config) Result {
	return Result{ExitCode: 2, Error: "unsupported", Stderr: "control is not available in this build"}
}

// controlCLI implements "nabu-commander control status|off|ask|unattended|log".
func controlCLI(args []string) error { return errors.New("control: not available in this build") }
