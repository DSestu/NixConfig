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
    rev = "8fcb469cf3caba1d992a6e60567b8e36b5e7f31b";
    hash = "sha256-fn2QNleFEGxQVQTvFxX7ks6MQ9B5IFKP9/ULEfZK/hc=";
  };
}
