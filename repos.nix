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
    rev = "0be29a913ad61c6d119abfaaf253e96e6af5db67";
    hash = "sha256-IDmmXzQKFx3QZ9u5lMwcTOeWeMPWzIBeKBXkGAgJMaI=";
  };
}
