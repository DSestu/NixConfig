#!/usr/bin/env bash
# Bump one npm.nix entry to its package's `latest` dist-tag. For rea-agents,
# also moves the `rea` skill in agent-sources.nix to the matching
# rea-agents-<version> tag. Writes the PR title/branch/body to
# $GITHUB_OUTPUT (stdout when run locally). Prints nothing when current.
#
# Usage: ./scripts/npm-update.sh <name>
set -euo pipefail
name=$1
file=npm.nix
out=${GITHUB_OUTPUT:-/dev/stdout}

field() { nix eval --impure --raw --expr "(import ./$file).\"$name\".$1"; }
pkg=$(field package) old_ver=$(field version)
new_ver=$(curl -fsSL "https://registry.npmjs.org/$pkg/latest" | jq -r .version)
[ "$old_ver" = "$new_ver" ] && exit 0

sed -i "/^  $name = /,/^  };/ s/version = \"$old_ver\"/version = \"$new_ver\"/" "$file"

note=""
if [ "$name" = rea-agents ]; then
  agents=modules/home/dev/agent-sources.nix
  rea() { nix eval --impure --raw --expr "(import ./$agents { pkgs = {}; lib = {}; }).skillRepos.rea.$1"; }
  old_rev=$(rea rev) old_hash=$(rea hash)
  # Last line is the peeled commit (^{}) when the tag is annotated.
  new_rev=$(git ls-remote https://github.com/morluto/rea "refs/tags/rea-agents-$new_ver" "refs/tags/rea-agents-$new_ver^{}" | tail -1 | cut -f1)
  [ -n "$new_rev" ] || { echo "no rea-agents-$new_ver tag in morluto/rea" >&2; exit 1; }
  new_hash=$(nix flake prefetch --json "github:morluto/rea/$new_rev" | jq -r .hash)
  sed -i "s/$old_rev\"; # rea-agents-$old_ver/$new_rev\"; # rea-agents-$new_ver/; s|$old_hash|$new_hash|" "$agents"
  note="Also moves the \`rea\` skill to tag \`rea-agents-$new_ver\`. Check the Ghidra line REA expects against the \`ghidra\` pin in \`pins.nix\`."
fi

{
  echo "title=📦 npm: $name $old_ver → $new_ver"
  echo "branch=npm/$name/$new_ver"
  echo "body<<EOF"
  echo "Moves \`$pkg\` to its latest npm release: https://www.npmjs.com/package/$pkg/v/$new_ver"
  [ -z "$note" ] || { echo; echo "$note"; }
  echo "EOF"
} >> "$out"
