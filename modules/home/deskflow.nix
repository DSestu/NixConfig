{
  lib,
  options,
  pkgs,
  ...
}: let
  inherit (import ../_schema-detect.nix {inherit options;}) isHM isNixOS;
in {
  # Deskflow: share this PC's mouse/keyboard with other machines (e.g. Windows).
  config = lib.mkMerge [
    (lib.optionalAttrs isHM {
      home.packages = [pkgs.deskflow];
    })

    # NixOS: the server listens on TCP 24800.
    (lib.optionalAttrs isNixOS {
      environment.systemPackages = [pkgs.deskflow];
      networking.firewall.allowedTCPPorts = [24800];
    })
  ];
}
