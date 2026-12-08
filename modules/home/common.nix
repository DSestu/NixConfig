{
  lib,
  options,
  pkgs,
  ...
}: let
  inherit (import ../_schema-detect.nix {inherit options;}) isHM isNixOS;
  commonPackages = with pkgs; [
    # A tab in another (hidden) activity is backgrounded and throttled, and its
    # picture-in-picture video with it.
    (google-chrome.override {
      commandLineArgs = ["--disable-backgrounding-occluded-windows" "--disable-renderer-backgrounding"];
    })
    brave
    zen-browser
    remmina
    btop
    bitwarden-cli
    nh
  ];
in {
  config = lib.mkMerge [
    (lib.optionalAttrs isHM {
      home.packages = commonPackages;
    })
    (lib.optionalAttrs isNixOS {
      environment.systemPackages = commonPackages;
    })
  ];
}
