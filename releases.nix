# ─────────────────────────────────────────────────────────────────────
#  Binaries taken straight from a GitHub release (not in nixpkgs).
#
#  One entry per binary. `url` is built from `version`, so a bump only
#  touches `version` and `hash`. update-deps opens one
#  "📦 releases: <name> X → Y" PR per new *stable* release (nightlies
#  and other pre-releases are skipped, unless the entry sets
#  `prerelease = true`) via scripts/release-update.sh.
#
#  Hash of a new URL: nix store prefetch-file --json <url>
# ─────────────────────────────────────────────────────────────────────
{
  # Craft Anything: study a program, used in WSL through WSLg
  # (modules/home/wsl-home.nix).
  craft-anything = rec {
    owner = "storytold";
    repo = "craft-anything";
    version = "0.6.1";
    url = "https://github.com/${owner}/${repo}/releases/download/v${version}/craft-anything-${version}-linux-x86_64.AppImage";
    hash = "sha256-fq3eHXSrQsyDiGL+P4MePPPJ+mul4r8E4oJLvEcUYTQ=";
  };

  # T3 Code nightly server bundle (modules/home/t3code.nix). Tracks the newest
  # pre-release instead of the latest stable one.
  t3code = rec {
    owner = "pingdotgg";
    repo = "t3code";
    prerelease = true;
    version = "0.1.16-nightly.20261208.5905";
    url = "https://github.com/${owner}/${repo}/releases/download/v${version}/t3-${version}-linux-x64.tar.gz";
    hash = "sha256-8P9Cgf95h1lgYlLXnSF1o3SpTJ2XbzuNihKPOiIDgNE=";
  };
}
