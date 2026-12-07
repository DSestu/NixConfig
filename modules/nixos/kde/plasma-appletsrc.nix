{...}: {
  programs.plasma.panels = [
    {
      location = "bottom";
      hiding = "dodgewindows";
      floating = true;

      widgets = [
        {
          kickoff = {
            icon = "nix-snowflake";
          };
        }
        "org.kde.plasma.pager"
        {
          iconTasks = {
            launchers = [
              "applications:org.kde.dolphin.desktop"
              "applications:google-chrome.desktop"
              "applications:cursor.desktop"
              "applications:tableplus.desktop"
              "applications:org.kde.konsole.desktop"
            ];
          };
        }
        # Projects (modules/home/kde-activities): Meta+Space switches or
        # creates, Meta+Shift+Space sends the focused window to a project.
        {
          name = "local.projects";
          extraConfig = ''(widget) => { widget.globalShortcut = "Meta+Space"; }'';
        }
        {
          name = "local.projects";
          config.General.move = true;
          extraConfig = ''(widget) => { widget.globalShortcut = "Meta+Shift+Space"; }'';
        }
        "org.kde.plasma.marginsseparator"
        {
          systemTray = {
            items = {
              extra = [
                "org.kde.plasma.manage-inputmethod"
                "org.kde.plasma.brightness"
                "org.kde.plasma.volume"
                "org.kde.plasma.battery"
                "org.kde.plasma.vault"
                "org.kde.plasma.clipboard"
                "org.kde.plasma.devicenotifier"
                "org.kde.plasma.bluetooth"
                "org.kde.kdeconnect"
                "org.kde.plasma.cameraindicator"
                "org.kde.kscreen"
                "org.kde.plasma.keyboardlayout"
                "org.kde.plasma.networkmanagement"
                "org.kde.plasma.notifications"
                "org.kde.plasma.mediacontroller"
              ];
              configs.battery.showPercentage = true;
            };
          };
        }
        # Shortcut cheat sheet (modules/home/kde-keys); Meta+F1 opens it.
        {
          name = "local.shortcuts";
          extraConfig = ''(widget) => { widget.globalShortcut = "Meta+F1"; }'';
        }
        "org.kde.plasma.digitalclock"
        "org.kde.plasma.showdesktop"
      ];
    }
  ];

  # Positions are the reference layout on a 1800x1125 screen; desktop-layout.js
  # rescales them to the real screen at login and pre-writes other resolutions.
  programs.plasma.desktop.widgets = [
    {
      systemMonitor = {
        title = "Total CPU Use";
        displayStyle = "org.kde.ksysguard.linechart";
        position = {
          horizontal = 30;
          vertical = 46;
        };
        size = {
          width = 436;
          height = 324;
        };
        sensors = [
          {
            name = "cpu/all/usage";
            color = "39,119,255";
            label = "CPU Usage";
          }
        ];
        totalSensors = ["cpu/all/usage"];
        textOnlySensors = ["cpu/all/cpuCount" "cpu/all/coreCount"];
      };
    }
    {
      systemMonitor = {
        title = "Memory Usage";
        displayStyle = "org.kde.ksysguard.linechart";
        position = {
          horizontal = 542;
          vertical = 46;
        };
        size = {
          width = 436;
          height = 324;
        };
        sensors = [
          {
            name = "memory/physical/used";
            color = "39,119,255";
            label = "RAM Used";
          }
        ];
        totalSensors = ["memory/physical/usedPercent"];
        textOnlySensors = ["memory/physical/total"];
      };
    }
    {
      systemMonitor = {
        title = "Network Speed";
        displayStyle = "org.kde.ksysguard.linechart";
        position = {
          horizontal = 1054;
          vertical = 46;
        };
        size = {
          width = 420;
          height = 324;
        };
        sensors = [
          {
            name = "network/all/download";
            color = "39,119,255";
            label = "Down";
          }
          {
            name = "network/all/upload";
            color = "255,175,39";
            label = "Up";
          }
        ];
      };
    }
    {
      systemMonitor = {
        title = "Hard Disk Activity";
        displayStyle = "org.kde.ksysguard.linechart";
        position = {
          horizontal = 1502;
          vertical = 46;
        };
        size = {
          width = 276;
          height = 324;
        };
        sensors = [
          {
            name = "disk/all/write";
            color = "39,119,255";
            label = "Write";
          }
          {
            name = "disk/all/read";
            color = "255,175,39";
            label = "Read";
          }
        ];
      };
    }
    {
      systemMonitor = {
        title = "Disk Usage";
        displayStyle = "org.kde.ksysguard.horizontalbars";
        position = {
          horizontal = 1406;
          vertical = 398;
        };
        size = {
          width = 372;
          height = 180;
        };
        sensors = [
          {
            name = "disk/.*/usedPercent";
            color = "125,7,11";
            label = "Used";
          }
        ];
        totalSensors = ["disk/all/usedPercent"];
        textOnlySensors = ["disk/all/total"];
      };
    }
    {
      name = "org.kde.plasma.battery";
      position = {
        horizontal = 110;
        vertical = 542;
      };
      size = {
        width = 532;
        height = 500;
      };
    }
    {
      name = "org.kde.plasma.cameraindicator";
      position = {
        horizontal = 910;
        vertical = 654;
      };
      size = {
        width = 68;
        height = 68;
      };
    }
    {
      # Shortcut cheat sheet (modules/home/kde-keys).
      name = "local.shortcuts";
      position = {
        horizontal = 1006;
        vertical = 606;
      };
      size = {
        width = 516;
        height = 132;
      };
    }
    {
      name = "org.kde.plasma.volume";
      position = {
        horizontal = 686;
        vertical = 766;
      };
      size = {
        width = 500;
        height = 228;
      };
    }
    {
      name = "org.kde.kscreen";
      position = {
        horizontal = 1214;
        vertical = 766;
      };
      size = {
        width = 500;
        height = 244;
      };
    }
  ];

  # Runs after plasma-manager's own widget script (priority 2) has added them.
  programs.plasma.startup.desktopScript."desktop_layout" = {
    text = builtins.readFile ./desktop-layout.js;
    priority = 4;
  };
}
