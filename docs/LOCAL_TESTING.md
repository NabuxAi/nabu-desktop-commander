# Local mode: let AI tools test your sites and apps

`nabu-commander local` is an MCP server for AI tools that run on the same
computer, such as Claude Code or Codex. It needs no gateway and no account.

It never touches your own browser, mouse or keyboard. Web pages open in a
separate Chrome that starts signed out and forgets everything when it closes.
Android apps run in an emulator.

## Install on Windows

Needs Chrome and Node.js. Android testing also needs the Android SDK.

    cd src
    go build -trimpath -o ..\bin\nabu-commander.exe .
    ..\installers\install-local-windows.ps1 -Exe ..\bin\nabu-commander.exe

The installer prints the one-line commands that connect Claude Code and Codex.
Sessions that are already open see the new tools after they reconnect or
restart. On macOS and Linux, install `chrome-devtools-mcp@1.17.0` with npm and
pass its script with `--browser-entry`; this has not been tested there yet.

## Tools

| Tool | What it does |
|---|---|
| `web_check` | Loads a page fresh at desktop and phone size and gives a verdict: HTTP status, console errors, failed requests, broken images, sideways scrolling, missing text, blank page. One screenshot per size. `audit` adds Lighthouse. |
| `web_open`, `web_look`, `web_do` | Walk through a flow: open, read, click, fill, type, press, wait for text, go back, answer dialogs, change size. |
| `web_run` | Runs a JavaScript function in the open test page. |
| `web_close` | Closes the test browser. It also closes after ten idle minutes. |
| `android_device` | Lists devices and emulators; starts and stops an emulator. |
| `android_app` | Installs an `.apk`, launches, stops or clears an app, opens a link. |
| `android_look`, `android_do` | Read the screen or the log; tap, swipe, type, press keys. |

## Options

- `--show` shows the test browser window.
- `--allow-phones` also allows real Android phones connected by cable. Without
  it only emulators are used.
- `--browser-entry`, `--adb` give the paths of the browser driver and of adb.

## Limits

- A tool can open any http or https address this computer can reach, including
  `localhost`. Connect only AI tools you already trust on this computer.
- `android_do` types plain English text only. Android's own input command does
  not accept other scripts, Persian included.
- An emulator is started read-only: nothing done in it is saved, so install the
  app again after each start.
- A started emulator uses about 2 GB of memory and a lot of processor time.
  Windows closes it together with the AI session, even after a crash; on macOS
  and Linux only a normal end does that.
- It does not control desktop programs or iPhones.

## Test

`go test .` in `src` runs the unit tests. Set `NABU_BROWSER_ENTRY` to the
driver script to also run `TestLocalWebLive` against a real Chrome.
