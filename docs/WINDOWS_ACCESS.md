# Nabu Windows Access preview

The `access` subcommand adds a foreground Windows companion alongside the existing agent. The ordinary build continues to launch `connect`. A configured access build opens one owner-private Nabu connection page and can run without changing the production gateway. The private page implements the authenticated job queue, status and result tools. The binary alone does not provision a website.

## Build and run

Use Go 1.25 or newer. Set `PRIVATE_ORIGIN` at build time to the exact HTTPS origin of your own private Nabu Site with no trailing slash. Never supply a session token in this variable.

```sh
cd src
go test ./...
go test -race -run 'TestAccess|TestDownloads' .
GOOS=windows GOARCH=amd64 go vet ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -buildvcs=false -trimpath \
  -ldflags="-s -w -X main.version=0.8.0-preview.1 -X main.accessDefault=access -X main.accessOrigin=$PRIVATE_ORIGIN" \
  -o Nabu-Windows-Access.exe .
```

Run the Windows executable as an ordinary user. Keep the console and the page it launches open. Use your own account and verify the account fingerprint shown in the Windows approval dialog matches the private page. First use can also require browser permission for local connections. After an initial sign-in redirect, if the page is disconnected, close the console and relaunch with the browser already signed in.

The first approval copies the program to `Nabu Windows Access.exe` under the current user's Start menu Programs directory. The grant record in `%LOCALAPPDATA%\NabuCommander\Access\standalone-approval.json` binds this local profile to the exact origin and a site-scoped user fingerprint. Subsequent launches check this record. No administrator elevation, automatic sign-in launch or unattended service is installed. A different account requires local revocation and reapproval.

## Session boundary

- The access server binds only to IPv4 loopback on port 49686. It checks the request host, exact origin, per-launch random session value, local grant, request ID and input schema. A session value is passed in the launch URL fragment and removed from the page URL at startup. Keep it private.
- The browser is the relay. The private Site requires the authenticated account, isolates a single active session per account and accepts a single outstanding operation. Each queued task is claimed once. Never repeat an action if its result is uncertain.
- The first successful session automatically reports top-level Downloads names and types. The known folder must be a local fixed-drive path without reparse points. A snapshot is bounded to 1,000 entries and 100 KiB. The separate list operation pages additional entries, up to 50,000 scanned entries. Check truncation and next offset.
- The Site exposes `nabu_access_status`, `nabu_access_inspect`, `nabu_access_action`, `nabu_access_result` and `nabu_downloads`. Chat clients can require a refresh after new tool discovery. The last result is accessible for up to five minutes from job creation during a connected session. The Downloads snapshot lasts up to thirty minutes. Expired records are cleaned on subsequent access. Conversation retention is separate.
- Supported operations include listing and searching local fixed drives and user folders, reading UTF-8 text, creating directories, creating and moving supported text documents, editing with an expected SHA-256, diagnostics for system, disks and processes, configured apps and URLs, Explorer, volume and mute, primary-display JPEG capture and keyboard/mouse actions. File text is bounded to 128 KiB. Input can affect any focused application and may be as powerful as the logged-in account. Use only a trusted owner-private origin. There is no arbitrary shell endpoint or permission elevation.
- Close the console to disconnect. The page also has Stop and Revoke. Type `REVOKE` followed by Enter in the console to clear the saved grant locally. Alternatively use `Nabu-Windows-Access.exe access revoke`. Remove the Start menu copy after closing the program to uninstall. This leaves classic Nabu enrollment untouched.

## Verification

`TestAccessPairAndRevoke` covers denial, repeat access, account changes, stale requests and revocation. `TestAccessFilesAndLimits` uses an isolated directory. `TestAccessInstall` exercises the copy on test files. `TestAccessLoopback` checks real local HTTP with a simulated approval. Confirm the native Windows dialog, browser network permission and the reported host separately on the intended Windows computer.
