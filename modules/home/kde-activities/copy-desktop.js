// Copies one activity's primary desktop (widgets with their config and layout,
// wallpaper) to another activity's. Plasma desktop scripting API, run through
// org.kde.PlasmaShell.evaluateScript by `kde-projects`, which fills @FROM@ and
// @TO@ with activity ids. Prints "copied N", "skip: …" or "wait: …".

const FROM = "@FROM@", TO = "@TO@";

// Primary = the containment on screen 0. Inactive activities report screen -1,
// so for those read the lastScreen config key (scripting has no property for it).
// The target must be the current activity: Plasma only binds a containment to
// screen 0 when the activity is shown, and ignores a lastScreen written earlier.
function primary(activity) {
  return desktopsForActivity(activity)
    .filter(d => {
      d.currentConfigGroup = [];
      return d.screen === 0 || (d.screen < 0 && Number(d.readConfig("lastScreen", -1)) === 0);
    })
    .sort((a, b) => b.widgets().length - a.widgets().length)[0];
}

// Every key of `path` and of its subgroups, depth first.
function copyGroup(src, dst, path) {
  src.currentConfigGroup = path;
  dst.currentConfigGroup = path;
  src.configKeys.forEach(k => dst.writeConfig(k, src.readConfig(k)));
  src.configGroups.slice().forEach(g => copyGroup(src, dst, path.concat([g])));
}

const src = primary(FROM), dst = desktopsForActivity(TO).filter(d => d.screen === 0)[0];
if (!src) print("skip: no desktop for " + FROM);
else if (!dst) print("wait: " + TO + " is not on screen 0 yet");
else if (dst.widgets().length) print("skip: target already has widgets");
else {
  const ids = {}; // source applet id -> new applet id
  src.widgets().forEach(w => {
    const g = w.geometry;
    // System monitor presets (…systemmonitor.cpu) are copied as the generic
    // plugin plus their config (face, sensors, title), as NixOS declares them.
    // shortcut: on Plasma 6.6 a system monitor added by script has no face
    // controller until plasmashell restarts, so it is blank until the next
    // login; revisit when KDE fixes it (plasma-workspace MR 5338 is related).
    const type = w.type.indexOf("org.kde.plasma.systemmonitor") === 0 ? "org.kde.plasma.systemmonitor" : w.type;
    const copy = dst.addWidget(type, g.x, g.y, g.width, g.height);
    // addWidget insets the box by the applet margins; set the exact one.
    copy.geometry = { x: g.x, y: g.y, width: g.width, height: g.height };
    copyGroup(w, copy, []);
    copy.reloadConfig(); // system monitors load their face before the config lands
    ids[w.id] = copy.id;
  });

  // Per-resolution layouts name applets by id: rewrite them for the new ones.
  src.currentConfigGroup = [];
  dst.currentConfigGroup = [];
  src.configKeys.filter(k => k.indexOf("ItemGeometries") === 0).forEach(k => {
    const entries = String(src.readConfig(k, "")).split(";").map(e => {
      const m = e.match(/^Applet-(\d+):(.*)$/);
      return m && ids[m[1]] ? "Applet-" + ids[m[1]] + ":" + m[2] + ";" : "";
    });
    dst.writeConfig(k, entries.join(""));
  });

  dst.wallpaperPlugin = src.wallpaperPlugin;
  copyGroup(src, dst, ["Wallpaper"]);
  dst.reloadConfig();
  print("copied " + Object.keys(ids).length);
}
