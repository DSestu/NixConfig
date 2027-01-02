# T3 Code (https://github.com/pingdotgg/t3code) as a systemd *user* service,
# bound to loopback and reached from elsewhere through T3 Connect.
#
# Home Manager only — no NixOS system-unit branch. Because home.nix is part
# of `commonHomeImports`, every NixOS profile picks this up as a user unit
# too; on a headless profile that means lingering has to be on for the unit
# to start without a login (`users.users.david.linger = true`).
#
# The wrapper comes from nixpkgs (`pkgs.t3code`); on x86_64 the server inside
# it is upstream's nightly bundle (see `nightly` below). Earlier revisions ran `npm install t3@latest` on
# every start into a scratch prefix; that fought npm's peer resolver, needed
# `--force` to get the platform payload past an EBADPLATFORM on glibc, and
# still crash-looped with "no T3 Code CLI build is available for this
# platform". None of that survives: the nixpkgs derivation builds the server
# from source and wraps it with the agent CLIs on PATH.
#
# Upstream also ships its own service installer (`t3 service install`), which
# writes ~/.config/systemd/user/t3code.service and self-updates the runtime
# under ~/.t3/runtime/versions. That is the thing this module replaces — run
# `t3 service uninstall` once, or the two fight over the port.
#
# Caveats worth knowing before you use the URL:
#   - No authentication is *available* to switch off: T3 Code always requires
#     a device pairing token. Mint one with `t3 pair`.
#   - Remote access is T3 Connect (`t3 connect link`), not a Tailscale funnel.
#     Funnel is a paid-plan feature and returned "Funnel is not available on
#     the Starter plan" on this tailnet, so the funnel unit is gone. T3
#     Connect relays through relay.t3.codes via a cloudflared tunnel; the
#     wrapper below points it at nixpkgs' cloudflared instead of letting it
#     download its own.
#
# Per-project colors for the hosted app live in ./t3code-project-colors/, an
# unpacked Chrome extension loaded straight from this checkout (no Nix
# wiring; see docs/spec-t3code-project-colors.md).
{
  config,
  pkgs,
  ...
}: let
  # Also hardcoded in the `t3local` alias in modules/dual/fish.nix.
  port = "3773";

  # ~/.t3 is upstream's own default (T3CODE_HOME), and it is where the T3
  # Connect authorization and relay link sit.
  # Whitelisted for impermanence in modules/home/persistence.nix.
  baseDir = "${config.home.homeDirectory}/.t3";

  # Nightly server bundle from upstream's GitHub pre-releases (releases.nix
  # entry `t3code`; update-deps opens a PR per nightly). `t3` is a Node SEA
  # binary: the app is a blob appended to the ELF, so stripping would destroy
  # it. The bundle finds client/, node_modules/ and its resource monitor next
  # to the real binary. Upstream builds also bake in the T3 Connect config
  # that nixpkgs' source build lacked.
  # shortcut: x86_64 only (one hash per entry); aarch64 (nixos-rpi) stays on
  # nixpkgs' t3code from pins.nix. Add a per-arch hash if the Pi needs nightly.
  release = (import ../../releases.nix).t3code;
  nightly = pkgs.stdenv.mkDerivation {
    pname = "t3code-nightly";
    inherit (release) version;
    src = pkgs.fetchurl {inherit (release) url hash;};
    nativeBuildInputs = [pkgs.autoPatchelfHook];
    # vulkan-loader: the bundled speech-to-text (transcribe-cpp) GPU backend.
    buildInputs = [pkgs.stdenv.cc.cc.lib pkgs.vulkan-loader];
    # Musl variants of the native addons ship alongside the glibc ones.
    autoPatchelfIgnoreMissingDeps = ["libc.musl-x86_64.so.1"];
    dontStrip = true;
    installPhase = ''
      mkdir -p $out/libexec/t3code $out/bin
      cp -r . $out/libexec/t3code
      ln -s $out/libexec/t3code/t3 $out/bin/t3
    '';
    # nixpkgs' wrapper inherits these from whatever unwrapped it is given.
    meta = {
      inherit (pkgs.t3code.meta) description homepage downloadPage changelog license maintainers;
      mainProgram = "t3";
      platforms = ["x86_64-linux"];
    };
  };

  # enableClaude / enableCursorCli are off by default upstream; this machine
  # drives T3 Code with Claude Code and Cursor Agent, so put both on the
  # server's PATH. git/gh/codex are already on by the package's own defaults.
  # Hand it this flake's claude-code and the overlay's cursor-cli (bundled
  # Node segfaults on NixOS/WSL — see flake.nix).
  t3 = pkgs.symlinkJoin {
    name = "t3code-connect";
    paths = [
      ((pkgs.t3code.override ({
          enableClaude = true;
          enableCursorCli = true;
          inherit (pkgs) claude-code cursor-cli;
        }
        // pkgs.lib.optionalAttrs pkgs.stdenv.hostPlatform.isx86_64 {
          t3code-unwrapped = nightly;
          enableResourceMonitor = false; # the bundle ships its own
        })).overrideAttrs (old:
        pkgs.lib.optionalAttrs pkgs.stdenv.hostPlatform.isx86_64 {
          # The nightly bundle is server-only: turn nixpkgs' wrapping of the
          # desktop launcher it lacks into a no-op.
          buildCommand =
            builtins.replaceStrings
            [''wrapProgram "$out/bin/t3code-desktop"''] [":"]
            old.buildCommand;
        }))
    ];
    nativeBuildInputs = [pkgs.makeBinaryWrapper];
    # Connect config: nixpkgs' source build (still used on aarch64) leaves it
    # empty, which hides `t3 connect` and never starts the relay tunnel. The
    # values are public (copied from the official binary). cloudflared: use
    # nixpkgs' instead of letting T3 download its own.
    postBuild = ''
      for program in "$out/bin"/*; do
        wrapProgram "$program" \
          --set-default T3CODE_RELAY_URL https://relay.t3.codes \
          --set-default T3CODE_CLERK_PUBLISHABLE_KEY pk_live_Y2xlcmsudDMuY29kZXMk \
          --set-default T3CODE_CLERK_CLI_OAUTH_CLIENT_ID hzxSgY2cH10sDU2r \
          --set-default T3CODE_CLOUDFLARED_PATH ${pkgs.cloudflared}/bin/cloudflared
      done
    '';
  };
in {
  # `t3` was not on PATH at all before — pairing meant typing the full path
  # into a versioned node_modules directory.
  home.packages = [t3];

  systemd.user.services.t3code-serve = {
    Unit.Description = "T3 Code server (loopback)";
    Service = {
      ExecStart = "${t3}/bin/t3 serve --mode web --host 127.0.0.1 --port ${port} --base-dir ${baseDir}";
      Environment = [
        # The CLI reads T3CODE_HOME too; keep both in agreement so a manual
        # `t3 pair` from a shell talks to the same state as the unit.
        "T3CODE_HOME=${baseDir}"

        # T3 Connect's relay is a cloudflared tunnel that the server spawns as
        # a child, so it inherits this. cloudflared prefers QUIC on UDP 7844;
        # egress to that port is dropped on this network, which left it
        # looping on "failed to dial to edge with quic: timeout: no recent
        # network activity" and the machine never showed up as connected.
        # http2 carries the same tunnel over TCP 443 instead.
        "TUNNEL_TRANSPORT_PROTOCOL=http2"
      ];
      Restart = "on-failure";
      RestartSec = 10;
    };
    Install.WantedBy = ["default.target"];
  };
}
