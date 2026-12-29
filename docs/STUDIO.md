# Nabu Studio for macOS and Linux

Studio speaks Model Context Protocol (MCP). Its local tests and Blender scene builder work without a cloud account. The hosted tools require a gateway rollout, an authorized chat client and a live Studio session on the computer.

## Test on a Mac

Open **Connection → Studio · MCP** in the 0.6.11 source preview.

- **Test now** launches the bundled stdio server. It runs `/bin/date -u`, creates a new note, edits it and reads it back. The result includes a SHA-256 checksum.
- **Test on lock** waits up to two minutes for macOS to report a locked screen. Press Control–Command–Q, wait several seconds, unlock and check the result. The app reports lock state at the two endpoints of the test. A missing lock signal leaves the test unverified. This test runs locally and does not verify an online account.
- **Create .blend sample** makes a purple torus with the Blender installed in `/Applications/Blender.app`. Use **Show files** to find the scene. Open it in Blender and switch to Material Preview.
- **Choose stdio…** selects a trusted local MCP executable that starts without arguments. Alternatively, enter a trusted HTTPS MCP endpoint, or a local address such as `http://127.0.0.1:8878/mcp`. **List peer tools** checks discovery. **Send torus to peer** requires a peer that advertises `blender_scene` with `shape` and `color` arguments. A reply confirms the MCP call. Verify the scene at the destination.

Local output goes in `~/Library/Application Support/NabuCommander/Studio` on macOS or `$XDG_CONFIG_HOME/NabuCommander/Studio` on Linux (default `~/.config/NabuCommander/Studio`). Cloud jobs use a separate subdirectory per device. Only Nabu-generated note IDs are accepted. Each edit needs the hash from the previous write. Notes are plain UTF-8 text up to 32 KiB. Scenes always get new filenames.

## Connect a linked device

Select **Studio for this connection** and check the selected peer. If needed, enable local Blender. Choose **Reconnect**. A linked, offline profile can resume without browser verification when no login service manages it. A missing or invalid OpenSSH alias skips both SSH and deploy. **Connect without extras** clears the optional Finder, SSH and Studio selections. Use **Open workspace** for the browser dashboard.

A connected **other agent** can keep using the previous options. Use **Identify agent**, finish any work, then **Disconnect previous session**. Allow up to 45 seconds for a previous heartbeat to expire. Never start a second agent for the same profile. Check the profile, agent version and gateway capabilities in Connection. A reachable gateway, an online agent and tools available in chat are separate checks.

Studio stays active until disconnect, app exit or loss of the local process. It requests protection against idle sleep. A closed lid, explicit sleep, power loss and logout can interrupt the session. Sessions do not resume automatically. No access to the lock screen, keyboard, mouse or arbitrary shell commands is granted. Other permission prompts from macOS, the chat host, SSH and external services remain independent.

## Run without a graphical app

From the repository root, with Go 1.25 or later, try these local commands.

```sh
sh run.sh studio-check notes
sh run.sh studio-check blender
sh run.sh studio --allow checks,notes,blender
```

The last command waits for a stdio MCP client. Configure that client with an absolute executable path. On macOS an installed app provides the following configuration.

```json
{
  "mcpServers": {
    "nabu": {
      "command": "/Applications/Nabu Desktop Commander.app/Contents/MacOS/nabu-commander",
      "args": ["studio", "--allow", "checks,notes,blender"]
    }
  }
}
```

To use Nabu as the client, select a trusted executable or URL yourself. With no tool name it lists the available tools. An explicit tool name takes one JSON object on standard input. Only a local operator can select arbitrary tools and arguments this way.

```sh
sh run.sh version
cli="$PWD/bin/nabu-commander"
"$cli" mcp-client --stdio "$cli" -- studio --allow checks,notes,blender
printf '%s\n' '{"shape":"torus","color":"#814BFC"}' |
  "$cli" mcp-client --tool blender_scene --stdio "$cli" -- studio --allow blender
"$cli" mcp-client --http https://learn.microsoft.com/api/mcp
```

