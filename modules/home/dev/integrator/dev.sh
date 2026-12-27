#!/usr/bin/env bash
# Work on the integrator without a NixOS switch.
#
#   ./dev.sh          test, build, and make every `integrator` call use this build
#   ./dev.sh restart  the same, then restart the running integrators
#   ./dev.sh off      go back to the installed version
#
# The page and the skill are read from here: after editing them, just reload.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"
base=${XDG_STATE_HOME:-$HOME/.local/state}/integrator
cache=${XDG_CACHE_HOME:-$HOME/.cache}/integrator-dev
mkdir -p "$base" "$cache"

units() { systemctl --user list-units --type=service --state=running --plain --no-legend | grep -E '/integrator start' | cut -d' ' -f1; }

if [ "${1:-}" = off ]; then
  rm -f "$base/dev"
  echo "Installed version is used again. Restart running integrators to apply it."
  exit
fi

# Go of the pinned nixpkgs. The link keeps it from being garbage collected.
[ -x "$cache/go/bin/go" ] || nix build --inputs-from ../../../.. nixpkgs#go --out-link "$cache/go"
export CGO_ENABLED=0 GOTOOLCHAIN=local PATH="$cache/go/bin:$PATH"
go vet ./... & vet=$!
go test ./... >"$cache/test.log" 2>&1 & tests=$!
go build -ldflags "-X main.devDir=$PWD" -o "$cache/integrator.new" .
wait $vet
wait $tests || { grep -v '^ok' "$cache/test.log"; exit 1; }
mv "$cache/integrator.new" "$cache/integrator" # running ones keep the old file
ln -sfn "$cache/integrator" "$base/dev"
echo "Development build is in use."

if [ "${1:-}" = restart ]; then
  units | xargs -r systemctl --user restart
fi
