// Puts the two `local.projects` instances (switch on Meta+Space, move on
// Meta+Shift+Space) in the panel. Does nothing when a
// panel already has them (NixOS declares them in plasma-appletsrc.nix).

const all = panels();
if (all.some(p => p.widgets("local.projects").length)) print("present");
else {
  const panel = all.filter(p => p.location === "bottom")[0] || all[0];
  if (!panel) print("no panel");
  else {
    const pick = panel.addWidget("local.projects");
    pick.globalShortcut = "Meta+Space";
    const move = panel.addWidget("local.projects");
    move.currentConfigGroup = ["General"];
    move.writeConfig("move", true);
    move.reloadConfig();
    move.globalShortcut = "Meta+Shift+Space";
    // shortcut: they land at the panel's end; the live layout overwrites a
    // scripted AppletOrder, so drag them once in edit mode if you want them elsewhere.
    print("added");
  }
}
