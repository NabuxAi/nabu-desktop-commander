#!/bin/bash
# Recover a locally installed Commander when Quit & Reopen does not finish.
set -euo pipefail
target='/Applications/Nabu Desktop Commander.app'
bundle='com.nabuxai.commander.mac'

fail() { echo "$*" >&2; exit 1; }
verify_installation() {
    [[ -d "$target" && ! -L "$target" ]] || fail "Missing app in /Applications."
    /usr/bin/codesign --verify --deep --strict "$target"
    [[ "$(/usr/bin/plutil -extract CFBundleIdentifier raw -o - "$target/Contents/Info.plist")" = "$bundle" ]] ||
        fail "Unexpected bundle identifier."
}

# Use a fresh application list on each poll. A previous NSRunningApplication
# can still report isTerminated=false after the process has exited.
commander_state() {
    /usr/bin/osascript -l JavaScript - "$target" "$bundle" "$@" <<'JXA'
ObjC.import('AppKit')
function run(argv) {
    const [path, identifier, action, expected] = argv
    const apps = $.NSRunningApplication.runningApplicationsWithBundleIdentifier(identifier)
    // The JXA bridge may return the collection count as a string.
    const count = Number(apps.count)
    if (count === 0) return 'closed'
    if (count !== 1) throw Error('Close other copies of Commander first.')
    const app = apps.objectAtIndex(0)
    if (ObjC.unwrap(app.bundleURL.path) !== path ||
        ObjC.unwrap(app.executableURL.path) !== path + '/Contents/MacOS/NabuCommander') {
        throw Error('A different copy is open. Close it first.')
    }
    const pid = String(app.processIdentifier)
    if (action === 'quit') {
        app.terminate
    } else if (action === 'review' && pid === expected) {
        const ui = Application.currentApplication()
        ui.includeStandardAdditions = true
        const answer = ui.displayDialog(
            'Nabu did not quit. Force quitting may interrupt a connection or discard unsaved changes. Close only Nabu Desktop Commander?',
            {buttons: ['Cancel', 'Close Nabu'], defaultButton: 'Cancel', cancelButton: 'Cancel'})
        if (answer.buttonReturned !== 'Close Nabu') throw Error('Cancelled.')
        if (!app.isTerminated) app.forceTerminate
    }
    return (app.isFinishedLaunching ? 'ready-' : 'starting-') + pid
}
JXA
}

wait_for_exit() {
    for ((i=0; i<24; i++)); do
        current="$(commander_state status)"
        [[ "${current#*-}" = "$original" ]] || return 0
        /bin/sleep 0.5
    done
}

verify_installation
current="$(commander_state quit)"
original="${current#*-}"
if [[ "$current" != closed ]]; then
    wait_for_exit
    if [[ "${current#*-}" = "$original" ]]; then
        commander_state review "$original" >/dev/null
        wait_for_exit
        [[ "${current#*-}" != "$original" ]] || fail "Commander is still closing."
    fi
fi
verify_installation
# A normal launch avoids a modal control prompt during permission setup.
if [[ "$(commander_state status)" = closed ]]; then
    /usr/bin/open "$target"
fi
for ((i=0; i<24; i++)); do
    current="$(commander_state status)"
    if [[ "$current" = ready-* && "${current#*-}" != "$original" ]]; then
        echo "Reopened $target. Choose Permissions > Check again."
        exit 0
    fi
    /bin/sleep 0.5
done
fail "Could not confirm that Commander finished launching."
