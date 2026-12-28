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
sh ./run.sh
```

The Linux portable bundle uses `./nabu` inside its extracted `nabu-linux/` folder. Both launchers try `127.0.0.1:8787` and automatically select a free loopback port if 8787 is busy. **Use the URL printed at startup**, including its actual port.

In a second private terminal on the same host and under the same user, run the printed token command. From the source folder you can also run `sh ./run.sh local --show-token`. Inside the portable folder use `./nabu local --show-token`.

For a remote server, run the printed SSH command on **your own computer**. Substitute your SSH destination for `user@server` and keep the tunnel open. If the local end is busy, change only the first port in the forwarding rule and use that port in your browser. Leave the server’s HTTP port private.

Open the dashboard and paste the token into **Administrator token**. On the same host and port, `/landing` shows the product page, `/pilot` opens the board, and `/health` returns `{"status":"ok"}` without authentication.

To keep a stable address for an enrolled agent, choose an explicit port with `sh ./run.sh local --port 8877` or `./nabu local --port 8877`. Startup fails if that port is busy. If you change the listening port, update the SSH tunnel and the agent’s server URL.

### Enroll an agent

The gateway starts empty. To connect an authorized device, enroll it from the private dashboard. Save the downloaded `agent.json` on the machine that will run the agent. Inspect its server URL and permissions before starting. A profile with a `127.0.0.1` address points to the agent's own machine, so run this agent on the gateway host or set up a tunnel on the agent host. For a separate networked device, configure an HTTPS gateway URL with a trusted certificate.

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
