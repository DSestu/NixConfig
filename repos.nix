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
    rev = "bebf71320366393150774da8d497b34471599870";
    hash = "sha256-kbK+i5d97iKc3IavyLqWlTaO4ZiaVBZpmPBqgx0Q+Qk=";
  };
}
