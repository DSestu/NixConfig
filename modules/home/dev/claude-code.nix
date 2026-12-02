{
  config,
  pkgs,
  lib,
  ...
}: let
  # Upstream pins (marketplaces, plugins, skill repos) live in
  # ./agent-sources.nix so Cursor can be fed from the same commits.
  # See that file for the bump workflow.
  sources = import ./agent-sources.nix {inherit pkgs lib;};
  inherit (sources) marketplaces marketplaceSrcs pluginEntries;

  # ─── JSON payloads claude-code expects ──────────────────────────────────
  enabledPlugins =
    lib.listToAttrs (map (e: lib.nameValuePair e.id true) pluginEntries);

  knownMarketplaces =
    lib.mapAttrs (mpName: _: {
      source = {
        source = "github";
        repo = "${marketplaces.${mpName}.owner}/${marketplaces.${mpName}.repo}";
      };
      installLocation = "${config.home.homeDirectory}/.claude/plugins/marketplaces/${mpName}";
      lastUpdated = "1970-01-01T00:00:00.000Z";
    })
    marketplaces;

  installedPlugins = {
    version = 2;
    plugins = lib.listToAttrs (map (e:
      lib.nameValuePair e.id [
        {
          scope = "user";
          installPath = "${config.home.homeDirectory}/.claude/plugins/cache/${e.mpName}/${e.pluginName}/${e.version}";
          version = e.version;
          installedAt = "1970-01-01T00:00:00.000Z";
          lastUpdated = "1970-01-01T00:00:00.000Z";
          gitCommitSha = marketplaces.${e.mpName}.rev;
        }
      ])
    pluginEntries);
  };

  # i-have-adhd ships its ruleset as an opt-in-always skill: a SessionStart
  # hook that prints SKILL.md's body whenever the flag file exists. It's
  # normally installed as a plugin (hooks.json), but we link it as a plain
  # skill repo, so the hook is declared here instead. The script resolves
  # SKILL.md relative to its own path, so pointing at the store copy works.
  adhdAlwaysOnHook = "${sources.skillRepoSrcs.i-have-adhd}/hooks/always-on.sh";

  # Status line: a Tide-styled powerline bar (os / pwd / git segments reuse the
  # colors from modules/dual/fish.nix's tide theme), plus model, context-window
  # usage, session cost + line churn, and the 5h / 7d rate-limit windows.
  # The script reads Claude Code's status-line JSON on stdin; PATH is
  # substituted so it does not depend on the ambient environment.
  statuslineScript =
    pkgs.runCommand "claude-statusline.sh" {
      src = ./claude-files/statusline.sh;
      binPath = lib.makeBinPath [pkgs.jq pkgs.git pkgs.gawk pkgs.coreutils];
    } ''
      substitute "$src" "$out" --subst-var binPath
      chmod +x "$out"
    '';

  settings = {
    inherit enabledPlugins;
    statusLine = {
      type = "command";
      command = "${pkgs.bash}/bin/bash ${statuslineScript}";
      padding = 0;
    };
    hooks.SessionStart = [
      {
        matcher = "startup|resume|clear|compact";
        hooks = [
          {
            type = "command";
            command = "sh ${adhdAlwaysOnHook}";
            timeout = 5;
            statusMessage = "Loading i-have-adhd ruleset...";
          }
        ];
      }
    ];
    extraKnownMarketplaces =
      lib.mapAttrs (mpName: _: {
        source = {
          source = "github";
          repo = "${marketplaces.${mpName}.owner}/${marketplaces.${mpName}.repo}";
        };
      })
      marketplaces;
    effortLevel = "medium";
    model = "opus[1m]";
    # Opus orchestrates; subagents without a pinned model run on Sonnet.
    env.CLAUDE_CODE_SUBAGENT_MODEL = "sonnet";
    includeCoAuthoredBy = false;
  };

  # ─── home.file entries: marketplace + per-plugin cache symlinks ─────────
  marketplaceLinks = lib.mapAttrs' (mpName: src:
    lib.nameValuePair ".claude/plugins/marketplaces/${mpName}" {
      source = src;
    })
  marketplaceSrcs;

  pluginCacheLinks = lib.listToAttrs (map (e:
    lib.nameValuePair ".claude/plugins/cache/${e.mpName}/${e.pluginName}/${e.version}" {
      source =
        if e.pluginSubpath == ""
        then e.src
        else "${e.src}/${e.pluginSubpath}";
    })
  pluginEntries);

  toJSON = builtins.toJSON;
in {
  home.packages = [
    pkgs.claude-code
    pkgs.python3 # claude-mem worker's "My Work" refresh needs python3 >= 3.9 on PATH
    (pkgs.callPackage ./skill-browser {}) # `skills`: TUI over every skill, grouped by source
  ];

  # Read-only symlinks into the nix store — pinned source of truth.
  # Includes user-level CLAUDE.md + rules/ checked into this repo.
  home.file = marketplaceLinks // pluginCacheLinks // {
    ".claude/CLAUDE.md".source = ./claude-files/CLAUDE.md;
    ".claude/rules".source = ./claude-files/rules;
    ".claude/skill-groups.json".text = toJSON sources.skillGroups;
    # `recursive` links each skill individually so hand-written skills can
    # live in ~/.claude/skills alongside the pinned ones.
    ".claude/skills" = {
      source = sources.claudeSkillsTree;
      recursive = true;
    };
  };

  # Index + settings JSON files are written as regular (mutable) files so
  # claude-code can update lastUpdated timestamps without crashing. Each
  # home-manager activation overwrites them, re-asserting the pin.
  home.activation.claudeCodePluginIndex = lib.hm.dag.entryAfter ["writeBoundary"] ''
    install -d -m 0700 "$HOME/.claude/plugins"
    install -m 0600 /dev/stdin "$HOME/.claude/plugins/known_marketplaces.json" <<'JSON'
    ${toJSON knownMarketplaces}
    JSON
    install -m 0600 /dev/stdin "$HOME/.claude/plugins/installed_plugins.json" <<'JSON'
    ${toJSON installedPlugins}
    JSON
    install -d -m 0700 "$HOME/.claude"
    install -m 0600 /dev/stdin "$HOME/.claude/settings.json" <<'JSON'
    ${toJSON settings}
    JSON
    # Opt-in flag the i-have-adhd SessionStart hook checks: present = always on.
    touch "$HOME/.claude/.i-have-adhd-always"
  '';

  # User-scope MCP servers live in ~/.claude.json next to mutable session
  # state, so merge the key rather than replace the file (same as dbhub.nix).
  home.activation.claudeCodeSharedMcpServers = lib.hm.dag.entryAfter ["writeBoundary"] ''
    claude_json="$HOME/.claude.json"
    [ -f "$claude_json" ] || install -m 0600 /dev/stdin "$claude_json" <<<'{}'
    ${pkgs.jq}/bin/jq --argjson servers ${
      lib.escapeShellArg (toJSON sources.mcpServers)
    } '.mcpServers = (.mcpServers // {}) * $servers' \
      "$claude_json" > "$claude_json.hm-tmp"
    install -m 0600 "$claude_json.hm-tmp" "$claude_json"
    rm -f "$claude_json.hm-tmp"
  '';
}
