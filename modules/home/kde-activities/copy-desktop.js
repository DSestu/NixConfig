// Copies one activity's primary desktop (widgets with their config and layout,
// wallpaper) to another activity's. Plasma desktop scripting API, run through
// org.kde.PlasmaShell.evaluateScript by the project board (modules/home/kde-switcher),
// which fills @FROM@ and @TO@ with activity ids. Prints "copied N", "skip: …" or "wait: …".

const FROM = "@FROM@", TO = "@TO@";

// Primary = the containment on screen 0. Inactive activities report screen -1,
// so for those read the lastScreen config key (scripting has no property for it).
// The target must be the current activity: Plasma only binds a containment to
// screen 0 when the activity is shown, and ignores a lastScreen written earlier.
function onScreen(d, s) {
  d.currentConfigGroup = [];
  return d.screen === s || (d.screen < 0 && Number(d.readConfig("lastScreen", -1)) === s);
}
function primary(activity) {
  return desktopsForActivity(activity)
    .filter(d => onScreen(d, 0))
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
  // The stored box for this screen size: w.geometry reads it inset by the applet
  // margins, so setting that back shifts every widget ~16 px.
  const sg = screenGeometry(0), stored = {};
  src.currentConfigGroup = [];
  String(src.readConfig("ItemGeometries-" + sg.width + "x" + sg.height, "")).split(";").forEach(e => {
    const m = e.match(/^Applet-(\d+):([\d.]+),([\d.]+),([\d.]+),([\d.]+)/);
    if (m) stored[m[1]] = { x: +m[2], y: +m[3], width: +m[4], height: +m[5] };
  });
  const ids = {}; // source applet id -> new applet id
  src.widgets().forEach(w => {
    const g = stored[w.id] || w.geometry;
    // Keep the preset type (…systemmonitor.cpu): copied as the generic
    // systemmonitor, Plasma 6.6 draws it blank even with the same config.
    const copy = dst.addWidget(w.type, g.x, g.y, g.width, g.height);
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

  // Other screens: the wallpaper only, so a project switch doesn't change it.
  for (let s = 1; s < screenCount; s++) {
    const from = desktopsForActivity(FROM).filter(d => onScreen(d, s))[0];
    const to = desktopsForActivity(TO).filter(d => d.screen === s)[0];
    if (!from || !to) continue;
    to.wallpaperPlugin = from.wallpaperPlugin;
    copyGroup(from, to, ["Wallpaper"]);
    to.currentConfigGroup = [];
    to.reloadConfig();
  }
  print("copied " + Object.keys(ids).length);
}
