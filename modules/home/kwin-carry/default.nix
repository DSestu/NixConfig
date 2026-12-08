{
  lib,
  pkgs,
  ...
}: let
  # KWin caches compiled QML by URL for its whole session, and on disk by mtime
  # (1970 for every store file), so an edited script would keep running the old
  # build. A content-hashed plugin id gives each version its own URL.
  # Window classes (lowercase resourceClass) shown in every activity.
  alwaysEverywhere = ["slack"];

  qmlSource = builtins.readFile ./script/contents/ui/main.qml;
  placeholder = "alwaysEverywhere: []";
  qml =
    assert lib.assertMsg (lib.hasInfix placeholder qmlSource) "kwin-carry: alwaysEverywhere placeholder missing in main.qml";
      builtins.replaceStrings [placeholder] ["alwaysEverywhere: ${builtins.toJSON alwaysEverywhere}"] qmlSource;
  hash = builtins.substring 0 12 (builtins.hashString "sha256" (qml + builtins.readFile ./script/metadata.json));
  id = "carry-desktops-${hash}";
  metadata = lib.recursiveUpdate (lib.importJSON ./script/metadata.json) {KPlugin.Id = id;};
  package = pkgs.linkFarm id {
    "metadata.json" = pkgs.writeText "metadata.json" (builtins.toJSON metadata);
    "contents/ui/main.qml" = pkgs.writeText "main.qml" qml;
  };
in {
  # KWin script: windows on several desktops stay still during desktop switches,
  # Meta+Shift+X toggles the focused window between all activities and this one,
  # alwaysEverywhere windows are in every activity, Chrome PiP keeps its framerate.
  # KWin loads it from here.
  xdg.dataFile."kwin/scripts/${id}".source = package;

  # Enable it by key, not via a managed kwinrc: on Kali kwinrc is not Nix-owned,
  # and on NixOS plasma-manager merges keys, so a single key write fits both.
  # Previous versions are unloaded from a running KWin (it would otherwise keep
  # them, and both would answer Meta+Shift+X) and their keys dropped. The D-Bus calls
  # are best effort: no session bus (boot, TTY) just means no live reload.
  home.activation.enableKwinCarryDesktops = let
    kwin = method: arg: "${pkgs.dbus}/bin/dbus-send --session --type=method_call --dest=org.kde.KWin ${method} ${arg} >/dev/null 2>&1 || true";
  in
    lib.hm.dag.entryAfter ["linkGeneration"] ''
      if [ -f "$HOME/.config/kwinrc" ]; then
        for old in $(${pkgs.gnused}/bin/sed -n 's/^\(carry-desktops\(-[0-9a-f]*\)\?\)Enabled=.*/\1/p' "$HOME/.config/kwinrc"); do
          [ "$old" = "${id}" ] || run ${kwin "/Scripting org.kde.kwin.Scripting.unloadScript" "string:$old"}
        done
        run ${pkgs.gnused}/bin/sed -i '/^carry-desktops\(-[0-9a-f]*\)\?Enabled=/d' "$HOME/.config/kwinrc"
      fi
      run ${pkgs.kdePackages.kconfig}/bin/kwriteconfig6 --file kwinrc --group Plugins --key ${id}Enabled true
      run ${kwin "/KWin org.kde.KWin.reconfigure" ""}
    '';
}
