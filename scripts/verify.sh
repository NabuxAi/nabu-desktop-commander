#!/usr/bin/env bash
# Local checks of the whole repository; the CI workflow runs the quick set too.
#   verify.sh [--quick | --full] [--strict]
# --full (default) adds the cross builds, the update signing and the browser tests.
# --strict counts a skipped step as a failure. All output goes to a temporary directory.
set -uo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
full=1 strict=''
for option in "$@"; do
  case "$option" in
    --quick) full='' ;;
    --full) full=1 ;;
    --strict) strict=1 ;;
    *) echo "unknown option $option" >&2; exit 2 ;;
  esac
done
source scripts/find-go.sh

# A setting left in this shell would change what the tests see. NABU_DESKTOP_TEST would even move
# the real mouse.
for name in $(compgen -e | grep -E '^NABU' || true); do unset "$name"; done
python="$(command -v python3 || true)"
if [[ -z "$python" ]] || ! "$python" -c '' 2>/dev/null; then python="$(command -v python || true)"; fi
# The browser tests write their pictures beside the script or into the working directory.
export PYTHONDONTWRITEBYTECODE=1

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
before="$(git status --porcelain)"
failed=() skipped=()

step() { # title command...
  local title="$1" start=$SECONDS
  shift
  if "$@" > "$tmp/log" 2>&1; then
    echo "ok    $title ($((SECONDS - start)) s)"
  else
    echo "FAIL  $title"
    tail -n 60 "$tmp/log" | sed 's/^/      /'
    failed+=("$title")
  fi
}
skip() { echo "skip  $1: $2"; skipped+=("$1"); }
in_src() { (cd src && "$@"); }

vet() { in_src "$GO" vet ./...; }
tests() { in_src "$GO" test -count=1 -timeout 15m ./...; }
build() { in_src "$GO" build -o "$tmp/nabu-commander" .; }
real_page() { in_src env NABU_JOINT_BROWSER=1 "$GO" test -count=1 -timeout 6m -run '^TestJointDashboard$' .; }
cross() {
  local os arch
  for os in linux darwin windows; do
    for arch in amd64 arm64; do
      echo "$os/$arch"
      (cd src && export CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" && "$GO" vet . && "$GO" build -trimpath -o "$tmp/out-$os-$arch" .) || return 1
      rm -f "$tmp/out-$os-$arch"
    done
  done
}
plan_only() {
  bash deploy/deploy.sh plan --host example.invalid --container x --skip-verify --allow-dirty > "$tmp/plan" || return 1
  grep -q 'Nothing was changed' "$tmp/plan"
}

if [[ -f scripts/sync-ui.go ]]; then step 'shared page parts are in step' "$GO" run scripts/sync-ui.go -check; else skip 'shared page parts are in step' 'scripts/sync-ui.go is not there'; fi
step 'go vet' vet
step 'go test' tests
step 'go build' build
step 'shell scripts' bash -n deploy/deploy.sh scripts/verify.sh scripts/find-go.sh scripts/vendor-skydive.sh scripts/browser-check.sh macos/build.sh
step 'deploy plan stays a plan' plan_only
if command -v node > /dev/null; then
  for file in tests/connected-accounts.mjs tests/dashboard-surface.mjs; do
    if [[ -f "$file" ]]; then step "$file" node --test "$file"; else skip "$file" 'not there'; fi
  done
  step 'scripts/test-browser-dashboard.cjs' node scripts/test-browser-dashboard.cjs
else
  skip 'page scripts' 'node is missing'
fi

if [[ -n "$full" ]]; then
  step 'six targets' cross
  step 'update signing' "$GO" test scripts/sign-ota.go scripts/sign-ota_test.go
  if command -v node > /dev/null; then step 'tests/dashboard-surface-browser.mjs' node tests/dashboard-surface-browser.mjs; else skip 'tests/dashboard-surface-browser.mjs' 'node is missing'; fi
  if command -v node > /dev/null; then step 'the page with the real gateway and agent' real_page; else skip 'the page with the real gateway and agent' 'node is missing'; fi
  if [[ -n "$python" ]]; then
    step 'scripts/test-browser-crm-report.py' "$python" scripts/test-browser-crm-report.py
    step 'android release check' "$python" -m unittest discover -s android -p 'test_release_preflight.py'
    for file in tests/connected_accounts_browser.py; do
      if [[ ! -f "$file" ]]; then skip "$file" 'not there'
      elif ! "$python" -c 'import playwright' 2> /dev/null; then skip "$file" 'Playwright is missing'
      else step "$file" env -C "$tmp" "$python" "$PWD/$file"; fi
    done
  else
    skip 'python tests' 'python is missing'
  fi
fi

if [[ "$(git status --porcelain)" != "$before" ]]; then
  echo 'FAIL  the checks changed the working tree'
  failed+=('clean tree')
fi
echo
echo "${#failed[@]} failed, ${#skipped[@]} skipped"
[[ ${#failed[@]} -eq 0 && ( -z "$strict" || ${#skipped[@]} -eq 0 ) ]]
