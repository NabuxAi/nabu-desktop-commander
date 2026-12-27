# Windows Downloads preview

This optional feature lists the first level of Windows Downloads after a local approval. It cannot accept a remote path, read file contents, follow a child link, change a file, or launch a remote command. Windows resolves the current interactive user's known folder. The agent rejects network drives, removable drives, volume roots and reparse points in the root path.

## Enable for one test device

1. Build the gateway and agent from the same source. Keep the current working versions for rollback. Use a separate staging deployment with the normal Nabu authentication and HTTPS setup.
2. In the public MCP gateway, keep `NABU_CLOUD_MCP_MODE=public` and set `NABU_PUBLIC_DOWNLOADS_ENABLED=true`. Merge a `files` grant for the verified OAuth subject and enrolled Windows device into `NABU_CLOUD_ADVANCED_GRANTS`. An example for a test account is `{"test-owner":{"test-pc":["files"]}}`. Leave experimental controls disabled. Never put access tokens in that grant.
3. The OAuth client needs explicit consent for `commander:files` in addition to `openid profile`. Verify the issuer supports that scope before enabling the rollout. Refresh the connector schema and check the two dedicated tools are visible.
4. In the enrolled agent's local JSON configuration set `"allow_downloads_list": true`. The normal default profile uses `%APPDATA%\NabuCommander\agent-central.json`. Keep the existing enrollment. The agent does not need a file root, file writes, desktop input or command execution. Stop the old agent before starting the preview in the interactive session. The restricted panel cannot grant this capability.
5. Confirm `device_status` includes `list_downloads` under the online Windows computer's `desktop_actions`. The separate `file_enabled` flag is unrelated to this operation.

## Verify the round trip

- Call `list_downloads` with only `device_id`. The request consumes a normal scoped job. Reject the first prompt locally and check for a failed result with no entries.
- Request again and approve on the Windows desktop within 30 seconds. The queued job expires within 90 seconds or at the original token expiry, whichever comes first.
- Call `downloads_result` with `request_id`. If `status` is `completed`, follow `next_offset` by passing it as `offset` with the same ID. Each page has up to 50 entries. The agent marks `truncated` if it hits 1,000 entries, the 100 KiB JSON limit or an unsupported name. Counts cover the returned set. An expired or unavailable result cannot establish an empty directory.
- A successful listing is stored only in gateway memory for five minutes. It is lost on gateway restart. Use one instance or sticky routing. Job metadata and exit status remain in normal history. A chat displaying names has its own retention.
- Remove the local switch and restart the agent, or disable the gateway switch and restart the gateway, to stop new access. Removing the grant blocks subsequent requests and result reads.

## Test from the src directory

```sh
go test ./...
go test -race -run TestDownloads .
go vet ./...
GOOS=windows GOARCH=amd64 go vet ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o nabu-windows-amd64.exe .
```

The automated tests use a temporary folder, simulated approval, and a mock OAuth service. Confirm folder resolution, the native prompt, and the linked-device flow separately on an interactive Windows desktop.
