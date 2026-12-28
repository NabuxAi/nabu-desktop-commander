#!/bin/sh
# Make a portable development build. Publishing signed updates is a separate workflow.
set -eu
root=$(CDPATH='' cd -P "$(dirname "$0")/.." && pwd)
output=${1:-"$root/bin"}
mkdir -p "$output"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
dist="$work/nabu-linux"
mkdir -p "$dist/bin" "$dist/docs"
for arch in amd64 arm64; do
    CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -C "$root/src" -trimpath -ldflags="-s -w" -o "$dist/bin/nabu-$arch" .
done
cp "$root/LICENSE" "$root/readme.me" "$root"/src/web/*-OFL.txt "$dist/"
cp "$root/docs/linux.md" "$dist/docs/"
cat >"$dist/nabu" <<'SH'
#!/bin/sh
set -eu
umask 077
case "$(uname -s)/$(uname -m)" in
    Linux/x86_64|Linux/amd64) arch=amd64 ;;
    Linux/aarch64|Linux/arm64) arch=arm64 ;;
    *) echo 'This bundle requires 64-bit Linux on x86 or ARM.' >&2; exit 1 ;;
esac
root=$(CDPATH='' cd -P "$(dirname "$0")" && pwd)
if [ "$#" -eq 0 ]; then set -- local; fi
exec "$root/bin/nabu-$arch" "$@"
SH
cat >"$dist/README.txt" <<'TEXT'
Nabu Commander | Linux portable preview | amd64 and arm64
Run from this folder. This development build has no publisher signature.
No Go toolchain, desktop app, root privileges or system services required.

  ./nabu                          Try 127.0.0.1:8787, then a free port if busy
  ./nabu local --port 8877        Require this exact port or exit
  ./nabu local --show-token       Read your sign-in key in a second private terminal
  ./nabu agent --config FILE      Run the enrolled device in the foreground
  ./nabu connect --no-browser     Pair to a Nabu account using a second browser
  ./nabu update --status          Inspect the local build offline

Use the dashboard URL printed at startup. On a remote server, copy the printed SSH
command to your own computer, replace user@server and leave the tunnel open.
Read the token in a second private terminal on the gateway host as the same user.
For the enclosed guides, use ./nabu instead of sh ./run.sh.
Press Ctrl+C to stop. Keep sign-in keys, agent.json and verification links private.
TEXT
# Keep the dashboard's source-folder examples usable in the standalone archive.
cp "$dist/nabu" "$dist/run.sh"
chmod 755 "$dist/nabu" "$dist/run.sh" "$dist/bin/nabu-amd64" "$dist/bin/nabu-arm64"
tar -C "$work" -czf "$output/Nabu-Linux.tar.gz" nabu-linux
