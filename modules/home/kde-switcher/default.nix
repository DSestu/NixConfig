{
  lib,
  pkgs,
  ...
}: let
  # Project board (KWin declarative effect): Meta+Space / Meta+A show every
  # project's desktops and windows; Meta+Shift+Space opens it on the focused window.
  # Same install as kwin-carry: KWin caches compiled QML per URL for its whole
  # session, so each version gets its own content-hashed plugin id.
  placeholder = ''readonly property string copyScript: ""'';
  qmlSource = builtins.readFile ./effect/contents/ui/main.qml;
  # New projects get the widgets and wallpaper copied from the one they were made from.
  qmlReplaced = builtins.replaceStrings [placeholder] [''readonly property string copyScript: ${builtins.toJSON (builtins.readFile ../kde-activities/copy-desktop.js)}''] qmlSource;
  # Compare instead of lib.hasInfix: hasInfix overflows the stack on sources over ~110 KB.
  qml =
    assert lib.assertMsg (qmlReplaced != qmlSource) "kde-switcher: copyScript placeholder missing in main.qml";
    qmlReplaced;
  hash = builtins.substring 0 12 (builtins.hashString "sha256" (qml + builtins.readFile ./effect/metadata.json));
  id = "project-board-${hash}";
  metadata = lib.recursiveUpdate (lib.importJSON ./effect/metadata.json) {KPlugin.Id = id;};
  package = pkgs.linkFarm id {
    "metadata.json" = pkgs.writeText "metadata.json" (builtins.toJSON metadata);
    "contents/ui/main.qml" = pkgs.writeText "main.qml" qml;
  };

  busctl = "${pkgs.systemd}/bin/busctl --user";
  # 4-finger tap → the board (libinput drops taps over 3 fingers; see board-tap.py).
  boardTap = pkgs.writers.writePython3Bin "board-tap" {
    libraries = [pkgs.python3Packages.evdev];
    flakeIgnore = ["E501"];
  } (builtins.replaceStrings ["@busctl@"] ["${pkgs.systemd}/bin/busctl"] (builtins.readFile ./board-tap.py));
  # kglobalaccel action ids and Qt key codes (Meta = 0x10000000, Shift = 0x02000000).
  setKeys = component: componentName: action: friendly: keys: ''${busctl} call org.kde.kglobalaccel /kglobalaccel org.kde.KGlobalAccel setForeignShortcut asai 4 ${component} "${action}" ${componentName} "${friendly}" ${toString (builtins.length keys)} ${lib.concatMapStringsSep " " toString keys}'';
  metaA = 268435521;
  metaTab = 285212673;
  metaSpace = 268435488;
  metaShiftSpace = 301989920;
in {
  xdg.dataFile."kwin/effects/${id}".source = package;

  systemd.user.services.board-tap = {
    Unit = {
      Description = "Project board on a 4-finger touchpad tap";
      PartOf = ["graphical-session.target"];
      After = ["graphical-session.target"];
    };
    Service = {
      ExecStart = "${boardTap}/bin/board-tap";
      Restart = "on-failure";
      RestartSec = 5;
    };
    Install.WantedBy = ["graphical-session.target"];
  };

  # Enable by key (kwinrc isn't Nix-owned on Kali), unload older versions from the
  # running KWin, load this one. D-Bus calls are best effort (boot, TTY: no session).
  home.activation.enableProjectBoard = lib.hm.dag.entryAfter ["linkGeneration"] ''
    if [ -f "$HOME/.config/kwinrc" ]; then
      for old in $(${pkgs.gnused}/bin/sed -n 's/^\(project-board-[0-9a-f]*\)Enabled=.*/\1/p' "$HOME/.config/kwinrc"); do
        [ "$old" = "${id}" ] || run ${busctl} call org.kde.KWin /Effects org.kde.kwin.Effects unloadEffect s "$old" >/dev/null 2>&1 || true
      done
      run ${pkgs.gnused}/bin/sed -i '/^project-board-[0-9a-f]*Enabled=/d' "$HOME/.config/kwinrc"
    fi
    run ${pkgs.kdePackages.kconfig}/bin/kwriteconfig6 --file kwinrc --group Plugins --key ${id}Enabled true
    # Overview hard-codes 4-finger up/down; off so those swipes reach the board.
    run ${pkgs.kdePackages.kconfig}/bin/kwriteconfig6 --file kwinrc --group Plugins --key overviewEnabled false
    run ${busctl} call org.kde.KWin /Effects org.kde.kwin.Effects unloadEffect s overview >/dev/null 2>&1 || true
    run ${busctl} call org.kde.KWin /Effects org.kde.kwin.Effects loadEffect s ${id} >/dev/null 2>&1 || true
  '';

  # Keys, once per version of this list (a marker, so rebinding them in System
  # Settings sticks): free Meta+Space and Meta+Shift+Space from the panel widgets
  # and Meta+A from "Walk through activities", free Meta+Tab and Meta+G from Grid
  # View (Overview is off), then give the board its keys. Needs a running session; retried on
  # the next switch until it works.
  home.activation.projectBoardKeys = lib.hm.dag.entryAfter ["enableProjectBoard"] ''
    marker="''${XDG_STATE_HOME:-$HOME/.local/state}/kde-projects/board-keys-v3"
    # evaluateScript succeeds even when the script throws: check what it printed.
    freed=""
    [ -e "$marker" ] || freed=$(${busctl} call org.kde.plasmashell /PlasmaShell org.kde.PlasmaShell \
      evaluateScript s "$(cat ${./free-keys.js})" 2>/dev/null || true)
    if [[ "$freed" == *clean* || "$freed" == *cleared* || "$freed" == *removed* ]]; then
      # Free a key before giving it: a key still held by another action is refused.
      if run ${setKeys "plasmashell" "plasmashell" "next activity" "Walk through activities" []} \
        && run ${setKeys "kwin" "KWin" "Grid View" "Toggle Grid View" []} \
        && run ${setKeys "kwin" "KWin" "Project Board" "Project board: switch, create, organize projects" [metaSpace metaA metaTab]} \
        && run ${setKeys "kwin" "KWin" "Project Board Window" "Project board with the focused window selected" [metaShiftSpace]}; then
        run mkdir -p "$(dirname "$marker")"; run touch "$marker"
      fi
    fi
  '';
}
