// Responsive desktop widget layout (Plasma desktop scripting API).
//
// Each widget's box is stored as fractions of the screen (measured on a
// 1800x1125 desktop), so the arrangement and the gaps between widgets stay the
// same at any resolution. The script places every widget for the screen it is
// on now, and pre-writes Plasma's per-resolution geometry for common sizes so a
// monitor plugged in later shows the same arrangement.
//
// Usage: plasma-manager startup desktopScript (NixOS), or by hand:
//   qdbus org.kde.plasmashell /PlasmaShell evaluateScript "$(cat desktop-layout.js)"

const REF = { width: 1800, height: 1125 };
// x, y, width, height in reference pixels; keyed by plugin, or by title for
// system monitors (on NixOS they all share one plugin id).
const LAYOUT = {
  "Total CPU Use":                  [32,   48,  416, 304],
  "Memory Usage":                   [480,  48,  416, 304],
  "Network Speed":                  [928,  48,  416, 304],
  "Hard Disk Activity":             [1376, 48,  416, 304],
  "Temperatures":                   [480,  384, 416, 384],
  "Top Applications":               [928,  384, 416, 384],
  "Disk Usage":                     [1376, 384, 416, 256],
  "org.kde.plasma.battery":         [32,   384, 416, 672],
  "org.kde.plasma.cameraindicator": [1600, 672, 192, 96],
  "local.shortcuts":                [1376, 672, 192, 96],
  "org.kde.plasma.volume":          [480,  800, 864, 256],
  "org.kde.kscreen":                [1376, 800, 416, 256],
};
const RESOLUTIONS = [
  [1280, 720], [1280, 800], [1366, 768], [1440, 900], [1536, 864], [1600, 900],
  [1600, 1000], [1680, 1050], [1800, 1125], [1920, 1080], [1920, 1200],
  [2048, 1152], [2560, 1080], [2560, 1440], [2560, 1600], [2880, 1800],
  [3440, 1440], [3840, 2160],
];

function layoutKey(w) {
  if (w.type.indexOf("org.kde.plasma.systemmonitor") === 0) {
    w.currentConfigGroup = ["Appearance"];
    return w.readConfig("title", "");
  }
  return w.type;
}

function boxFor(spec, width, height) {
  const sx = width / REF.width, sy = height / REF.height;
  return [spec[0] * sx, spec[1] * sy, spec[2] * sx, spec[3] * sy].map(Math.round);
}

const report = [];
desktops().forEach(desktop => {
  // Inactive activities report screen -1; their config still knows the last one.
  desktop.currentConfigGroup = [];
  const index = desktop.screen >= 0 ? desktop.screen : Number(desktop.readConfig("lastScreen", 0));
  const screen = screenGeometry(Math.max(0, index));
  const placed = desktop.widgets()
    .map(w => ({ widget: w, spec: LAYOUT[layoutKey(w)] }))
    .filter(p => p.spec);
  if (!placed.length) return;

  // Other resolutions: Plasma reads ItemGeometries-<W>x<H> (in the containment's
  // top-level group) when that size is active.
  desktop.currentConfigGroup = [];
  RESOLUTIONS.forEach(([width, height]) => {
    const value = placed.map(p => "Applet-" + p.widget.id + ":" + boxFor(p.spec, width, height).join(",") + ",0;").join("");
    desktop.writeConfig("ItemGeometries-" + width + "x" + height, value);
  });

  // The current screen, applied live.
  placed.forEach(p => {
    const [x, y, width, height] = boxFor(p.spec, screen.width, screen.height);
    p.widget.geometry = { x: x, y: y, width: width, height: height };
  });
  report.push("screen " + desktop.screen + " (" + screen.width + "x" + screen.height + "): " + placed.length + " widgets");
});
print(report.join(" | "));
