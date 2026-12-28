# Agent Substrate operator controls

Optional standalone Node 22+ CLI for existing [Substrate actors](https://github.com/agent-substrate/substrate/blob/main/docs/reference/kubectl-ate.md). No change to the default application runtime. This cannot checkpoint native desktop processes. Run on a trusted operator host with kubectl, kubectl-ate, a dedicated atespace, and least-privilege access. Do not expose this script or kubeconfig to agents or HTTP callers. The name prefix is a convenience, not an authorization boundary.

Provision an actor named commander-demo first. Replace the context and space with your test values.

    export NABU_ATE_ENABLED=1 NABU_ATE_CONTEXT=lab NABU_ATE_SPACE=nabu-lab NABU_ATE_PREFIX=commander
    node scripts/substrate.mjs status demo
    node scripts/substrate.mjs suspend demo
    node scripts/substrate.mjs resume demo
    unset NABU_ATE_ENABLED

Suspend uses synchronous snapshot upload. Keep snapshots private, as memory and disk may contain sensitive data. Serialize operations per actor across processes. On timeout, check status before retrying. observedMs includes CLI calls and polling.

## Validation

Run `node --test scripts/substrate.test.mjs` offline. Two simulated slots exercise ten actor IDs. For a live trial, isolate two ready workers, pre-provision ten disposable actors and process five pairs sequentially. In each actor write separate random markers in memory and on disk, record both externally, suspend, resume and compare both markers. Record worker RAM with `kubectl top pod` in the worker namespace before, during and after each pair, and record resume observedMs. Stop on mismatch. No cluster metrics are produced by offline tests.
