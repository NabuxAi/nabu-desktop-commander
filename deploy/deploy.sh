#!/usr/bin/env bash
# Puts a release of the gateway on its server, and takes it back. Read deploy/README.md first.
#
#   deploy.sh inspect  --host H                          look only
#   deploy.sh plan     --host H                          print everything a release would do
#   deploy.sh plan     --host H --apply                  do it
#   deploy.sh rollback --host H --to STAMP [--apply]     back to the container before release STAMP
#
# Options: --container NAME, --base DIR, --site URL, --skip-verify, --allow-dirty, --yes
# Nothing is sent anywhere without --apply (inspect only reads). No secret is read or printed.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

command="${1:-plan}"
[[ $# -gt 0 ]] && shift
host='' container=nabu-commander-gateway base=/opt/nabu-commander-gateway site=https://link.nabuxai.com
to='' apply='' yes='' skip_verify='' allow_dirty=''
die() { echo "deploy.sh: $*" >&2; exit 1; }
while [[ $# -gt 0 ]]; do
  case "$1" in
    --host | --container | --base | --site | --to)
      [[ $# -ge 2 ]] || die "$1 needs a value"
      printf -v "${1#--}" '%s' "$2"; shift 2 ;;
    --apply) apply=1; shift ;;
    --yes) yes=1; shift ;;
    --skip-verify) skip_verify=1; shift ;;
    --allow-dirty) allow_dirty=1; shift ;;
    *) die "unknown option $1" ;;
  esac
done
[[ "$host" =~ ^[A-Za-z0-9][A-Za-z0-9@._-]*$ ]] || die '--host is needed'
[[ "$container" =~ ^[A-Za-z0-9][A-Za-z0-9_.-]*$ ]] || die 'bad --container'
[[ "$base" =~ ^/[A-Za-z0-9/_.-]+$ && "$base" != *..* ]] || die 'bad --base'
[[ "$site" =~ ^https://[A-Za-z0-9.-]+$ ]] || die 'bad --site'

ssh_run() { ssh -o BatchMode=yes -o ConnectTimeout=15 "$host" "$@"; }

# remote TITLE: the script on stdin runs on the server, or is only printed.
remote() {
  local script
  script="$(cat)"
  printf '\n== %s\n' "$1"
  if [[ -z "$apply" ]]; then
    printf '%s\n' "$script" | sed 's/^/   /'
    return
  fi
  { printf 'set -euo pipefail\nbase=%q container=%q stamp=%q\n' "$base" "$container" "$stamp"
    printf '%s\n' "$script"; } | ssh_run bash -s
}

confirm() {
  [[ -n "$apply" && -z "$yes" ]] || return 0
  local answer
  printf '\nThis changes the live gateway on %s. Type the host name to go on: ' "$host"
  read -r answer
  [[ "$answer" == "$host" ]] || die 'stopped, nothing was changed'
}

# check_site: what a visitor and an AI client see.
check_site() {
  printf '\n== check %s\n' "$site"
  if [[ -z "$apply" ]]; then echo '   / /connect /privacy /health /mcp (tools/list 200, anonymous tools/call 401), private paths 404'; return; fi
  local bad=0 path code
  expect() { # want path [curl options]
    local want="$1" path="$2"; shift 2
    code="$(curl -s -o /dev/null -m 20 -w '%{http_code}' "$@" "$site$path" || true)"
    if [[ "$code" == "$want" ]]; then echo "   ok   $code $path"; else echo "   BAD  $code $path (want $want)"; bad=1; fi
  }
  for path in / /connect /pricing /privacy /terms /support /health /.well-known/oauth-protected-resource/mcp; do expect 200 "$path"; done
  for path in /landing /v1/devices /v1/jobs /v1/mcp/status; do expect 404 "$path"; done
  expect 200 /mcp -H 'Content-Type: application/json' -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'
  expect 401 /mcp -H 'Content-Type: application/json' -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"device_status","arguments":{}}}'
  return "$bad"
}

