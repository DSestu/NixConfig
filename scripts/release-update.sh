#!/usr/bin/env bash
# Bump one releases.nix entry to its repo's latest stable GitHub release
# (pre-releases are skipped unless the entry sets `prerelease = true`). Rewrites releases.nix in place and writes the
# PR title/branch/body to $GITHUB_OUTPUT (stdout when run locally). Prints
# nothing when current.
#
# Usage: ./scripts/release-update.sh <name>     (needs gh auth)
set -euo pipefail
name=$1
file=releases.nix
out=${GITHUB_OUTPUT:-/dev/stdout}

field() { nix eval --impure --raw --expr "(import ./$file).\"$name\".$1"; }
owner=$(field owner) repo=$(field repo)
old_ver=$(field version) old_hash=$(field hash)

if [ "$(nix eval --impure --expr "(import ./$file).\"$name\".prerelease or false")" = true ]; then
  # Newest release of any kind (the list is newest first).
  tag=$(gh api "repos/$owner/$repo/releases?per_page=1" --jq '.[0].tag_name')
else
  tag=$(gh api "repos/$owner/$repo/releases/latest" --jq .tag_name)
fi
new_ver=${tag#v}
[ "$old_ver" = "$new_ver" ] && exit 0

# Only touch this entry's block. Version first: url is built from it.
block="/^  $name = /,/^  };/"
sed -i "$block s/version = \"$old_ver\"/version = \"$new_ver\"/" "$file"
new_hash=$(nix store prefetch-file --json "$(field url)" | jq -r .hash)
sed -i "$block s|$old_hash|$new_hash|" "$file"

{
  echo "title=📦 releases: $name $old_ver → $new_ver"
  echo "branch=releases/$name/$new_ver"
  echo "body<<EOF"
  echo "Moves \`$name\` ([$owner/$repo](https://github.com/$owner/$repo)) to its latest release."
  echo
  echo "- Release notes: https://github.com/$owner/$repo/releases/tag/$tag"
  echo "- Full diff: https://github.com/$owner/$repo/compare/v$old_ver...$tag"
  echo "EOF"
} >> "$out"
