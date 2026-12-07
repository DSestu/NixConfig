{
  lib,
  pkgs,
  ...
}: let
  # `kde-keys` lists every global shortcut from kglobalshortcutsrc, yours first:
  #   kde-keys        fzf picker (terminal)
  #   kde-keys --tsv  rows for the Plasma widget: mine<TAB>keys<TAB>description<TAB>component
  #   kde-keys tip    notification with one of your own shortcuts
  # It reads the live file, so new or rebound shortcuts show up without a rebuild.
  kdeKeys = pkgs.writeShellApplication {
    name = "kde-keys";
    runtimeInputs = with pkgs; [gawk coreutils fzf libnotify];
    text = ''
      file="''${XDG_CONFIG_HOME:-$HOME/.config}/kglobalshortcutsrc"
      rows() { awk -f ${./kde-keys.awk} "$file" | LC_ALL=C sort -t "$(printf '\t')" -k1,1r -k4,4 -k3,3; }
      case "''${1:-}" in
        --tsv) rows ;;
        tip)
          row=$(rows | awk -F '\t' '$1 == 1' | shuf -n 1)
          [ -n "$row" ] || exit 0
          IFS=$'\t' read -r _ keys desc _ <<<"$row"
          notify-send -a Shortcuts -i input-keyboard "⌨  $keys" "$desc"$'\n'"Meta+F1 lists them all"
          ;;
        "")
          rows | awk -F '\t' '{ printf "%s %-24s %s\n", ($1 == 1 ? "★" : " "), $2, $3 }' |
            fzf --no-sort --reverse --prompt 'shortcut › ' --header '★ yours · Meta+F1 opens the widget' >/dev/null || true
          ;;
        *) echo "usage: kde-keys [--tsv | tip]" >&2; exit 2 ;;
      esac
    '';
  };

  # Fixture covers the two escaping layers (\\, \t, \,) and the yours-first sort.
  kdeKeysChecked = pkgs.runCommand "kde-keys-checked" {} ''
    mkdir -p conf && cp ${./test/kglobalshortcutsrc} conf/kglobalshortcutsrc
    XDG_CONFIG_HOME=$PWD/conf ${kdeKeys}/bin/kde-keys --tsv | diff - ${./test/expected.tsv}
    mkdir $out && ln -s ${kdeKeys}/bin $out/bin
  '';

  widgetId = "local.shortcuts";
in {
  home.packages = [kdeKeysChecked];

  # The widget is copied, not linked from the store: Qt reuses compiled QML while
  # the source mtime is unchanged, and store files are all dated 1970. A running
  # plasmashell keeps the old build in memory, so it restarts when the widget changed.
  home.activation.installShortcutsWidget = lib.hm.dag.entryAfter ["writeBoundary"] ''
    dest="$HOME/.local/share/plasma/plasmoids/${widgetId}"
    if ! ${pkgs.diffutils}/bin/diff -rq ${./plasmoid} "$dest" >/dev/null 2>&1; then
      existed=0; [ -d "$dest" ] && existed=1
      run rm -rf "$dest"
      run mkdir -p "$(dirname "$dest")"
      run cp -r --no-preserve=mode,ownership ${./plasmoid} "$dest"
      [ "$existed" = 0 ] || run ${pkgs.systemd}/bin/systemctl --user try-restart plasma-plasmashell.service || true
    fi
  '';

  # A different one of your shortcuts at each login. The delay lets Plasma's
  # notification server come up first.
  # shortcut: fixed 20s sleep; switch to a graphical-session.target unit if it ever races.
  xdg.configFile."autostart/kde-keys-tip.desktop".text = ''
    [Desktop Entry]
    Type=Application
    Name=Shortcut of the day
    Exec=sh -c "sleep 20; ${kdeKeysChecked}/bin/kde-keys tip"
    X-KDE-autostart-phase=2
    NoDisplay=true
  '';
}
