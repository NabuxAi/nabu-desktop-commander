# SSH tasks in Nabu Desktop Commander

An operator selects **one local OpenSSH alias** for one session. The public MCP feature starts disabled. The gateway sees the alias, device, session identifier, task, timestamps and limited outcome. Choose a non-sensitive alias. SSH configuration, private keys, command output and any local release plan stay outside the connector.

## Local use

Use a trusted OpenSSH host entry and verify the host key through your normal administrator process. Set up a dedicated account with the minimum permissions for the release. Ensure the system OpenSSH client can connect non-interactively. Check any local proxy or jump host configuration before using it.

```sh
nabu-commander ssh check staging
nabu-commander ssh status staging
nabu-commander ssh deploy staging
```

| Task | Command on the selected server |
| --- | --- |
| `check` | `true` |
| `status` | `/usr/local/bin/nabu-release status` |
| `deploy` | `/usr/local/bin/nabu-release deploy` |

Provision the release helper for a single service. Keep it owned by the administrator and read-only to the SSH account. A read-only status should verify the expected service and release policy. Deploy should validate the repository and revision, avoid duplicate rollouts and check readiness. Return 0 on success, 65 for a failed precondition, 78 for missing configuration and 75 for a submitted deployment awaiting verification. Other failures return a generic outcome. Verify the actual site before reporting success. A disconnect or timeout may leave a server-side operation in progress.

A local operator can also run a reviewed POSIX shell plan for a single invocation with `nabu-commander ssh --plan ./release.sh --sha256 EXPECTED_HEX_DIGEST status staging`. Replace `status` with `deploy` only to publish. Verify the digest against a trusted release. The CLI sends the checked bytes to `/bin/sh -s -- status` or `/bin/sh -s -- deploy`. The script must be at most 64 KiB and contain no credentials. This option is unavailable in agent sessions and MCP.

## Enable a desktop session

Use Connection on Mac or Cloud in Pilot. Choose SSH tasks, enter the alias and enable deployment separately if needed. Disconnecting the session or switching accounts clears the selection. A second active agent for the same device can interfere with delivery. End the old session first.

Alternatively, run `nabu-commander connect --ssh-host staging` or add `--ssh-host staging` to `agent --config FILE`. Add `--ssh-deploy` to enable release requests. The alias and grant are ephemeral. Each task displays its alias, action and request ID locally. Declining, timing out or lacking a local approval UI prevents execution. Linux uses `/usr/bin/zenity`, Windows uses system PowerShell, and Mac uses the system dialog. General terminal, navigation and diagnostic grants do not grant SSH.

## Roll out the gateway

1. Register `commander:ssh` on the existing NabuAuth Commander Cloud client for explicit consent. Preserve the current OAuth audience and callbacks.
2. Deploy the matching gateway in public MCP mode. Keep `NABU_PUBLIC_SSH_ENABLED` unset until the intended subject and device are known. Add `"ssh"` only to their capability array in `NABU_CLOUD_ADVANCED_GRANTS`. A minimal example is `{"subject-id":{"device-id":["ssh"]}}`. Preserve existing grants.
3. After local review, set `NABU_PUBLIC_SSH_ENABLED=true`. Refresh the tool list on the existing connection. Reauthorize with `openid profile commander:ssh`. Check the device's `ssh_profile` and `ssh:check`, `ssh:status` or `ssh:deploy` actions.
4. Call `ssh_task` with `{"device_id":"device-id","profile":"staging","action":"check"}`. Read `ssh_result` using the returned `request_id`. Only one SSH task may be outstanding on that device. A request can start within 60 seconds or before token expiry, whichever comes first. Execution has a separate five-minute limit.
5. Confirm that a denied prompt, changed alias and ungranted account all fail. Run status before enabling a production deployment. Never retry a release with an uncertain result without reconciling server state.

For rollback, end the desktop SSH session, remove the per-device grant and unset the gateway switch. Queued grants are rechecked at dispatch. Stopping a session cannot reverse a release already started on the server. Use the target service's normal rollback procedure.
