// Puts a `local.projects` instance (the current project's name; keys belong to
// the project board, modules/home/kde-switcher) in the panel. Does nothing when
// a panel already has it (NixOS declares it in plasma-appletsrc.nix).

const all = panels();
if (all.some(p => p.widgets("local.projects").length)) print("present");
else {
  const panel = all.filter(p => p.location === "bottom")[0] || all[0];
  if (!panel) print("no panel");
  else {
    panel.addWidget("local.projects");
    // shortcut: it lands at the panel's end; the live layout overwrites a
    // scripted AppletOrder, so drag it once in edit mode if you want it elsewhere.
    print("added");
  }
}