rollback() {
  remote 'back to the container that ran before' <<'REMOTE'
old="$container-before-$stamp"
docker rm "$container-next-$stamp" >/dev/null 2>&1 || true
missing=''
if docker container inspect "$old" >/dev/null 2>&1; then
  if docker container inspect "$container" >/dev/null 2>&1; then
    docker stop -t 10 "$container" >/dev/null
    docker rename "$container" "$container-failed-$stamp"
  fi
  docker rename "$old" "$container"
else
  missing=1
  echo "there is no container $old; $container stays" >&2
fi
docker start "$container" >/dev/null # also when a switch broke off after the stop
for i in $(seq 30); do
  if docker exec "$container" wget -qO- http://127.0.0.1:8792/health 2>/dev/null; then echo; [ -z "$missing" ]; exit; fi
  sleep 1
done
echo 'the old container does not answer' >&2
exit 1
REMOTE
}

case "$command" in
inspect)
  ssh_run bash -s -- "$container" "$base" <<'REMOTE'
docker ps -a --filter "name=$1" --format '{{.Names}}  {{.Image}}  {{.Status}}'
docker inspect "$1" --format 'command: {{json .Config.Cmd}}{{"\n"}}user: {{.Config.User}}{{"\n"}}{{range .Mounts}}mount: {{.Source}} -> {{.Destination}} (writable {{.RW}}){{"\n"}}{{end}}'
docker inspect "$1" --format '{{range .Config.Env}}{{println .}}{{end}}' | sed -n 's/^\(N[A-Z_]*\)=.*/setting: \1/p'
docker exec "$1" /opt/nabu-commander version
ls -la --time-style=long-iso "$2" "$2/releases" 2>/dev/null
REMOTE
  ;;

rollback)
  [[ "$to" =~ ^[0-9]{8}T[0-9]{6}Z$ ]] || die '--to is needed: the stamp of the release to take back'
  stamp="$to"
  confirm
  rollback
  echo
  echo 'The state file was left as it is. An older gateway drops personal tokens from it.'
  ;;

plan)
  cd "$root"
  version="$(sed -n 's/^var version = "\(.*\)"$/\1/p' src/version.go)"
  [[ -n "$version" ]] || die 'no version in src/version.go'
  if [[ -n "$(git status --porcelain)" && -z "$allow_dirty" ]]; then die 'the working tree has changes; commit them or pass --allow-dirty'; fi
  stamp="$(date -u +%Y%m%dT%H%M%SZ)"
  echo "Release $version, commit $(git rev-parse --short HEAD), stamp $stamp, host $host"
  if [[ -z "$skip_verify" ]]; then bash scripts/verify.sh --quick; fi

  out="$(mktemp -d)"
  trap 'rm -rf "$out"' EXIT
  printf '\n== build\n'
  if [[ -n "$apply" ]]; then
    # shellcheck source=scripts/find-go.sh
    source scripts/find-go.sh
    (cd src && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 "$GO" build -trimpath -ldflags "-s -w -X main.version=$version" -o "$out/nabu-commander" .)
    cp deploy/nginx.conf deploy/settings.env "$out/"
    (cd "$out" && sha256sum nabu-commander nginx.conf settings.env > SHA256SUMS && cat SHA256SUMS)
  else
    echo '   linux/amd64, no cgo, outside the repository'
  fi
  confirm

  remote 'make room for the release' <<'REMOTE'
