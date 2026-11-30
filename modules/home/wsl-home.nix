{
  lib,
  pkgs,
  ...
}: {
  # Craft Anything (GitHub release AppImage, pinned in releases.nix). Its window
  # shows on the Windows desktop through WSLg; the defaults cover shells started
  # without WSLg's variables (e.g. T3 Code sessions).
  home.packages = [
    (let
      r = (import ../../releases.nix).craft-anything;
    in
      pkgs.appimageTools.wrapType2 {
        pname = "craft-anything";
        inherit (r) version;
        src = pkgs.fetchurl {inherit (r) url hash;};
        profile = ''
          export DISPLAY=''${DISPLAY:-:0}
          export WAYLAND_DISPLAY=''${WAYLAND_DISPLAY:-/mnt/wslg/runtime-dir/wayland-0}
        '';
      })
    # Runs 32-bit Windows programs (polis: Zeus.exe) under WSLg, where Linux
    # tools (REA, gdb, Craft Anything) can trace them.
    pkgs.wineWow64Packages.stable
  ];

  # In WSL, this user unit may not be available/reloadable during switch.
  services.ssh-agent.enable = lib.mkForce false;

  # Avoid systemd user-unit orchestration during activation in WSL.
  systemd.user.startServices = lib.mkForce false;

  # nix-gc.timer is a user unit; disable HM-managed user timer in WSL.
  nix.gc.automatic = lib.mkForce false;
}
