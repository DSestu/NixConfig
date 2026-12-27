{
  lib,
  buildGoModule,
  gitMinimal,
}:
# integrator: live page over the agents and worktrees of a repo.
# Spec in docs/spec-integrator.md. Needs `git`, `t3`, `bash` and
# `gh` on PATH at runtime, and `tailscale` for --tailscale.
buildGoModule {
  pname = "integrator";
  version = "0.1.0";

  src = lib.fileset.toSource {
    root = ./.;
    fileset = lib.fileset.unions [
      ./go.mod
      ./internal/web/page
      ./internal/t3/testdata
      (lib.fileset.fileFilter (f: f.hasExt "go") ./.)
    ];
  };

  vendorHash = null; # standard library only

  env.CGO_ENABLED = 0;
  ldflags = ["-s" "-w"];

  nativeCheckInputs = [gitMinimal]; # tests run on real temporary repos

  meta.mainProgram = "integrator";
}
