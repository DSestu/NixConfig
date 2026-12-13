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
    rev = "a2dbdf04ea1468f5439b038277ff225b79870911";
    hash = "sha256-x3WEmktEOMEJWgHyxYqpVmBrDQfX1VAC1IzkAGqXJaY=";
  };
}
