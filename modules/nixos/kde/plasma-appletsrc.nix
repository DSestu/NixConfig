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
        # Current project's name (modules/home/kde-activities); the keys
        # belong to the project board (modules/home/kde-switcher).
        "local.projects"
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
          horizontal = 32;
          vertical = 48;
        };
        size = {
          width = 416;
          height = 304;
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
          horizontal = 480;
          vertical = 48;
        };
        size = {
          width = 416;
          height = 304;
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
          horizontal = 928;
          vertical = 48;
        };
        size = {
          width = 416;
          height = 304;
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
          horizontal = 1376;
          vertical = 48;
        };
        size = {
          width = 416;
          height = 304;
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
        title = "Temperatures";
        displayStyle = "org.kde.ksysguard.linechart";
        position = {
          horizontal = 480;
          vertical = 384;
        };
        size = {
          width = 416;
          height = 384;
        };
        sensors = [
          {
            name = "cpu/all/maximumTemperature";
            color = "39,119,255";
            label = "CPU";
          }
          {
            # Regex: the PCI address in the sensor id differs per machine.
            name = "lmsensors/nvme-.*/temp1";
            color = "255,175,39";
            label = "SSD";
          }
        ];
        settings."org.kde.ksysguard.linechart/General" = {
          rangeAutoY = false;
          rangeFromY = 20;
          rangeToY = 100;
        };
      };
    }
    {
      systemMonitor = {
        title = "Top Processes";
        # Not applicationstable: its CGroup code can crash plasmashell (6.6.5).
        displayStyle = "org.kde.ksysguard.processtable";
        position = {
          horizontal = 928;
          vertical = 384;
        };
        size = {
          width = 416;
          height = 384;
        };
        settings."org.kde.ksysguard.processtable/General" = {
          sortedColumns = ["name" "usage" "memory"];
          columnWidths = ["0.5" "0.22" "0.28"];
          sortColumn = "usage";
          columnDisplay = builtins.toJSON {
            name = "text";
            usage = "text";
            memory = "text";
            netInbound = "hidden";
            netOutbound = "hidden";
            ioCharactersActuallyReadRate = "hidden";
            ioCharactersActuallyWrittenRate = "hidden";
          };
        };
      };
    }
    {
      systemMonitor = {
        title = "Disk Usage";
        displayStyle = "org.kde.ksysguard.horizontalbars";
        position = {
          horizontal = 1376;
          vertical = 384;
        };
        size = {
          width = 416;
          height = 256;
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
        horizontal = 32;
        vertical = 384;
      };
      size = {
        width = 416;
        height = 672;
      };
    }
    {
      name = "org.kde.plasma.cameraindicator";
      position = {
        horizontal = 1600;
        vertical = 672;
      };
      size = {
        width = 192;
        height = 96;
      };
    }
    {
      # Shortcut cheat sheet (modules/home/kde-keys).
      name = "local.shortcuts";
      position = {
        horizontal = 1376;
        vertical = 672;
      };
      size = {
        width = 192;
        height = 96;
      };
    }
    {
      name = "org.kde.plasma.volume";
      position = {
        horizontal = 480;
        vertical = 800;
      };
      size = {
        width = 864;
        height = 256;
      };
    }
    {
      name = "org.kde.kscreen";
      position = {
        horizontal = 1376;
        vertical = 800;
      };
      size = {
        width = 416;
        height = 256;
      };
    }
  ];

  # Runs after plasma-manager's own widget script (priority 2) has added them.
  programs.plasma.startup.desktopScript."desktop_layout" = {
    text = builtins.readFile ./desktop-layout.js;
    priority = 4;
  };
}
