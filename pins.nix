{lib, ...}:
# ─────────────────────────────────────────────────────────────────────
#  System-wide version pins.
#
#  One entry per package you want to hold at a specific nixpkgs revision,
#  independent of the main `nixpkgs` input. This is the SINGLE place to
#  see every such pin — the uv/astral-style pin table for this config,
#  except each entry names the nixpkgs commit that ships the version you
#  want. Find that commit at:
#    • https://www.nixhub.io
#    • https://lazamar.co.uk/nix-versions
#
#  Each entry maps a package attribute name to a nixpkgs commit + the
#  hash of its unpacked source tree:
#
#    <pkgAttr> = { rev = "<40-char nixpkgs commit>"; hash = "<sri hash>"; };
#
#  Get the hash with (nix also prints the correct value on mismatch):
#    nix-prefetch-url --unpack \
#      https://github.com/NixOS/nixpkgs/archive/<rev>.tar.gz
#
#  flake.nix turns this table into a single overlay (`pinsOverlay`), so a
#  pinned `foo` is used everywhere `pkgs.foo` is referenced — both in the
#  Home Manager `pkgs` and in every NixOS profile's `nixpkgs.overlays`.
#
#  NOTE: this pins a package to an *older/different* nixpkgs than the main
#  input. To go *newer* than nixpkgs has (e.g. code-cursor), there is no
#  commit to pin to — use `overrideAttrs` at the use site instead.
# ─────────────────────────────────────────────────────────────────────
# Example/test entry: using lib.fakeHash as a placeholder SRI hash when defining a pin,
# typically for template/demo purposes or when you don't know the correct hash yet.
#    hash = lib.fakeHash;
{
  # NOTE: claude-code used to live here, pinned ahead of nixos-unstable. It
  # now comes from the `nix-claude-code` flake input (see flake.nix), which
  # tracks Anthropic's releases automatically — no rev/hash to maintain.

  # quarto: held at nixos-25.05. quarto 1.8.x ships a jog.lua filter that
  # can't traverse pandoc's TableBody AST node, breaking table rendering.
  quarto = {
    # 1.11.10
    rev = "11059ad89cac3bcc4be50a035eeceb52e0545eec";
    hash = "sha256:01a6vwmkdr3fgj380bq5hiqzjy28avhyvzxaiws7lvd0f15a1fjd";
  };

  # ghidra: held at 12.1.4. rea-agents 6.4.0 (REA MCP, agent-sources.nix)
  # only accepts Ghidra 12.1.x; on 12.2 every analysis call fails with
  # provider_unavailable. Close update-deps' ghidra PRs until rea-agents
  # supports 12.2 (SUPPORTED_GHIDRA_VERSION in its GhidraInstallationPolicy.js).
  ghidra = {
    # 12.2
    rev = "e713fda5ec9fad59317d86214b1ee646a11896ea";
    hash = "sha256:0j0ygwfvws3ldzwich8r7qajcdhwl9f95vpv6ywcsb97sjjdkarq";
  };

  # t3code: x86_64 runs upstream's nightly (releases.nix); this pin supplies
  # the wrapper there and the whole package on aarch64 (nixos-rpi).
  # Not held back — pinned so update-deps opens a dedicated
  # "📌 pins: t3code X → Y" PR per release instead of burying the bump in
  # the nixpkgs flake PR. Restart t3code-serve after switching; the switch
  # doesn't, and the old server keeps running.
  t3code = {
    # 0.1.17
    rev = "0a961f2ba865a8881a7689536f72d7a37a9b0c9b";
    hash = "sha256:06qm95wfpcdspg6xybpgx1fx311cwwaygki4c3a7n1v8vna42lbh";
  };

  # devenv: nixos-unstable builds its Nix 2.35 fork against libgit2 2.x, which
  # doesn't compile. This is the merge commit of the fix (NixOS/nixpkgs#607650);
  # drop the pin once the main nixpkgs input contains it.
  devenv = {
    # 2.5.0
    rev = "0a961f2ba865a8881a7689536f72d7a37a9b0c9b";
    hash = "sha256:06qm95wfpcdspg6xybpgx1fx311cwwaygki4c3a7n1v8vna42lbh";
  };
}
