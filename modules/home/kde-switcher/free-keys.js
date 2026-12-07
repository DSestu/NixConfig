// Frees Meta+Space / Meta+Shift+Space for the project board: the `local.projects`
// panel widgets lose their global shortcuts, and the "move" instance (now the
// board's Meta+Shift+Space) is removed. Prints what it changed.

const out = [];
panels().forEach(panel => panel.widgets("local.projects").forEach(w => {
  w.currentConfigGroup = ["General"];
  if (String(w.readConfig("move", false)) === "true") { w.remove(); out.push("removed move"); return; }
  if (w.globalShortcut) { w.globalShortcut = ""; out.push("cleared shortcut"); }
}));
print(out.join(", ") || "clean");
