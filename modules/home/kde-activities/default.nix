{
  lib,
  pkgs,
  ...
}: let
  # `kde-projects`: one Plasma activity per project, driven over D-Bus.
  #   kde-projects list               id<TAB>name<TAB>1 if current
  #   kde-projects switch <id>
  #   kde-projects new <name> [--stay] create and switch to it (not with --stay);
  #                                    prints the id
  #   kde-projects settle             if the current activity is new, copy into it
  #                                   the desktop of the one it was created from
  #   kde-projects copy <from> <to>   widgets, layout and wallpaper, primary desktop
  # The copy needs the new activity on screen, so `new` queues it and `settle`
  # (run by `new`, and by the panel widget on every switch) does it. The project
  # list lives in Plasma, never in Nix.
  kdeProjects = pkgs.writeShellApplication {
    name = "kde-projects";
    runtimeInputs = with pkgs; [systemd jq gnused gawk coreutils];
    text = ''
      am() { busctl --user --json=short call org.kde.ActivityManager /ActivityManager/Activities org.kde.ActivityManager.Activities "$@" | jq -r '.data[0]'; }
      die() { echo "kde-projects: $*" >&2; exit 2; }
      is_id() { [[ "$1" =~ ^[0-9a-f-]{36}$ ]] || die "not an activity id: $1"; }
      pending="''${XDG_STATE_HOME:-$HOME/.local/state}/kde-projects/pending" # lines: new-id<TAB>from-id
      mkdir -p "$(dirname "$pending")" && touch "$pending"
      copy() {
        is_id "$1"; is_id "$2"
        js=$(sed -e "s/@FROM@/$1/" -e "s/@TO@/$2/" ${./copy-desktop.js})
        busctl --user --json=short call org.kde.plasmashell /PlasmaShell org.kde.PlasmaShell evaluateScript s "$js" | jq -r '.data[0]'
      }
      case "''${1:-}" in
        list)
          cur=$(am CurrentActivity)
          busctl --user --json=short call org.kde.ActivityManager /ActivityManager/Activities org.kde.ActivityManager.Activities ListActivitiesWithInformation |
            jq -r --arg cur "$cur" '.data[0][] | [.[0], (.[1] | gsub("[\t\n]"; " ")), (if .[0] == $cur then 1 else 0 end)] | @tsv'
          ;;
        switch) is_id "''${2:-}"; am SetCurrentActivity s "$2" >/dev/null ;;
        copy) copy "''${2:-}" "''${3:-}" ;;
        new)
          name=$(printf '%s' "''${2:-}" | sed 's/^[[:space:]]*//; s/[[:space:]]*$//')
          [ -n "$name" ] || die "empty name"
          from=$(am CurrentActivity)
          id=$(am AddActivity s "$name")
          is_id "$id"
          printf '%s\t%s\n' "$id" "$from" >>"$pending"
          if [ "''${3:-}" != --stay ]; then
            am SetCurrentActivity s "$id" >/dev/null
            "$0" settle
          fi
          echo "$id"
          ;;
        settle)
          cur=$(am CurrentActivity)
          from=$(awk -F '\t' -v id="$cur" '$1 == id { print $2 }' "$pending")
          [ -n "$from" ] || exit 0
          # Plasma puts the new desktop on screen a moment (1-2 s) after the switch.
          for _ in $(seq 50); do
            out=$(copy "$from" "$cur")
            [[ "$out" == wait:* ]] || break
            sleep 0.1
          done
          echo "$out" >&2
          # Keep the entry on "wait" or an error (e.g. plasmashell restarting): the next switch retries.
          [[ "$out" != copied* && "$out" != skip:* ]] || sed -i "/^$cur\t/d" "$pending"
          ;;
        *) die "usage: kde-projects list | switch <id> | new <name> [--stay] | settle | copy <from> <to>" ;;
      esac
    '';
  };

  widgetId = "local.projects";
in {
  home.packages = [kdeProjects];

  # Same install as local.shortcuts (modules/home/kde-keys): copied, not linked,
  # because Qt keeps compiled QML while the mtime is unchanged (store files are
  # all 1970); a running plasmashell restarts only when the widget changed.
  home.activation.installProjectsWidget = lib.hm.dag.entryAfter ["writeBoundary"] ''
    dest="$HOME/.local/share/plasma/plasmoids/${widgetId}"
    if ! ${pkgs.diffutils}/bin/diff -rq ${./plasmoid} "$dest" >/dev/null 2>&1; then
      existed=0; [ -d "$dest" ] && existed=1
      run rm -rf "$dest"
      run mkdir -p "$(dirname "$dest")"
      run cp -r --no-preserve=mode,ownership ${./plasmoid} "$dest"
      [ "$existed" = 0 ] || run ${pkgs.systemd}/bin/systemctl --user try-restart plasma-plasmashell.service || true
    fi
  '';

  # Kali's panel isn't Nix-owned: add the two instances once, live, then leave the
  # panel alone (a marker file), so removing them by hand sticks. Best effort: no
  # running plasmashell (boot, TTY) means nothing to add to yet; the next switch retries.
  home.activation.addProjectsToPanel = lib.hm.dag.entryAfter ["installProjectsWidget"] ''
    marker="''${XDG_STATE_HOME:-$HOME/.local/state}/kde-projects/panel-done"
    if [ ! -e "$marker" ]; then
      out=$(${pkgs.systemd}/bin/busctl --user call org.kde.plasmashell /PlasmaShell org.kde.PlasmaShell \
        evaluateScript s "$(cat ${./add-to-panel.js})" 2>/dev/null || true)
      case "$out" in
        *added* | *present*) run mkdir -p "$(dirname "$marker")"; run touch "$marker" ;;
      esac
    fi
  '';
}