umask 077
mkdir -p "$base/releases/$stamp"
REMOTE
  printf '\n== upload nabu-commander, nginx.conf, settings.env, SHA256SUMS to %s/releases/%s\n' "$base" "$stamp"
  if [[ -n "$apply" ]]; then scp -q -o BatchMode=yes "$out"/* "$host:$base/releases/$stamp/"; fi

  remote 'try the new release beside the live one, without network, on a copy of the state' <<'REMOTE'
cd "$base/releases/$stamp"
sha256sum -c --quiet SHA256SUMS
chmod 755 nabu-commander
chmod 644 nginx.conf
cat > run.sh <<'RUN'
# The gateway comes back by itself when it stops; nginx is the main process.
(while :; do
  /opt/nabu-commander gateway --listen 127.0.0.1:8791 --state /state/state.json
  echo "gateway stopped with status $?, starting it again" >&2
  sleep 2
done) &
exec nginx -c /opt/nabu-nginx.conf -g 'daemon off;'
RUN
chmod 644 run.sh
cat > create.sh <<'CREATE'
# create.sh NAME STATE_DIR DOCKER_OPTIONS...: the container of this release
name="$1" state="$2"
shift 2
here="$(cd "$(dirname "$0")" && pwd)"
docker create --name "$name" --user 101:101 --read-only --tmpfs /tmp:rw,nosuid,nodev,mode=1777,size=384m --memory 1g \
  --cap-drop ALL --security-opt no-new-privileges:true --log-opt max-size=10m --log-opt max-file=3 \
  --env-file "$here/../../gateway.env" --env-file "$here/settings.env" \
  --mount "type=bind,src=$here/nabu-commander,dst=/opt/nabu-commander,readonly" \
  --mount "type=bind,src=$here/nginx.conf,dst=/opt/nabu-nginx.conf,readonly" \
  --mount "type=bind,src=$here/run.sh,dst=/opt/run.sh,readonly" \
  --mount "type=bind,src=$state,dst=/state" \
  --health-cmd 'wget -qO- http://127.0.0.1:8792/health || exit 1' --health-interval 30s --health-timeout 5s --health-retries 3 \
  --entrypoint /bin/sh "$@" "$(cat "$here/image")" /opt/run.sh >/dev/null
CREATE
docker inspect "$container" --format '{{.Image}}' > image
trial="$container-trial-$stamp"
mkdir trial-state
cp ../../state/state.json trial-state/
chown -R 101:101 trial-state
trap 'docker rm -f "$trial" >/dev/null 2>&1 || true; rm -rf "$base/releases/$stamp/trial-state"' EXIT
bash create.sh "$trial" "$PWD/trial-state" --network none
docker start "$trial" >/dev/null
ok=''
for i in $(seq 30); do
  if docker exec "$trial" wget -qO- http://127.0.0.1:8792/health 2>/dev/null; then ok=1; echo; break; fi
  sleep 1
done
if [ -z "$ok" ]; then docker logs --tail 40 "$trial" >&2; echo 'the new release does not start; the live one was not touched' >&2; exit 1; fi
docker exec "$trial" /opt/nabu-commander version
docker exec "$trial" wget -qO- --header 'Content-Type: application/json' --post-data '{"jsonrpc":"2.0","id":1,"method":"tools/list"}' http://127.0.0.1:8792/mcp | grep -o '"name":"[a-z_]*"' | tr '\n' ' '
echo
REMOTE

  switched=''
  give_back() {
    [[ -n "$switched" ]] || return 0
    echo 'The new release failed its check. Going back.' >&2
    rollback || true
  }
  if [[ -n "$apply" ]]; then switched=1; fi
  if ! remote 'switch: stop the live container, keep it, start the new one' <<'REMOTE'
cd "$base/releases/$stamp"
bash create.sh "$container-next-$stamp" "$base/state" --network "$(docker inspect "$container" --format '{{.HostConfig.NetworkMode}}')" --restart unless-stopped
docker stop -t 10 "$container" >/dev/null
cp -p "$base/state/state.json" state.json.before
docker rename "$container" "$container-before-$stamp"
docker rename "$container-next-$stamp" "$container"
docker start "$container" >/dev/null
for i in $(seq 30); do
  if docker exec "$container" wget -qO- http://127.0.0.1:8792/health 2>/dev/null; then echo; exit 0; fi
  sleep 1
done
docker logs --tail 40 "$container" >&2
exit 1
REMOTE
  then give_back; exit 1; fi

  if [[ -n "$apply" ]]; then sleep 3; fi
  if ! check_site; then give_back; exit 1; fi
  echo
  # The copy was made while requests could be open, and an open request holds its text.
  remote 'the release is good: remove the copy of the state' <<'REMOTE'
rm -f "$base/releases/$stamp/state.json.before"
REMOTE
  if [[ -n "$apply" ]]; then
    echo "Release $version runs. Way back: deploy/deploy.sh rollback --host $host --to $stamp --apply"
  else
    echo 'Nothing was changed. Add --apply to do it.'
  fi
  ;;
*) die "unknown command $command" ;;
esac
