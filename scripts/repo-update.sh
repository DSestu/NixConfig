#!/usr/bin/env bash
# Bump one repos.nix entry to its repo's default-branch HEAD. Writes the PR
# title/branch/body to $GITHUB_OUTPUT (stdout when run locally). Prints
# nothing when current.
#
# Usage: ./scripts/repo-update.sh <name>     (needs gh auth)
set -euo pipefail
name=$1
file=repos.nix
out=${GITHUB_OUTPUT:-/dev/stdout}

field() { nix eval --impure --raw --expr "(import ./$file).\"$name\".$1"; }
owner=$(field owner) repo=$(field repo)
old_rev=$(field rev) old_hash=$(field hash)

new_rev=$(git ls-remote "https://github.com/$owner/$repo" HEAD | cut -f1)
[ "$old_rev" = "$new_rev" ] && exit 0
new_hash=$(nix flake prefetch --json "github:$owner/$repo/$new_rev" | jq -r .hash)

block="/^  $name = /,/^  };/"
sed -i "$block s/$old_rev/$new_rev/; $block s|$old_hash|$new_hash|" "$file"

{
  echo "title=📂 repos: $name ${old_rev:0:7} → ${new_rev:0:7}"
  echo "branch=repos/$name/${new_rev:0:7}"
  echo "body<<EOF"
  echo "Moves \`$name\` ([$owner/$repo](https://github.com/$owner/$repo)) to its latest commit."
  echo
  echo "### Commits ([full diff](https://github.com/$owner/$repo/compare/$old_rev...$new_rev))"
  echo
  gh api "repos/$owner/$repo/compare/$old_rev...$new_rev" \
    --jq '.commits | reverse | .[:50][] | "- [`\(.sha[:7])`](\(.html_url)) \(.commit.message | split("\n")[0])"'
  echo "EOF"
} >> "$out"
