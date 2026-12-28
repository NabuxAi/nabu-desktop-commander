# Run Commander from a terminal

Use a regular account on Linux or macOS. No desktop session, system service or global installation is required. Choose **private dashboard** to keep the gateway on this machine, or **cloud agent** to connect this machine to an existing Nabu account.

Run the examples from the repository root with Go 1.25 or later. `sh ./run.sh` compiles the Go module into `bin/nabu-commander` and runs it in the foreground. It preserves your working directory for relative file paths. If you already have a trusted executable for your OS and CPU from this revision, replace `sh ./run.sh` with its path and use the explicit `local` command. That executable runs without Go or the source tree.

For example, if your verified executable is named `nabu-commander`, start it directly.

```sh
chmod u+x ./nabu-commander
./nabu-commander local
```

In another terminal on the same host, use `./nabu-commander local --show-token`.

## Private dashboard

Start the gateway and leave the terminal open.

```sh
sh ./run.sh local
```

In a second private terminal on the same machine, under the same user, read the dashboard token.

```sh
sh ./run.sh local --show-token
```

Open [the dashboard](http://127.0.0.1:8787/) and paste the token into the administrator sign-in field. The [product page](http://127.0.0.1:8787/landing) and [Pilot board](http://127.0.0.1:8787/pilot) are served by the same process. Confirm reachability with `curl -fsS http://127.0.0.1:8787/health`. The health endpoint returns `{"status":"ok"}` without requiring a token.

The server binds to IPv4 loopback only. To use a remote Linux host, start Commander there, then run this on **your own computer**, substituting your SSH username and host. Keep the tunnel open while using the same dashboard URL in your browser.

```sh
ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:8787:127.0.0.1:8787 user@server
```

If the port is busy, choose another port such as `sh ./run.sh local --port 8877`. Use that port in the URL, SSH tunnel and device profile. No inbound HTTP firewall rule is needed. Do not expose the administrator console on a public interface.

### Enroll an agent

The gateway starts empty. To connect an authorized device, enroll it from the private dashboard. Save the downloaded `agent.json` on the machine that will run the agent. Inspect its server URL and permissions before starting. A profile with `http://127.0.0.1:8787` points to the agent's own machine, so run this agent on the gateway host or set up a tunnel on the agent host. For a separate networked device, configure an HTTPS gateway URL with a trusted certificate.

```sh
chmod 600 ./agent.json
sh ./run.sh agent --config ./agent.json
```

A headless Linux machine can report status. If the profile enables the diagnostics policy, the private console can also run the fixed argument array `["nabu-check","system"]`. Linux checks use `/usr/bin/uptime` for `system`, `/bin/df` for `disks` and `/bin/ps` for `processes`. Minimal server images may lack these utilities or the expected command options.

Desktop navigation requires an interactive session. Leave file roots empty and desktop controls off unless you intend to grant them. The dashboard's administrator token must never go into the agent profile.

Press Ctrl+C in each terminal to stop the corresponding process. Stopping an agent leaves its enrollment in place. Use the dashboard to revoke a device you no longer authorize.

### Data and troubleshooting

- On Linux the default directory is `${XDG_CONFIG_HOME:-$HOME/.config}/nabu-commander/local`. On macOS it is `~/Library/Application Support/nabu-commander/local`.
- The first start creates a private `admin.token`. The gateway saves enrollments and job data in `state.json` as changes occur. Keep both outside version control. Terminal output from `--show-token` is sensitive.
- To isolate a separate gateway, use `--data-dir "$HOME/nabu-lab"` on both the start and `--show-token` commands. Use a private, user-owned directory with mode `0700` and files with mode `0600`. A second `local` process cannot share the same active directory.
- If the key is damaged or exposed, stop the gateway and move `admin.token` into secure storage. The next start generates a new key and retains `state.json`. Protect backups as carefully as the original files.
- `local` uses its own key and requires private mode. For a separately managed installation with an existing `NABULINK_ADMIN_TOKEN` and state file, use `sh ./run.sh gateway --listen 127.0.0.1:8787 --state /path/to/state.json`. Never run two gateways against the same state file.

## Cloud agent on a server without a browser

This is an optional, outbound HTTPS connection to the hosted Nabu service. You need network access and a Nabu account. Run this only for a machine you intend to enroll.

```sh
sh ./run.sh connect --no-browser
```

On first use, open the private verification URL from the terminal in your own browser, sign in, check the device and confirm within ten minutes. Keep the URL out of shared logs. The agent stays in the foreground. Stop it with Ctrl+C. To pair and exit without starting the agent, use `sh ./run.sh verify --no-browser`.

A new server profile enables the three fixed diagnostics and leaves desktop navigation, unrestricted shell commands and file access disabled. Its Linux path is `${XDG_CONFIG_HOME:-$HOME/.config}/NabuCommander/headless/agent-central.json`. Re-running the same command reuses that profile. The cloud agent uses the permissions supported by the deployed gateway and your linked account.

On Linux and macOS only one browserless pairing or connection can use a given server profile at once. Stop the foreground process with Ctrl+C before starting a new one. Starting an agent manually with a raw configuration uses a different command and does not participate in this lock.
