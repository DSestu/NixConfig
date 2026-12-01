# ─────────────────────────────────────────────────────────────────────
#  npm packages run through `npx` (MCP servers), pinned to an exact
#  version so a new release lands as a PR, not silently on next start.
#
#  update-deps opens one "📦 npm: <name> X → Y" PR per new `latest`
#  release via scripts/npm-update.sh.
# ─────────────────────────────────────────────────────────────────────
{
  # DBHub MCP server (modules/home/dev/dbhub.nix).
  dbhub = {
    package = "@bytebase/dbhub";
    version = "2.1.0";
  };
  # REA MCP server (modules/home/dev/agent-sources.nix). npm-update.sh also
  # moves the `rea` skill pin to this release's `rea-agents-<version>` tag.
  rea-agents = {
    package = "rea-agents";
    version = "6.4.0";
  };
}