The last example lists the [Microsoft Learn public MCP tools](https://learn.microsoft.com/en-us/training/support/mcp-developer-reference). Use a dedicated trusted program for stdio. Its environment includes selected basic OS variables only. For a private HTTP peer, supply its exact URL in `NABU_STUDIO_PEER_URL` and the credential locally in `NABU_STUDIO_PEER_TOKEN`. A token is sent only to that URL. Redirects and URLs containing credentials, queries or fragments are rejected. Browser-based OAuth registration and legacy standalone SSE endpoints are outside the client.

## Connect two MCP servers

The HTTP server accepts loopback IPs, requires a private bearer token and rejects browser origins. Run it in one terminal and use the same local secret in the client environment. Keep it off public interfaces.

```sh
export NABU_STUDIO_TOKEN="$(openssl rand -hex 32)"
sh run.sh studio --listen 127.0.0.1:0 --allow checks,notes,blender
```

The server prints the chosen port to standard error. Set the peer variables in your local process manager for the chosen URL and token. Start a stdio bridge with `sh run.sh studio --allow peer --peer "$NABU_STUDIO_PEER_URL"`. For a trusted local executable without arguments, use `--peer-stdio /absolute/path/to/server` instead of `--peer`. In a closed network use a properly authenticated HTTPS endpoint for a remote peer.

| Granted group | Available local MCP tools | Behavior |
| --- | --- | --- |
| checks | `date`, `architecture`, `uptime` | Fixed programs with fixed arguments |
| notes | `create_note`, `edit_note` | Create with `text`. Replace with `note`, `expected_sha256` and `text` |
| blender | `blender_scene` | Cube, sphere, torus, cylinder or cone and a hex RGB color |
| peer | `peer_tools`, `peer_info`, `peer_scene` | List tools, call `get_scene_info` with no arguments or forward a typed `blender_scene` |

A third-party Blender MCP that only offers Python execution cannot receive a typed scene. Use Nabu's built-in scene builder for a new file. It starts [Blender in background mode](https://docs.blender.org/manual/en/4.3/advanced/command_line/arguments.html) with its packaged script. It leaves any open project untouched. Treat peer tool names and responses as untrusted data.

## Hosted gateway rollout

The existing OAuth gateway owns `/mcp` and `/v1/agent/*`. Deploying public pages alone leaves these routes unchanged. Studio is disabled by default. Before enabling it, confirm the registered client, OAuth issuer and connector support the required `openid profile commander:control` scopes. Follow the [review runbook](public-review-runbook.md) and test in staging first.

For a reviewed device, the public-mode gateway reads `NABU_STUDIO_GRANTS` as a JSON mapping from the exact OAuth subject to device IDs and grant groups. The placeholders below must match the account and device actually selected by the operator. No wildcards are accepted.

```json
{"example-subject":{"example-device-id":["checks","notes","blender","peer"]}}
```

1. Start a new connection with explicit local Studio selections. The authenticated link-status response lists the effective groups in `X-Nabu-Studio`.
2. Check `tools/list` on the deployed MCP and refresh the registered connector. It must advertise `studio_result` and each enabled tool prefixed with `studio_`.
3. With the authorized account, call `studio_date` with `device_id`. Poll `studio_result` with the returned `request_id`. Only a `done` result confirms the agent reported success.
4. Create and edit a fresh note and verify on disk. Disconnect the device, then check that new tasks are rejected. Remove the grant and restart the gateway to disable cloud Studio.

The gateway keeps these tasks in memory for at most three minutes, bounded by the authorization expiry. Queued requests expire after 30 seconds. Delivery is bound to the local session, and a lost response may leave the outcome unknown. Verify on disk before repeating a write. Studio notes and results pass through the gateway and chat provider. Do not put secrets in them.

## Verification

```sh
sh run.sh version
python3 scripts/test-studio.py "$PWD/bin/nabu-commander" --require-blender
(cd src && NABU_TEST_BLENDER=1 go test -race -count=1 -run TestStudio .)
```

The first test uses real local processes and two authenticated HTTP endpoints. It reopens the output in Blender and checks the mesh and its material color. The Go integration test uses an isolated HTTP gateway and simulated OAuth introspection. Neither test proves access to a production account.

Protocol references include the MCP [lifecycle](https://modelcontextprotocol.io/specification/2025-06-18/basic/lifecycle) and [transports](https://modelcontextprotocol.io/specification/2025-06-18/basic/transports).
