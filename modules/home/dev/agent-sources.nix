# Shared upstream pins for AI coding agents.
#
# `dev/claude-code.nix` and `dev/cursor.nix` both import this file so the two
# agents are fed from the *same* pinned commits — one place to bump, no skew
# between what Claude sees and what Cursor sees.
#
# Only Claude Code understands the marketplace/plugin machinery, so it also
# consumes `marketplaces` / `pluginEntries` directly. Cursor has no plugin
# loader, so it gets flat skill/command trees assembled from the same sources.
#
# Update workflow (unchanged):
#   1. bump rev to the desired commit SHA
#   2. set hash to lib.fakeHash, rebuild, copy the hash Nix reports back here
#   3. bump version if the plugin's plugin.json version changed
{
  pkgs,
  lib,
}: let
  # ─── Claude Code plugin marketplaces ────────────────────────────────────
  # `pluginSubpath` is the path within the repo where the plugin lives
  # (matches the `source` field in the marketplace's marketplace.json).
  # `skillsSubpath` / `commandsSubpath` are relative to the plugin root and
  # exist only so Cursor can be handed the same skills and commands.
  marketplaces = {
    claude-plugins-official = {
      owner = "anthropics";
      repo = "claude-plugins-official";
      rev = "c976f697a0dd0ea98e9836908c6954f490674239";
      hash = "sha256-YpD1aY2qbQWz56v7EeuQDZNbUCZTEbecILQQN08uPJ0=";
      plugins = {
        pyright-lsp = {
          version = "1.0.0";
          pluginSubpath = "plugins/pyright-lsp";
        };
      };
    };
    addy-agent-skills = {
      owner = "addyosmani";
      repo = "agent-skills";
      rev = "57d90c8b288b6d87787e6451f24af6e095ef4488";
      hash = "sha256-AjTH0d/+BcRkmM1Ltzxl8XqJ98ZxBSl5RF6TbUrpgPA=";
      plugins = {
        agent-skills = {
          version = "1.0.0";
          # Plugin source is the repo root.
          pluginSubpath = "";
          skillsSubpath = "skills";
          commandsSubpath = ".claude/commands";
        };
      };
    };
    humanizer = {
      owner = "blader";
      repo = "humanizer";
      rev = "a7d8ee075f06e624024beac0d4485b179a5e16ab";
      hash = "sha256-68wIor6AOHc5s49HX4872VFlnTpNkgplGIlDMzSQqjg=";
      plugins = {
        humanizer = {
          version = "2.11.2";
          # Plugin source is the repo root.
          pluginSubpath = "";
          # Unusual layout: SKILL.md sits at the repo root (plugin.json says
          # `skills: ["./"]`), so there is no directory *of* skills to hand
          # Cursor. `skillRootName` wraps the root as a single skill dir.
          skillRootName = "humanizer";
        };
      };
    };
    ponytail = {
      owner = "DietrichGebert";
      repo = "ponytail";
      rev = "5cc61361772831d090f2f4c37129580d3be692ff";
      hash = "sha256-W8ZTj0LUwS7uv8r2GUtgIO2d1Hiy4k73jCicv8aNMQE=";
      plugins = {
        ponytail = {
          version = "4.9.0";
          pluginSubpath = "";
          skillsSubpath = "skills";
          # No commandsSubpath: the repo's commands/ holds Codex-flavoured
          # .toml files, which neither Claude Code nor Cursor loads (both
          # want .md). The six skills carry the same behaviour.
        };
      };
    };
    diagram-design = {
      owner = "cathrynlavery";
      repo = "diagram-design";
      rev = "d6783b4a0ea703f0b8f67df3c0295b6bd0fc49a8";
      hash = "sha256-mS0jDqRxvzp23+iV3c5SwFyp1Ut9466Z27YyaA3z6qI=";
      plugins = {
        diagram-design = {
          version = "2.6.18";
          pluginSubpath = "";
          skillsSubpath = "skills";
          commandsSubpath = "commands";
        };
      };
    };
    impeccable = {
      owner = "pbakaus";
      repo = "impeccable";
      rev = "6a5c946804d4429fbc04662917b5f1d1cd276be9";
      hash = "sha256-oACVKOsbnNSisNWLoLJufcKw2duvjUVY0pkGigRZJck=";
      plugins = {
        impeccable = {
          version = "4.13.8";
          pluginSubpath = "plugin";
          skillsSubpath = "skills";
        };
      };
    };
    context-mode = {
      owner = "mksglu";
      repo = "context-mode";
      rev = "4eda4698fd90dd7b26769fe568d42031efba2878";
      hash = "sha256-+kHkytVrhpmrwgXHxpq1svZqKsXGx2rjwZafEdzdfbI=";
      plugins = {
        context-mode = {
          version = "2.2.18";
          # Upstream moved the plugin out of the repo root in v2.2.x.
          pluginSubpath = "plugins/claude-code";
          skillsSubpath = "skills";
        };
      };
    };
    thedotmack = {
      owner = "thedotmack";
      repo = "claude-mem";
      rev = "ae916865977c8125e6c7b1855656e745bfd3dd31";
      hash = "sha256-vn4evMkSOwrdUc58eZPAxPQIJMvaFw7WA0Mf2dkM9dE=";
      plugins = {
        claude-mem = {
          version = "17.5.0";
          pluginSubpath = "plugin";
          skillsSubpath = "skills";
        };
      };
    };
    # Key = the name in its marketplace.json. The repo also offers per-engine
    # plugins; `gamedev` is the superset (router + all skills), so only it.
    awesome-gamedev-agent-skills = {
      owner = "gamedev-skills";
      repo = "awesome-gamedev-agent-skills";
      rev = "88cd631ecabee53d1a5d0bdb3e05bfab095249a8";
      hash = "sha256-cgkisb3lsxuilQLM8WbDOP0B8U7YwXZpgzH8a4vLACg=";
      plugins = {
        gamedev = {
          version = "2.0.0";
          pluginSubpath = "";
          # Skills sit at skills/<category>/<name>, listed one by one in
          # marketplace.json, so they are flattened from the manifest.
          skillsFromManifest = true;
          # agent-skills already owns this name in Cursor's flat tree.
          cursorSkip = ["performance-optimization"];
        };
      };
    };
    hallmark = {
      owner = "Nutlope";
      repo = "hallmark";
      rev = "04977e15f3dfd6ee4b74c887dac3eb52665d6c92";
      hash = "sha256-xfHv/bcZcYoqEeX2hCZOADCEJ2m3tRDflKJmyiR5LNk=";
      plugins = {
        hallmark = {
          version = "2.0.0";
          pluginSubpath = "skills";
          skillsFromManifest = true;
        };
      };
    };
    ui-ux-pro-max-skill = {
      owner = "nextlevelbuilder";
      repo = "ui-ux-pro-max-skill";
      rev = "dc798091282c826f85948d65968ac75492e62b9d";
      hash = "sha256-l3i0Suir0ipNDqm6U9JxpfDGLCJOzJFGIaFpnFAonEI=";
      plugins = {
        ui-ux-pro-max = {
          version = "2.15.0";
          pluginSubpath = "";
          skillsSubpath = ".claude/skills";
        };
      };
    };
  };

  # ─── Plain skill repos (no marketplace.json / plugin.json) ───────────────
  # Repos that just ship a `skills/` tree of <name>/SKILL.md dirs. The format
  # is identical for Claude Code and Cursor, so both link the same tree.
  skillRepos = {
    refactoring-skills = {
      owner = "mickeyyaya";
      repo = "refactoring-skills";
      rev = "cd0c22762849bd846115a1e10f403759bd7e4f92";
      hash = "sha256-mCMmfULCtiLJ0JTSGSWbC6f0+qFeWwJ0RqrzQbHBX9M=";
      # Subdirectory holding the skill folders.
      skillsSubpath = "skills";
    };
    i-have-adhd = {
      owner = "ayghri";
      repo = "i-have-adhd";
      rev = "658a9d0ff51e087300d864d8fa3569426337f997";
      hash = "sha256-CflypQ4xAqRdxFW9/PaPawlDcl1r80Se/qdPxitKbB8=";
      skillsSubpath = "skills";
    };
    logo-design-skill = {
      owner = "kaankiziltug";
      repo = "logo-design-skill";
      rev = "9e92d677c1c4b971c13f492d62d81a3de7d27442";
      hash = "sha256-vBi8K5fZq3Xwx2TmC8im4rh8W7ixhOlGKERIasdS1L8=";
      skillsSubpath = "skills";
    };
    # REA ships an npm package, not a plugin: the skill is pinned here and the
    # MCP server (below, `mcpServers.rea`) runs the npm release cut from the
    # same tag, so instructions and tools stay in step. npm-update.sh bumps both
    # together (version in npm.nix). autoUpdate = false keeps
    # agent-source-update.sh from moving this to upstream HEAD, which runs
    # ahead of the npm release (and once broke the build by moving the skill
    # dir). `skills` drops the dev-only skills that share the dir.
    rea = {
      owner = "morluto";
      repo = "rea";
      rev = "57fb885602b99388366fd3a55d2c0dbf3ac12ac3"; # rea-agents-7.1.0
      hash = "sha256-z2vRwBQ5mYwGiCGNWqPXWOKd2KtoQuRBqfk5CVEopaU=";
      skillsSubpath = ".agents/skills";
      skills = ["reverse-engineer-anything"];
      autoUpdate = false;
    };
    firecrawl = {
      owner = "firecrawl";
      repo = "firecrawl";
      rev = "30db9e2b2fd558aac4788a866dd5cf02d53b181c";
      hash = "sha256-JlZMTJRc8DEFouHkxi2AW6D5NCnCFWfMcgqN/HFc09w=";
      skillsSubpath = "skills";
    };
    claude-trading-skills = {
      owner = "tradermonty";
      repo = "claude-trading-skills";
      rev = "e10d2a82c9d56e8a304fdb30604a7c63efbb2352";
      hash = "sha256-ZXMIxQ/e0OqlfkbryLDxsWkm2D+5ohKosd2KoiDkJtM=";
      skillsSubpath = "skills";
    };
  };

  # ─── MCP servers shared by Claude Code and Cursor ───────────────────────
  # Servers that don't come from a plugin's .mcp.json. claude-code.nix merges
  # them into ~/.claude.json, cursor.nix into ~/.cursor/mcp.json.
  mcpServers = {
    # Ghidra is REA's native-analysis provider (it checks for 12.1.x). Paths
    # are passed explicitly: MCP servers don't inherit a login shell's PATH.
    rea = {
      type = "stdio";
      command = "${pkgs.nodejs}/bin/npx";
      args = ["-y" (with (import ../../../npm.nix).rea-agents; "${package}@${version}") "mcp"];
      env = {
        GHIDRA_INSTALL_DIR = "${pkgs.ghidra}/lib/ghidra";
        JAVA_HOME = "${pkgs.openjdk21}/lib/openjdk";
      };
    };
  };

  # ─── Derived state ──────────────────────────────────────────────────────
  mkSrc = m:
    pkgs.fetchFromGitHub {
      inherit (m) owner repo rev hash;
    };

  marketplaceSrcs = lib.mapAttrs (_: mkSrc) marketplaces;

  # Repo roots of the plain skill repos, for consumers that need a file the
  # skills tree doesn't carry (e.g. i-have-adhd's SessionStart hook script).
  skillRepoSrcs = lib.mapAttrs (_: mkSrc) skillRepos;

  pluginEntries = lib.concatLists (lib.mapAttrsToList (mpName: mp:
    lib.mapAttrsToList (pluginName: p: {
      inherit mpName pluginName;
      inherit (p) version pluginSubpath;
      skillsSubpath = p.skillsSubpath or null;
      commandsSubpath = p.commandsSubpath or null;
      skillRootName = p.skillRootName or null;
      skillsFromManifest = p.skillsFromManifest or false;
      cursorSkip = p.cursorSkip or [];
      src = marketplaceSrcs.${mpName};
      id = "${pluginName}@${mpName}";
    }) (mp.plugins or {}))
  marketplaces);

  # Store path of a plugin's own root (what CLAUDE_PLUGIN_ROOT points at).
  pluginRootOf = e:
    if e.pluginSubpath == ""
    then e.src
    else "${e.src}/${e.pluginSubpath}";

  # id ("claude-mem@thedotmack") -> plugin root store path. Lets consumers
  # reach into a plugin for things Cursor needs wired by hand, e.g. an MCP
  # server entrypoint.
  pluginRoots =
    lib.listToAttrs (map (e: lib.nameValuePair e.id (pluginRootOf e)) pluginEntries);

  # Subdirectories of plugins that hold skills / commands, skipping plugins
  # that ship neither.
  pluginDirs = attr:
    lib.concatMap (e:
      lib.optional (e.${attr} != null) "${pluginRootOf e}/${e.${attr}}")
    pluginEntries;

  # The skills a plugin's marketplace.json lists one by one (nested dirs),
  # flattened to <name>/ dirs of file symlinks (cp -rs, see skillRepoDirs),
  # minus `skip`. Read from the manifest so a pin bump needs no edit here.
  manifestSkills = e: skip:
    pkgs.runCommand "${e.pluginName}-skills" {nativeBuildInputs = [pkgs.jq];} ''
      mkdir $out
      jq -r --arg p ${e.pluginName} '.plugins[] | select(.name == $p) | .skills[]' \
        ${e.src}/.claude-plugin/marketplace.json |
      while read -r s; do
        n=$(basename "$s")
        case " ${toString skip} " in *" $n "*) continue ;; esac
        cp -rs ${pluginRootOf e}/"$s" $out/"$n"
      done
      [ -n "$(ls $out)" ] || { echo "no skills for ${e.pluginName} in marketplace.json" >&2; exit 1; }
    '';

  manifestPlugins = lib.filter (e: e.skillsFromManifest) pluginEntries;

  # A plugin whose SKILL.md *is* its own root is not a directory of skills, so
  # it cannot be symlinkJoin'd into the flat tree directly (that would splat
  # README.md, agents/, … into ~/.cursor/skills). Link it under its name.
  wrapSkillDir = name: path:
    pkgs.runCommand "skill-dir-${name}" {} ''
      mkdir -p $out
      ln -s ${path} $out/${name}
    '';

  pluginRootSkillDirs =
    lib.concatMap (e:
      lib.optional (e.skillRootName != null)
      (wrapSkillDir e.skillRootName (pluginRootOf e)))
    pluginEntries;

  # A repo with `skills` contributes only those <name>/ dirs; otherwise its
  # whole skills dir is joined in. The filtered dirs are copied as real dirs
  # of file symlinks (cp -rs), not wrapSkillDir's single dir symlink: the
  # trees are linked with `recursive = true`, so a skill that was a real dir
  # in ~/.claude/skills would collide with a symlink and fail activation.
  skillRepoDirs = lib.mapAttrsToList (name: r: let
    root =
      if r.skillsSubpath == ""
      then skillRepoSrcs.${name}
      else "${skillRepoSrcs.${name}}/${r.skillsSubpath}";
  in
    if r ? skills
    then
      pkgs.runCommand "${name}-skills" {} ''
        mkdir $out
        ${lib.concatMapStrings (s: "cp -rs ${root}/${s} $out/\n") r.skills}
      ''
    else root)
  skillRepos;

  # Skills written in this repo (<name>/SKILL.md dirs), not pinned upstream.
  localSkillsDir = ./claude-files/skills;

  joinTree = name: paths: pkgs.symlinkJoin {inherit name paths;};

  # Where each skill comes from, for the `skills` browser (dev/skill-browser),
  # which reads it from ~/.claude/skill-groups.json. The flat skill trees lose
  # this; descriptions are read at runtime from plugin.json / README.md.
  skillGroups =
    lib.concatMap (e: let
      root = pluginRootOf e;
      mp = marketplaces.${e.mpName};
      dir =
        if e.skillsSubpath != null
        then "${root}/${e.skillsSubpath}"
        else if e.skillsFromManifest
        then "${manifestSkills e []}"
        else if e.skillRootName != null
        then root
        else null;
    in
      lib.optional (dir != null) {
        name = e.pluginName;
        kind = "plugin";
        url = "https://github.com/${mp.owner}/${mp.repo}";
        inherit root;
        skillsDir = dir;
      })
    pluginEntries
    ++ lib.mapAttrsToList (name: r: let
      root = "${skillRepoSrcs.${name}}";
    in {
      inherit name root;
      kind = "repo";
      url = "https://github.com/${r.owner}/${r.repo}";
      skillsDir =
        if r.skillsSubpath == ""
        then root
        else "${root}/${r.skillsSubpath}";
      only = r.skills or null;
    })
    skillRepos
    ++ [
      {
        name = "sestu";
        kind = "local";
        description = "Skills written in NixConfig (modules/home/dev/claude-files/skills).";
        root = "${localSkillsDir}";
        skillsDir = "${localSkillsDir}";
      }
    ];
in {
  inherit marketplaces skillRepos marketplaceSrcs skillRepoSrcs pluginEntries pluginRoots mcpServers skillGroups;

  # Claude Code loads plugin skills through the plugin loader (namespaced as
  # `plugin:skill`), so only the plain skill repos and local skills go in
  # ~/.claude/skills.
  claudeSkillsTree = joinTree "claude-skills" (skillRepoDirs ++ [localSkillsDir]);

  # Cursor has no plugin loader: flatten repo skills *and* plugin skills into
  # one tree so ~/.cursor/skills ends up with the same skill set.
  cursorSkillsTree =
    joinTree "cursor-skills"
    (skillRepoDirs
      ++ [localSkillsDir]
      ++ pluginDirs "skillsSubpath"
      ++ pluginRootSkillDirs
      ++ map (e: manifestSkills e e.cursorSkip) manifestPlugins);

  # Plugin slash-commands, for ~/.cursor/commands.
  cursorCommandsTree = joinTree "cursor-commands" (pluginDirs "commandsSubpath");
}
