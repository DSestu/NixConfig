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
      rev = "669039194fe272fe458c3c112cb6441b6dcc25a2";
      hash = "sha256-tOHJLgjW4AgqivlT13hDw1wzhG7OmV64HdqlaiTSRNQ=";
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
      rev = "a32f24407364c74c812b43c15926d638bee1e072";
      hash = "sha256-QlDk018RSGwHeLbPGQXSvtFpQTSsD+3pEVdaigTb3zQ=";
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
      rev = "ebd8654c2c627f721eb8f9c0d1bd4090a29f9e10";
      hash = "sha256-5m6JW3U6EMYUg4YVLh7nRRTWGY3shrFQ0wK0bediVFc=";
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
      rev = "bba73a8115d619bf7b48256b1bf81d5351f26463";
      hash = "sha256-VVImQv6eNTpTn445yX1/VNevr2GNmnH0OqPgwouYHaU=";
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
      rev = "d94baf8aebc4a470f0e81cddcb0795d7bf4b76a8";
      hash = "sha256-QpHneiI2zd8bCj4DEJH6hij2cKaRPp76xjpCoz6tzqA=";
      plugins = {
        impeccable = {
          version = "4.13.1";
          pluginSubpath = "plugin";
          skillsSubpath = "skills";
        };
      };
    };
    context-mode = {
      owner = "mksglu";
      repo = "context-mode";
      rev = "ffb609fc32889481ef6ba1bc20d2f57339be9bc8";
      hash = "sha256-qPFpAfqvu99OMqCqXiNjz2nvopdPFvKiVq+ub2ZrlsA=";
      plugins = {
        context-mode = {
          version = "2.2.7";
          # Upstream moved the plugin out of the repo root in v2.2.x.
          pluginSubpath = "plugins/claude-code";
          skillsSubpath = "skills";
        };
      };
    };
    thedotmack = {
      owner = "thedotmack";
      repo = "claude-mem";
      rev = "7d7b07b1eaaeea5a05ff066c8c83bfa314c27989";
      hash = "sha256-8jKk7f4LzSZfE1zXmOlz2VZ+2JSW3ROPS6UiXPE3fb4=";
      plugins = {
        claude-mem = {
          version = "17.2.4";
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
      rev = "523eb36dee00ab9c4c1d7a5eff1406e49ea5bc10";
      hash = "sha256-B9qePsBXLCXvJqKqoSsI/KDt2djKyplwZqoIwsRZkcM=";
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
      rev = "ad81b313fe9708039bde40a286605540bab736e9";
      hash = "sha256-j5bvgDJQ0KZT2cZ3+HPaxtkPixklIJZ6cknFzJYtcgc=";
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
      rev = "cac5dd3efd9edbc241056c5059e0d7cf6da89311";
      hash = "sha256-8PoFoheXePJhC+0X72/RE7DnoL+G5mdz/2YthijkAWw=";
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
      rev = "a56f7bb668ab23fec8d33f7af353ac7ed2fe1895"; # rea-agents-6.4.0
      hash = "sha256-aAbOYpsT6QhlLAZDtVHZ1Acz6uIqrVEd4p49s/2FJgc=";
      skillsSubpath = ".agents/skills";
      skills = ["reverse-engineer-anything"];
      autoUpdate = false;
    };
    firecrawl = {
      owner = "firecrawl";
      repo = "firecrawl";
      rev = "60e708c9588cdd027f24cd1b6de29abc0c6c3cb0";
      hash = "sha256-uHSNvVpS2OgWoGICdslDGht4zMTqosrgwbESLLxcYfw=";
      skillsSubpath = "skills";
    };
    claude-trading-skills = {
      owner = "tradermonty";
      repo = "claude-trading-skills";
      rev = "4f936fa958bbb1ee30c94dca1e70c9f40744db8b";
      hash = "sha256-61Uoa0gE27AEn/weEIxaJhiwOBiNem1TZLHQgbTSpd8=";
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
