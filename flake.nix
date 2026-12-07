{
  description = "Home Manager & NixOS configuration of David";

  inputs = {
    # Specify the source of Home Manager and Nixpkgs.
    nixpkgs.url = "github:nixos/nixpkgs/nixos-unstable";
    home-manager = {
      url = "github:nix-community/home-manager";
      inputs.nixpkgs.follows = "nixpkgs";
    };
    plasma-manager = {
      url = "github:nix-community/plasma-manager";
      inputs.nixpkgs.follows = "nixpkgs";
      inputs.home-manager.follows = "home-manager";
    };
    impermanence.url = "github:nix-community/impermanence";
    nixos-wsl.url = "github:nix-community/NixOS-WSL/main";
    agenix = {
      url = "github:ryantm/agenix";
      inputs.nixpkgs.follows = "nixpkgs";
    };
    disko = {
      url = "github:nix-community/disko";
      inputs.nixpkgs.follows = "nixpkgs";
    };
    # claude-code, straight from Anthropic's official release binaries. A
    # GitHub Action in that repo polls npm + Anthropic's dist server hourly
    # and commits the hashes, so tracking a new release is a plain
    # `nix flake update nix-claude-code` — no nixpkgs commit to hunt for and
    # no hash to prefetch (which is why claude-code is no longer in pins.nix).
    nix-claude-code = {
      url = "github:ryoppippi/nix-claude-code";
      inputs.nixpkgs.follows = "nixpkgs";
    };
    # Zen browser (Firefox-based Arc alternative); not in nixpkgs.
    zen-browser = {
      url = "github:0xc000022070/zen-browser-flake";
      inputs.nixpkgs.follows = "nixpkgs";
      inputs.home-manager.follows = "home-manager";
    };
  };

  outputs = {
    nixpkgs,
    home-manager,
    plasma-manager,
    impermanence,
    nixos-wsl,
    disko,
    agenix,
    nix-claude-code,
    zen-browser,
    ...
  }: let
    system = "x86_64-linux";
    lib = nixpkgs.lib;
    # System-wide version pins (see pins.nix). Each entry pulls its
    # package from its own pinned nixpkgs revision, leaving everything
    # else on the main `nixpkgs` input. This overlay is applied to both
    # the Home Manager pkgs (below) and every NixOS profile's
    # `nixpkgs.overlays` (see commonNixosModules).
    pins = import ./pins.nix {inherit lib;};
    pinsOverlay = final: prev:
      lib.mapAttrs (
        name: pin:
          (import (builtins.fetchTarball {
            url = "https://github.com/NixOS/nixpkgs/archive/${pin.rev}.tar.gz";
            sha256 = pin.hash;
          }) {
            # The consuming pkgs' platform, not the flake-level `system`,
            # so aarch64 profiles (nixos-rpi) get aarch64 pinned packages.
            system = final.stdenv.hostPlatform.system;
            config.allowUnfree = true;
          })
          .${name}
      )
      pins;
    # pkgs.zen-browser → the zen-browser flake's default (beta) build.
    zenOverlay = final: prev: {
      zen-browser = zen-browser.packages.${final.stdenv.hostPlatform.system}.default;
    };
    pkgs = import nixpkgs {
      inherit system;
      config.allowUnfree = true;
      overlays = [
        pinsOverlay
        zenOverlay
        # pkgs.claude-code → latest official release (see the input comment).
        nix-claude-code.overlays.default
        (final: prev: {
          # code-cursor's wrapper does not include libstdc++, so prebuilt
          # .node addons (e.g. DuckDB) that dlopen it via Cursor's nix-store
          # glibc linker fail. Adding it here injects the path into the
          # wrapper so every Cursor launch has it regardless of how it's started.
          code-cursor = prev.code-cursor.overrideAttrs (old: {
            nativeBuildInputs = (old.nativeBuildInputs or []) ++ [prev.makeWrapper];
            postFixup =
              (old.postFixup or "")
              + ''
                wrapProgram $out/bin/cursor \
                  --prefix LD_LIBRARY_PATH : "${prev.stdenv.cc.cc.lib}/lib"
              '';
          });

          # cursor-cli ships a prebuilt Node that SEGV's in ld-linux on
          # NixOS/WSL (si_addr ≈ 0xefea60). Drive the same index.js with
          # nixpkgs node instead — `node …/index.js --version` works.
          cursor-cli = prev.cursor-cli.overrideAttrs (old: {
            nativeBuildInputs = (old.nativeBuildInputs or []) ++ [prev.makeWrapper];
            postFixup =
              (old.postFixup or "")
              + ''
                rm -f $out/bin/cursor-agent
                makeWrapper ${prev.nodejs}/bin/node $out/bin/cursor-agent \
                  --add-flags "--use-system-ca" \
                  --add-flags "$out/share/cursor-agent/index.js" \
                  --set CURSOR_INVOKED_AS cursor-agent
              '';
          });
        })
      ];
    };
  in {
    # Shareable modules. A peer adds this repo as a flake input and imports
    # one of these, then sets `programs.ns.enable = true`. See modules/dual/ns.
    homeManagerModules.ns = import ./modules/dual/ns;
    nixosModules.ns = import ./modules/dual/ns;

    homeConfigurations."david" = home-manager.lib.homeManagerConfiguration {
      inherit pkgs;

      modules = [
        ./home.nix
        # Kali runs Plasma too; NixOS profiles get this via kde-suite.nix.
        ./modules/home/kwin-carry
        ./modules/home/kde-keys
        ./modules/home/kde-activities
        ./modules/home/kde-switcher
        ./modules/home/deskflow.nix
        # On non-NixOS hosts — critical for GUI integration:
        {targets.genericLinux.enable = true;}
        # Standalone Nix has no per-user channels (this is a flake setup), but
        # its default NIX_PATH still points at .../per-user/david/channels, so
        # every `nix-shell` / `ns` invocation warns "does not exist, ignoring".
        # Set a clean flake-based NIX_PATH to silence it; keepOldNixPath = false
        # so the stale default isn't re-appended. Scoped here (not home.nix) so
        # it never overrides the user NIX_PATH on the NixOS profiles, which set
        # their own nix.nixPath (see nixos/platforms/vm-qemu.nix).
        {
          nix.nixPath = ["nixpkgs=flake:nixpkgs"];
          nix.keepOldNixPath = false;
        }
      ];
    };

    nixosConfigurations = let
      # ═══════════════════════════════════════════════════════════════════
      #  Per-profile recipe (read this first).
      # ═══════════════════════════════════════════════════════════════════
      #
      #  Every profile in the dictionary below is built from FIVE
      #  ingredients, in this order:
      #
      #    1. commonNixosModules    — system-wide baseline (every profile)
      #    2. commonHomeImports     — user-wide baseline   (every profile)
      #    3. host folder           — auto-discovered from nixos/hosts/<name>/
      #                               (default.nix → NixOS, home.nix → HM)
      #    4. impermanence flag     — flips profiles.impermanence.enable on
      #                               and auto-adds modules/home/persistence.nix
      #    5. extras + platform     — extraNixosImports / extraHomeImports
      #                               from the profile entry, plus the
      #                               module for `hypervisor = "..."`
      #
      #  To add a profile: copy an existing entry, rename, tweak. To add
      #  per-profile config without touching this file, drop a default.nix
      #  (NixOS) or home.nix (HM) into nixos/hosts/<name>/.
      # ═══════════════════════════════════════════════════════════════════
      # ─── 1. NixOS baseline (system-wide, every profile) ──────────────
      # `disko.nixosModules.default` is loaded but inert until a host
      # folder imports one of `nixos/disko/single-disk-{uefi,bios}.nix`.
      commonNixosModules = [
        {nixpkgs.overlays = [pinsOverlay zenOverlay nix-claude-code.overlays.default];}
        ./nixos/modules/profile-options.nix
        ./nixos/base.nix
        ./nixos/modules/secrets.nix
        ./modules/dual/fish.nix
        ./modules/dual/ns
        {
          programs.ns.enable = true;
          programs.ns.tideBadges.enable = true;
        }
        ./modules/home/network.nix
        agenix.nixosModules.default
        impermanence.nixosModules.impermanence
        home-manager.nixosModules.home-manager
        disko.nixosModules.default
      ];

      # ─── 2. Home Manager baseline (user-wide, every profile) ─────────
      # `home.nix` aggregates all the modules under `modules/home/`.
      commonHomeImports = [
        ./home.nix
      ];

      # ─── Profile dictionary ──────────────────────────────────────────
      # Each profile entry describes the *intent* (hostname,
      # hypervisor, impermanence?, optional extras); see
      # `nixos/profiles.nix` for the table and
      # `nixos/lib/mk-profile.nix` for the composition recipe.
      profiles = import ./nixos/profiles.nix {root = ./.;};

      # ─── mkProfile: assembles a single profile into a nixosSystem ────
      # See `nixos/lib/mk-profile.nix` for the composition recipe. The
      # function is curried over its dependencies so each profile call
      # is just `mkProfile name profile`.
      mkProfile = import ./nixos/lib/mk-profile.nix {
        inherit lib system commonNixosModules commonHomeImports nixos-wsl plasma-manager;
        root = ./.;
      };
    in
      lib.mapAttrs mkProfile profiles;
  };
}
