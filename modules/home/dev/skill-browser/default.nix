{
  lib,
  buildGoModule,
}:
# skills: TUI over every Claude Code skill, grouped by the plugin or repo it
# comes from (index: ~/.claude/skill-groups.json, from agent-sources.nix).
buildGoModule {
  pname = "skills";
  version = "0.1.0";

  src = lib.fileset.toSource {
    root = ./.;
    fileset = lib.fileset.unions [
      ./go.mod
      ./go.sum
      (lib.fileset.fileFilter (f: f.hasExt "go") ./.)
    ];
  };

  vendorHash = "sha256-UkJqQ5UbQZbvezKBLqIiVI5aiQPUEZYAEWmHefSgGxk=";

  ldflags = ["-s" "-w"];

  postInstall = "mv $out/bin/skill-browser $out/bin/skills";

  meta.mainProgram = "skills";
}
