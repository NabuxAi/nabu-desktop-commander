# Sourced. Sets GO: $GO, then go on PATH, then the newest SDK in ~/sdk.
if [[ -z "${GO:-}" ]]; then
  GO="$(command -v go || true)"
  if [[ -z "$GO" ]]; then
    for sdk in "$HOME"/sdk/go*/bin "$HOME"/sdk/go*/go/bin; do
      [[ -x "$sdk/go" || -x "$sdk/go.exe" ]] && GO="$sdk/go"
    done
  fi
fi
[[ -n "$GO" ]] || { echo 'Go 1.25 or newer is needed (on PATH, in ~/sdk, or in $GO)' >&2; exit 2; }
export GO
