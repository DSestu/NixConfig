# ─────────────────────────────────────────────────────────────────────
#  Plain GitHub repos fetched at a commit (no releases to track).
#
#  update-deps opens one "📂 repos: <name> <old> → <new>" PR whenever the
#  default branch moves, via scripts/repo-update.sh.
# ─────────────────────────────────────────────────────────────────────
{
  # Official yazi plugin collection (modules/dual/fish.nix).
  yazi-plugins = {
    owner = "yazi-rs";
    repo = "plugins";
    rev = "67cefda7b8084fccc4ae13a1c0dc8c797aecfd94";
    hash = "sha256-WYRPfkh0KQJ8Syew2OgF5nJtFs2Fa3jtXimrtcK6MjE=";
  };
}
