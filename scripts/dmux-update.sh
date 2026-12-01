#!/usr/bin/env bash
# Bump modules/home/dev/dmux to dmux's latest npm release: version, tarball
# hash, regenerated package-lock.json and npmDepsHash. Writes the PR
# title/branch/body to $GITHUB_OUTPUT (stdout when run locally). Prints
# nothing when current.
#
# Usage: ./scripts/dmux-update.sh [dmux]   (name ignored; update-deps passes it)
set -euo pipefail
dir=modules/home/dev/dmux
file=$dir/default.nix
out=${GITHUB_OUTPUT:-/dev/stdout}

old_ver=$(sed -n 's/^  version = "\(.*\)";$/\1/p' "$file")
new_ver=$(curl -fsSL https://registry.npmjs.org/dmux/latest | jq -r .version)
[ "$old_ver" = "$new_ver" ] && exit 0

url="https://registry.npmjs.org/dmux/-/dmux-$new_ver.tgz"
old_src=$(sed -n '/src = fetchurl/,/};/ s/^ *hash = "\(.*\)";$/\1/p' "$file")
old_deps=$(sed -n 's/^ *npmDepsHash = "\(.*\)";$/\1/p' "$file")
new_src=$(nix store prefetch-file --json "$url" | jq -r .hash)

# Lockfile from runtime deps only, matching default.nix's postPatch.
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsSL "$url" | tar xz -C "$tmp"
jq 'del(.devDependencies)' "$tmp/package/package.json" > "$tmp/package.json"
mv "$tmp/package.json" "$tmp/package/package.json"
(cd "$tmp/package" && nix shell nixpkgs#nodejs -c npm install --package-lock-only --ignore-scripts)
cp "$tmp/package/package-lock.json" "$dir/package-lock.json"
new_deps=$(nix run nixpkgs#prefetch-npm-deps -- "$dir/package-lock.json" 2>/dev/null)

sed -i "s/^  version = \"$old_ver\";/  version = \"$new_ver\";/; s|$old_src|$new_src|; s|$old_deps|$new_deps|" "$file"

{
  echo "title=📦 npm: dmux $old_ver → $new_ver"
  echo "branch=npm/dmux/$new_ver"
  echo "body<<EOF"
  echo "Moves dmux to its latest npm release: https://www.npmjs.com/package/dmux/v/$new_ver"
  echo
  echo "Build before merging: \`fish-pane-bootstrap.patch\` and \`resize-hook-nonblocking.patch\` may no longer apply."
  echo "EOF"
} >> "$out"
