// Project board: one full-screen view of every project (Plasma activity).
// Left: a rail of project cards (each a mini 3x3 of its desktops). Right: the
// selected project's desktops with live window thumbnails. Dragging a window
// over project cards adds each one.
import QtQuick
import QtQuick.Effects
import QtQuick.Layouts
import QtQuick.Shapes
import org.kde.kirigami as Kirigami
import org.kde.kwin as KWinComponents
import org.kde.plasma.components as PC3

KWinComponents.SceneEffect {
    id: effect

    // default.nix fills this with modules/home/kde-activities/copy-desktop.js.
    readonly property string copyScript: ""

    property var names: ({})              // activity id -> name
    property var wallpapers: ({})         // activity id -> wallpaper image URL (of wallScreen); absent = unknown, fall back to the live desktop
    property string wallScreen: ""        // output of Plasma screen 0
    property var wallpapersBy: ({})       // output name -> { activity id -> image URL }
    // The wallpaper images known for output `name` (none on the others).
    // An output's own image, else screen 0's: a blurred guess beats the live-desktop capture, which misfires on other outputs.
    function wpsFor(name) { return Object.assign({}, wallpapers, wallpapersBy[name] || {}); }
    property string selected: ""          // project shown in the grid
    property var selectedWindow: null
    property string query: ""
    property int railIndex: 0
    property string renaming: ""          // project id being renamed
    property string deleting: ""          // project id waiting for confirmation
    property string deleteDest: ""        // project id, or "close"
    property string previousActivity: ""
    property string lastActivity: KWinComponents.Workspace.currentActivity
    // KWin shows a window on activities x desktops (no per-activity desktops), so the
    // board keeps { window id: { activity: [desktop ids] } } and re-applies it on switch.
    property var placement: ({})
    // The binding above may already hold the new id when the change signal fires; pin it.
    Component.onCompleted: { lastActivity = KWinComponents.Workspace.currentActivity; refreshWallpapers(); }
    property string boardScreen: ""
    property var hoverDesk: null   // desktop cell under the pointer (4-finger-down zooms into it)
    property var undoStack: []
    property string notice: ""

    // Zoom, as KWin's Grid View does it: one value drives the board between
    // the real desktop (0) and the board (1); opening and closing animate it.
    property real gridVal: 0
    // gridVal minus the 0.002 render kick: geometry must sit exactly on the real desktop at the start.
    readonly property real geoVal: Math.max(0, (gridVal - 0.002) / 0.998)
    readonly property bool zooming: zoomAnim.running
    property bool isOpen: false           // open, or opening (not closing)
    property var focusDesktop: null       // the desktop zoomed out of / into
    property bool zoomOn: false           // zoom (grid shows that desktop) or just fade
    property rect boardScreenGeo
    NumberAnimation {
        id: zoomAnim
        target: effect
        property: "gridVal"
        duration: Kirigami.Units.longDuration * 1.5   // ~300 ms, follows the animation speed setting
        easing.type: Easing.OutCubic
        onFinished: if (!effect.isOpen) { effect.visible = false; effect.viewUp = false; }
    }
    function animateTo(v) {
        zoomAnim.stop();
        zoomAnim.from = gridVal;
        zoomAnim.to = v;
        zoomAnim.start();
    }

    // Drag state. Nothing is written to KWin until the drop.
    property var hoveredWindow: null      // window under the pointer (never while dragging)
    property var focusedWindow: null      // window picked with Tab
    property var focusDesk: null          // the desktop it was picked on
    property var selDesk: null            // desktop picked with the arrows
    property bool deskNav: false          // selDesk is shown and Enter goes there
    // The window the board highlights: hover wins over keyboard focus.
    readonly property var lit: hoveredWindow ? hoveredWindow : focusedWindow
    // Gaps between tiles report "no window" for a few frames; clearing late keeps the dimming from blinking.
    function hoverTo(w) { if (w) { hoverClear.stop(); if (hoveredWindow !== w) hoveredWindow = w; } else if (hoveredWindow) hoverClear.restart(); }
    Timer { id: hoverClear; interval: 160; onTriggered: effect.hoveredWindow = null }
    onSelectedChanged: focusedWindow = null
    property var wasOn: ({})              // window id -> desktop it was on before "all desktops"
    property var dragWindow: null
    property string dragFrom: ""          // project the drag started in
    property var dragMap0: ({})           // { project: [desktop ids] } of the window at drag start
    property var dragDs: []               // desktops swept with Ctrl in the starting project
    property bool dragCtrl: false
    property string hotP: ""              // project card under the pointer
    property string hotD: ""              // desktop id under the pointer
    property string springP: ""           // card being held (450 ms opens it)

    // The approved mockup's palette, literal (not theme colours).
    readonly property color acc: "#5fa8e8"
    readonly property color accSoft: Qt.rgba(95 / 255, 168 / 255, 232 / 255, 0.22)
    readonly property color ink: "#eef1f6"
    readonly property color mute: Qt.rgba(238 / 255, 241 / 255, 246 / 255, 0.64)
    readonly property color faint: Qt.rgba(238 / 255, 241 / 255, 246 / 255, 0.4)
    readonly property color line: Qt.rgba(1, 1, 1, 0.08)
    readonly property var palette: ["#c497e0", "#e0a458", "#5fa8e8", "#9ccf8a", "#7fd1c7"]
    // Per-project colour: the mockup palette in activity order, cycling.
    function accent(id) {
        const i = KWinComponents.Workspace.activities.indexOf(String(id));
        return palette[(i < 0 ? 0 : i) % palette.length];
    }
    // Windows shown on desktop `did` of project `pid` (what a desktop cell draws).
    // Only those on output `out` (each monitor's board shows its own windows).
    function deskWindows(pid, did, out) {
        return Array.from(KWinComponents.Workspace.windows).filter(w => (w.normalWindow || w.dialog) && !w.skipTaskbar && w.output && w.output.name === out && desksIn(w, pid).indexOf(did) !== -1);
    }
    function layoutRects(ws, W, H, pv, ph, gp) {
        const n = ws.length, out = [];
        if (!n || W <= 0 || H <= 0) return out;
        const cw = W * (1 - 2 * ph), ch = H - 2 * W * pv, gap = cw * gp;
        const ar = ws.map(w => Math.max(0.2, w.width / Math.max(1, w.height)));
        // Never taller than ch: shrink the width with it, so a tile keeps its window's aspect.
        let wd = ar.map(a => Math.min(n === 1 ? cw : cw * 0.94 / n, ch * a));
        let tot = wd.reduce((x, y) => x + y, 0) + gap * (n - 1);
        if (tot > cw) { const k = (cw - gap * (n - 1)) / (tot - gap * (n - 1)); wd = wd.map(v => v * k); tot = cw; }
        let x = (W - tot) / 2;
        for (let i = 0; i < n; i++) {
            const h = Math.min(ch, wd[i] / ar[i]);
            out.push({ x: x, y: (H - h) / 2, w: wd[i], h: h });
            x += wd[i] + gap;
        }
        return out;
    }
    function name(id) { return names[id] !== undefined ? names[id] : "…"; }
    function shown(w, id) { return w.activities.length === 0 || w.activities.indexOf(id) !== -1; }
    function boardWindow(w) { return w && w.normalWindow && !w.skipTaskbar; }
    function windowsIn(id, out) {
        return Array.from(KWinComponents.Workspace.windows).filter(w => boardWindow(w) && shown(w, id) && (!out || (w.output && w.output.name === out)));
    }

    function rows() {
        const q = query.trim().toLowerCase();
        const ids = KWinComponents.Workspace.activities.filter(id => name(id).toLowerCase().indexOf(q) !== -1);
        const out = ids.map(id => ({ id: id, create: false }));
        if (q && !KWinComponents.Workspace.activities.some(id => name(id).trim().toLowerCase() === q))
            out.push({ id: "", create: true });
        return out;
    }

    function open(withWindow, retry) {
        if (swiping) { swipeFinish(false); swiping = false; stripIn = 0; swipeCommitted = false; }
        if (!retry) openCheck.tries = 0;
        openCheck.withWindow = !!withWindow;
        hoverDesk = null;
        refreshNames();
        refreshWallpapers();
        query = "";
        renaming = "";
        fresh = "";
        deleting = "";
        notice = "";
        growPending = "";
        undoStack = [];
        selected = KWinComponents.Workspace.currentActivity;
        // Desktops moved with normal KDE tools since the last switch.
        const cur = selected, pl = Object.assign({}, placement);
        for (const w of Array.from(KWinComponents.Workspace.windows)) {
            const k = String(w.internalId);
            if (pl[k] && pl[k][cur] && shown(w, cur)) pl[k] = Object.assign({}, pl[k], { [cur]: deskIds(w) });
        }
        placement = pl;
        const w = KWinComponents.Workspace.activeWindow;
        focusedWindow = null;
        deskNav = false;
        selDesk = KWinComponents.Workspace.currentDesktop;
        selectedWindow = withWindow && boardWindow(w) ? w : null;
        railIndex = Math.max(0, KWinComponents.Workspace.activities.indexOf(selected));
        const screen = KWinComponents.Workspace.activeScreen;
        boardScreen = screen ? screen.name : "";
        boardScreenGeo = screen ? screen.geometry : Qt.rect(0, 0, 0, 0);
        focusDesktop = KWinComponents.Workspace.currentDesktop;
        zoomOn = true;
        isOpen = true;
        gridVal = 0;
        visible = true;
        openCheck.restart();
        // Building the board takes a long first frame; start the zoom after it so it isn't eaten.
        gridVal = 0.002;        // non-zero opacity so the first render of everything happens before the zoom
        openKick.running = true;
    }
    // KWin silently drops a start while another full-screen effect runs (e.g. the desktop
    // switch animation), the keyboard is grabbed, or the QML isn't ready, yet keeps `visible`
    // true. If no view came up, reset and retry (~1 s); never close a board still building.
    property bool viewUp: false   // a view exists (set by the delegate)
    Timer {
        id: openCheck
        interval: 250             // a view builds in ~60 ms
        property bool withWindow
        property int tries: 0
        onTriggered: {
            if (effect.swiping) { if (!effect.viewUp) effect.swipeFail(); return; }
            if (!effect.isOpen || effect.viewUp) return;
            openKick.running = false;
            effect.isOpen = false;
            effect.visible = false;
            if (++tries <= 4) effect.open(withWindow, true);
        }
    }
    FrameAnimation {
        id: openKick
        onTriggered: { running = false; if (effect.isOpen) effect.animateTo(1); }
    }
    // Zooms back into the current desktop when the grid shows it, else fades.
    function close() {
        clickTimer.stop();
        cancelDrag();
        hoveredWindow = null;
        focusedWindow = null;
        isOpen = false;
        focusDesktop = KWinComponents.Workspace.currentDesktop;
        zoomOn = selected === KWinComponents.Workspace.currentActivity;
        animateTo(0);
    }

    // ActivityManager over D-Bus (the same calls `kde-projects` makes).
    Component { id: dbusCall; KWinComponents.DBusCall {} }
    function call(service, path, iface, method, args, done) {
        const c = dbusCall.createObject(effect, { service: service, path: path, dbusInterface: iface, method: method, arguments: args });
        c.finished.connect(r => { if (done) done(r); c.destroy(); });
        c.failed.connect(() => { say(method + " failed"); c.destroy(); });
        c.call();
    }
    function am(method, args, done) {
        call("org.kde.ActivityManager", "/ActivityManager/Activities", "org.kde.ActivityManager.Activities", method, args, done);
    }
    // Plasma scripting has no activity property on a desktop, so ask per activity (the same path copy-desktop.js uses).
    // shortcut: only a plain image wallpaper is used; slideshows, packages and the default one fall back to the live desktop.
    readonly property string wallpaperScript: "for (let s = 0; s < screenCount; s++) { const g = screenGeometry(s); print('@geo ' + s + ' ' + g.x + ' ' + g.y + '\\n'); } activities().forEach(a => desktopsForActivity(a).forEach(d => { d.currentConfigGroup = []; const s = d.screen < 0 ? Number(d.readConfig('lastScreen', -1)) : d.screen; if (s < 0 || d.wallpaperPlugin !== 'org.kde.image') return; d.currentConfigGroup = ['Wallpaper', 'org.kde.image', 'General']; print(a + ' ' + s + ' ' + d.readConfig('Image') + '\\n'); }));"
    function refreshWallpapers() {
        call("org.kde.plasmashell", "/PlasmaShell", "org.kde.PlasmaShell", "evaluateScript", [wallpaperScript], r => {
            const outs = {}, by = {};
            for (const l of String(r[0]).split("\n")) {
                const [a, n, ...rest] = l.split(" "), u = rest.join(" ");
                if (a === "@geo") {
                    const [gx, gy] = rest.map(Number), sc = Array.from(KWinComponents.Workspace.screens).find(o => o.geometry.x === gx && o.geometry.y === gy);
                    if (sc) outs[n] = sc.name;
                } else if (outs[n] && /^file:\/\/.*\.(jpe?g|png|webp|bmp)$/i.test(u)) {
                    (by[outs[n]] = by[outs[n]] || {})[a] = u;
                }
            }
            wallScreen = outs["0"] || "";
            wallpapersBy = by;
            wallpapers = by[wallScreen] || {};
        });
    }
    function refreshNames() {
        for (const id of KWinComponents.Workspace.activities)
            am("ActivityName", [id], r => { const n = Object.assign({}, names); n[id] = r[0]; names = n; });
    }

    function say(text) { notice = text; noticeTimer.restart(); }
    // A single click on the grid waits for a possible double click, then switches.
    Timer {
        id: clickTimer
        property var desk: null
        property var win: null
        interval: 250
        onTriggered: effect.switchTo(effect.selected, desk, win)
    }
    Timer { id: noticeTimer; interval: 6000; onTriggered: effect.notice = "" }

    // --- Project actions ---------------------------------------------------
    // Switch first, then close: the zoom lands on the desktop you picked.
    function switchTo(id, desktop, window) {
        fresh = "";
        if (pendingCopy[id]) {
            copier.from = pendingCopy[id]; copier.to = id; copier.tries = 0; copier.start();
            const pc = Object.assign({}, pendingCopy); delete pc[id]; pendingCopy = pc;
        }
        applyPlacement(id, true);   // those windows are hidden now: no flash
        const target = desktop || KWinComponents.Workspace.currentDesktop;
        if (id === KWinComponents.Workspace.currentActivity) landOn(target, window);
        else {
            // The activity switch is asynchronous: until it lands, a window shared with the
            // old project still has its old desktops and activating it would jump there.
            pendingGo = { id: id, desktop: target, window: window || null };
            pendingGoTimeout.restart();
            KWinComponents.Workspace.currentActivity = id;
        }
        close();
        focusDesktop = target;      // zoom into the picked desktop, even before KWin is there
        zoomOn = selected === id;
    }
    property var pendingGo: null
    function landOn(desktop, window) {
        KWinComponents.Workspace.currentDesktop = desktop;
        if (window) KWinComponents.Workspace.activeWindow = window;
        KWinComponents.Workspace.currentDesktop = desktop;   // activating may have moved it
    }
    Timer {
        id: pendingGoTimeout
        interval: 1000
        onTriggered: if (effect.pendingGo) { const g = effect.pendingGo; effect.pendingGo = null; effect.landOn(g.desktop, g.window); }
    }
    function create(label) {
        const n = label.trim();
        if (!n) return;
        const from = KWinComponents.Workspace.currentActivity;
        am("AddActivity", [n], r => {
            const id = r[0];
            const m = Object.assign({}, names); m[id] = n; names = m;
            switchTo(id);
            copier.from = from; copier.to = id; copier.tries = 0; copier.start();
        });
    }
    // "+" card: create "New project" without leaving the board; the rail grows it in, the
    // board slides to it and its name opens for typing (Enter names it and goes there).
    property string fresh: ""          // project just made with "+", until named or left
    property string growPending: ""    // its rail card still has to play the grow-in (once)
    property var pendingCopy: ({})     // project id → id to copy widgets + wallpaper from, on first visit
    signal pickRequested(string id)
    signal slideRequested(string id)   // every board plays the slide to this project
    function createQuick() {
        const taken = KWinComponents.Workspace.activities.map(a => name(a));
        let n = "New project", i = 2;
        while (taken.indexOf(n) !== -1) n = "New project " + i++;
        const from = KWinComponents.Workspace.currentActivity;
        am("AddActivity", [n], r => {
            const id = r[0];
            growPending = id;   // before `names`: that rebuilds the rail
            fresh = id;
            const m = Object.assign({}, names); m[id] = n; names = m;
            const pc = Object.assign({}, pendingCopy); pc[id] = from; pendingCopy = pc;
            freshPick.tries = 0;
            freshPick.start();
        });
    }
    // The activity list updates a moment after AddActivity answers.
    Timer {
        id: freshPick
        interval: 16
        property int tries: 0
        onTriggered: {
            if (!effect.isOpen || !effect.fresh) return;
            if (KWinComponents.Workspace.activities.indexOf(effect.fresh) === -1) { if (++tries < 60) start(); return; }
            effect.pickRequested(effect.fresh);
            effect.renaming = effect.fresh;
        }
    }
    function rename(id, label) {
        renaming = "";
        const n = label.trim();
        if (!n || n === name(id)) return;
        am("SetActivityName", [id, n], () => { const m = Object.assign({}, names); m[id] = n; names = m; });
    }
    function canDelete(id) {
        return id !== KWinComponents.Workspace.currentActivity && KWinComponents.Workspace.activities.length > 1;
    }
    function askDelete(id) {
        if (!canDelete(id)) {
            say(id === KWinComponents.Workspace.currentActivity ? "You're in this project: switch first to delete it" : "The last project can't be deleted");
            return;
        }
        const others = KWinComponents.Workspace.activities.filter(a => a !== id);
        deleteDest = others.indexOf(previousActivity) !== -1 && previousActivity !== id ? previousActivity
                   : (others.indexOf(KWinComponents.Workspace.currentActivity) !== -1 ? KWinComponents.Workspace.currentActivity : others[0]);
        deleting = id;
    }
    function confirmDelete() {
        const id = deleting;
        deleting = "";
        // Windows only in this project go to the chosen one (or close); windows
        // also in other projects just lose this one. Never zero projects.
        for (const w of Array.from(KWinComponents.Workspace.windows)) {
            if (!w.normalWindow || w.activities.indexOf(id) === -1) continue;
            const rest = w.activities.filter(a => a !== id);
            if (rest.length) w.activities = rest;
            else if (deleteDest === "close" && boardWindow(w)) w.closeWindow();
            else w.activities = [deleteDest === "close" ? KWinComponents.Workspace.currentActivity : deleteDest];
        }
        // shortcut: no undo for a delete (the activity is gone); the dialog is the guard.
        const label = name(id);
        am("RemoveActivity", [id], () => say("Deleted “" + label + "”"));
        undoStack = undoStack.filter(u => u.activities.indexOf(id) === -1);
        if (selected === id) selected = KWinComponents.Workspace.currentActivity;
        railIndex = Math.max(0, KWinComponents.Workspace.activities.indexOf(selected));
    }

    // New project: copy widgets + wallpaper once Plasma has put its desktop on
    // screen (1-2 s after the switch); copy-desktop.js prints "wait:" until then.
    Timer {
        id: copier
        property string from
        property string to
        property int tries: 0
        interval: 150
        onTriggered: {
            tries++;
            // Every occurrence: the script's header comment names the placeholders too.
            const js = effect.copyScript.split("@FROM@").join(from).split("@TO@").join(to);
            effect.call("org.kde.plasmashell", "/PlasmaShell", "org.kde.PlasmaShell", "evaluateScript", [js], r => {
                if (String(r[0]).indexOf("wait:") !== 0) return;
                if (tries < 40) copier.start();
                else console.warn("project board: desktop copy gave up: " + r[0]);
            });
        }
    }

    // --- Window actions (all undoable) ------------------------------------
    function deskIds(w) { return Array.from(w.desktops, d => d.id); }
    function desksIn(w, p) {
        if (!shown(w, p)) return [];
        const m = placement[String(w.internalId)], ids = m && m[p] ? m[p] : deskIds(w);
        return ids.length ? ids : Array.from(KWinComponents.Workspace.desktops, d => d.id);
    }
    function projectsOf(w) { return Array.from(w.activities.length ? w.activities : KWinComponents.Workspace.activities); }
    function mapOf(w) { const m = {}; for (const p of projectsOf(w)) m[p] = desksIn(w, p); return m; }
    function linked(w) { const ps = projectsOf(w); return ps.length > 1 || ps.some(p => desksIn(w, p).length > 1); }
    // True while a window is hovered and it is not on desktop `did` of project p.
    function lacks(p, did) { return lit !== null && desksIn(lit, p).indexOf(did) === -1; }
    function applyPlacement(id, onlyHidden) {
        for (const w of Array.from(KWinComponents.Workspace.windows)) {
            const ids = (placement[String(w.internalId)] || {})[id];
            if (ids && !(onlyHidden && shown(w, KWinComponents.Workspace.currentActivity)))
                setDesks(w, ids);
        }
    }
    // Every desktop = KWin's "all desktops" flag, not a list of all: kwin-carry holds and
    // restores listed windows on each switch, and a racing restore left them behind.
    function setDesks(w, ids) {
        const all = Array.from(KWinComponents.Workspace.desktops);
        if (!ids.length || all.every(d => ids.indexOf(d.id) !== -1)) w.onAllDesktops = true;
        else w.desktops = all.filter(d => ids.indexOf(d.id) !== -1);
    }
    // map: { activity: [desktop ids] }. An entry only exists while the desktops differ.
    function setPlacement(w, map) {
        const acts = Object.keys(map), key = String(w.internalId), p = Object.assign({}, placement);
        const ids = map[KWinComponents.Workspace.currentActivity] || map[acts[0]];
        const same = acts.every(a => map[a].slice().sort().join() === map[acts[0]].slice().sort().join());
        w.activities = acts;
        setDesks(w, ids);
        if (same) delete p[key]; else p[key] = map;
        placement = p;
    }
    function setActivities(w, list, text) {
        remember(w);
        const old = placement[String(w.internalId)] || {}, cur = deskIds(w), m = {};
        for (const a of list.length ? list : KWinComponents.Workspace.activities) m[a] = old[a] || cur;   // new projects get its current desktops
        setPlacement(w, m);
        say(text);
    }
    function remember(w) {
        const m = placement[String(w.internalId)];
        undoStack = undoStack.concat([{ window: w, activities: Array.from(w.activities), desktops: Array.from(w.desktops), placement: m ? Object.assign({}, m) : null }]);
    }
    // Middle click: drop this desktop, else this project, else close.
    function removeHere(w, p, desk) {
        hoveredWindow = null;
        focusedWindow = null;
        const ds = desksIn(w, p), m = mapOf(w);
        if (ds.length > 1) {
            remember(w);
            m[p] = ds.filter(x => x !== desk.id);
            setPlacement(w, m);
            say(w.caption + " removed from " + desk.name + " in " + name(p));
        } else if (Object.keys(m).length > 1) {
            remember(w);
            delete m[p];
            setPlacement(w, m);
            say(w.caption + " removed from " + name(p) + " · still in " + Object.keys(m).map(name).join(", "));
        } else closeWin(w);
    }
    // No undo: a closed window can't come back (undo() reports it as closed).
    function closeWin(w) {
        hoveredWindow = null;
        focusedWindow = null;
        const label = w.caption;
        w.closeWindow();
        say("Closed " + label);
    }
    // Double click: every desktop of this project; again: back to where it was.
    function toggleAllDesktops(w, p, desk) {
        hoveredWindow = null;
        remember(w);
        const all = Array.from(KWinComponents.Workspace.desktops, d => d.id), ds = desksIn(w, p), m = mapOf(w), key = String(w.internalId);
        if (ds.length === all.length) {
            const back = all.indexOf(wasOn[key]) !== -1 ? wasOn[key] : desk.id;
            m[p] = [back];
            say(w.caption + " back on one desktop in " + name(p));
        } else {
            wasOn[key] = ds.length === 1 ? ds[0] : desk.id;
            m[p] = all;
            say(w.caption + " now on all desktops in " + name(p));
        }
        setPlacement(w, m);
    }
    function projectList(w) {
        return w.activities.length === 0 ? "every project" : w.activities.map(name).join(", ");
    }
    function undo() {
        if (!undoStack.length) { say("Nothing to undo"); return; }
        const last = undoStack[undoStack.length - 1];
        undoStack = undoStack.slice(0, -1);
        if (Array.from(KWinComponents.Workspace.windows).indexOf(last.window) === -1) { say("That window is closed"); return; }
        last.window.activities = last.activities;
        last.window.desktops = last.desktops;   // empty = all desktops
        const p = Object.assign({}, placement), key = String(last.window.internalId);
        if (last.placement) p[key] = Object.assign({}, last.placement); else delete p[key];
        placement = p;
        say("Undone · " + last.window.caption + " back in " + projectList(last.window));
    }

    // --- Drag --------------------------------------------------------------
    // The gesture itself (hit-testing, ghost, landing) lives in the board; see root.drag*.
    function cancelDrag() {
        dragWindow = null;
        dragCtrl = false;
        hotP = "";
        hotD = "";
        springP = "";
    }

    // On a switch: save desktops moved with normal KDE tools, show the new project's,
    // drop closed windows. Never writes `activities` here (would re-trigger the switch).
    function syncPlacement(id) {
        const live = {}, p = {};
        for (const w of Array.from(KWinComponents.Workspace.windows)) live[String(w.internalId)] = w;
        for (const k in placement) {
            const w = live[k];
            if (!w) continue;
            if (placement[k][lastActivity] && shown(w, lastActivity)) placement[k][lastActivity] = deskIds(w);
            p[k] = placement[k];
        }
        placement = p;
        applyPlacement(id, false);
    }

    Connections {
        target: KWinComponents.Workspace
        function onCurrentActivityChanged(id) {
            effect.previousActivity = effect.lastActivity;
            effect.syncPlacement(id);
            effect.lastActivity = id;
            if (effect.pendingGo && effect.pendingGo.id === id) {
                const g = effect.pendingGo;
                effect.pendingGo = null;
                pendingGoTimeout.stop();
                effect.landOn(g.desktop, g.window);
            }
            if (effect.swipeAwait) swipeKick.running = true;
        }
        function onActivitiesChanged() { effect.refreshNames(); }
    }

    KWinComponents.ShortcutHandler {
        name: "Project Board"
        text: "Project board: switch, create, organize projects"
        sequence: "Meta+Space"
        onActivated: { if (!effect.isOpen) effect.open(false); else if (effect.viewUp) effect.close(); }
    }
    // Touchpad. A 4-finger tap toggles the board: libinput drops taps over 3 fingers, so
    // board-tap.py (default.nix) reads the touchpad and invokes this action.
    // 4 fingers up/down switch project (on the desktop) or step the board's projects;
    // 3 fingers up/down step the board's projects. One step per swipe (natural scrolling:
    // up = next), acting mid-swipe: KWin only fires `activated` after a long stroke.
    KWinComponents.ShortcutHandler {
        name: "Project Board Tap"
        text: "Project board toggle for the 4-finger tap (no key)"
        onActivated: { if (!effect.isOpen) effect.open(false); else if (effect.viewUp) effect.tapClose(); }
    }
    signal stepRequested(int d)
    // Zooms into the desktop under the pointer (in the shown project), else back where we were.
    function tapClose() {
        if (!effect.isOpen) return;
        if (effect.hoverDesk) { effect.switchTo(effect.selected, effect.hoverDesk); return; }
        effect.selected = KWinComponents.Workspace.currentActivity;
        effect.close();
    }
    function swipeStep(d) { if (effect.isOpen && !effect.dragWindow && !effect.deleting) effect.stepRequested(d); }
    // On the desktop: the next/previous project in the rail order, stopping at the ends.
    function swipeProject(d) {
        if (effect.isOpen) { swipeStep(d); return; }
        const acts = KWinComponents.Workspace.activities, i = acts.indexOf(KWinComponents.Workspace.currentActivity) + d;
        if (i < 0 || i >= acts.length) return;
        applyPlacement(acts[i], true);   // those windows are hidden now: no flash
        // Land on the same desktop slot: restored once the (asynchronous) switch is done.
        pendingGo = { id: acts[i], desktop: KWinComponents.Workspace.currentDesktop, window: null };
        pendingGoTimeout.restart();
        KWinComponents.Workspace.currentActivity = acts[i];
    }

    // --- Project swipe mode (4 fingers, board closed) ------------------------
    // While the fingers move, this same effect shows a light full-screen view (no board): the old desktop
    // recedes, the target project's same desktop slot slides over it, a strip of projects sits at the left edge.
    // Windows of the two desktops are thumbnails at their real geometry; docks/panels are drawn once, static, on top.
    property bool swiping: false
    property int swipeDir: 0
    property string swipeFrom: ""
    property string swipeTo: ""           // "" at the first/last project
    property string swipeHi: ""           // project lit in the strip
    property real swipeT: 0
    property real swipeRaw: 0
    property real swipeBump: 0
    property real stripIn: 0
    property int swipeGoing: -1           // animation target (1 commit, 0 cancel), -1 none
    property bool swipeHeld: false        // fingers down
    property bool swipeDead: false        // KWin refused to start the view: fall back to the instant switch
    property bool swipeCommitted: false
    property bool swipeAwait: false       // activity switch requested, not landed yet
    property var swipeOldWins: []
    property var swipeNewWins: []
    property var swipeDocks: []
    readonly property bool swipeReduced: Kirigami.Units.longDuration === 0
    readonly property var swipeEase: [0.16, 1, 0.3, 1, 1, 1]   // cubic-bezier(.16, 1, .3, 1)

    function layerWins(act, desk) {
        return stackedWindows().filter(w => (w.normalWindow || w.dialog) && !w.skipTaskbar && !w.minimized && desksIn(w, act).indexOf(desk.id) !== -1);
    }
    function stackedWindows() {
        const st = KWinComponents.Workspace.stackingOrder;
        return Array.from(st && st.length ? st : KWinComponents.Workspace.windows);
    }
    function swipeMove(d, p) {
        if (isOpen) return;
        swipeRaw = Math.max(0, Math.min(1, p * 1.6));
        if (!swipeHeld) { swipeHeld = true; swipeDead = false; swipeBegin(d); }
        if (swiping && swipeTo !== "" && swipeGoing < 0) swipeT = swipeRaw;
    }
    function swipeBegin(d) {
        if (swiping) swipeFinish(false);   // a new swipe finishes the previous one
        const acts = KWinComponents.Workspace.activities, base = pendingGo ? pendingGo.id : KWinComponents.Workspace.currentActivity;
        const i = acts.indexOf(base) + d, desk = KWinComponents.Workspace.currentDesktop;
        swipeDir = d;
        swipeFrom = base;
        swipeTo = i >= 0 && i < acts.length ? acts[i] : "";
        swipeHi = swipeTo || base;
        swipeT = 0;
        swipeBump = 0;
        swipeGoing = -1;
        swipeCommitted = false;
        swipeOldWins = layerWins(base, desk);
        swipeNewWins = swipeTo ? layerWins(swipeTo, desk) : [];
        swipeDocks = stackedWindows().filter(w => w.dock);
        swiping = true;
        if (!visible) { viewUp = false; visible = true; openCheck.restart(); }
        swipeStrip(1);
        if (!swipeTo && !swipeReduced) bumpAnim.restart();
    }
    function swipeStrip(to) {
        stripAnim.stop();
        stripAnim.to = to;
        stripAnim.duration = swipeReduced ? 120 : 400;
        stripAnim.start();
    }
    function swipeRelease() {
        if (!swipeHeld) return;
        swipeHeld = false;
        if (swipeDead) { if (swipeT >= 0.15 || swipeRaw >= 0.15) swipeProject(swipeDir); return; }
        if (!swiping) return;
        if (!swipeTo) { swipeLinger(1100); return; }
        swipeGoing = swipeT >= 0.15 ? 1 : 0;
        swipeAnim.stop();
        swipeAnim.from = swipeT;
        swipeAnim.to = swipeGoing;
        swipeAnim.duration = swipeReduced ? 120 : Math.max(1, 420 * Math.abs(swipeGoing - swipeT));
        swipeAnim.start();
    }
    function swipeDone() {
        if (swipeGoing === 1) swipeCommit();   // the strip leaves ~1.1 s after landing (swipeLanded)
        else swipeLinger(0);
    }
    function swipeCommit() {
        if (swipeCommitted) return;
        swipeCommitted = true;
        swipeAwait = swiping;
        applyPlacement(swipeTo, true);   // those windows are hidden now: no flash
        // Same desktop slot, restored once the (asynchronous) switch is done.
        pendingGo = { id: swipeTo, desktop: KWinComponents.Workspace.currentDesktop, window: null };
        pendingGoTimeout.restart();
        if (swipeAwait) swipeAwaitTimeout.restart();
        KWinComponents.Workspace.currentActivity = swipeTo;
    }
    function swipeLanded() {
        swipeAwait = false;
        swipeAwaitTimeout.stop();
        swipeLinger(1100);
    }
    // The strip slides out after ms, then the effect hides.
    function swipeLinger(ms) { stripTimer.interval = Math.max(1, ms); stripTimer.restart(); }
    // Immediately: stop everything, commit a swipe that was on its way to a switch, and hide (or keep the view for the next swipe).
    function swipeFinish(hide) {
        swipeAnim.stop(); bumpAnim.stop(); stripAnim.stop(); stripTimer.stop(); swipeAwaitTimeout.stop(); swipeKick.running = false;
        if (swiping && swipeTo && swipeGoing === 1) swipeCommit();
        swipeAwait = false;
        swipeAwaitTimeout.stop();
        swipeT = 0; swipeBump = 0; swipeGoing = -1; swipeOldWins = []; swipeNewWins = []; swipeDocks = [];
        if (hide) { swiping = false; stripIn = 0; swipeCommitted = false; if (!isOpen) { visible = false; viewUp = false; } }
    }
    function swipeFail() { if (swipeHeld) swipeDead = true; swipeFinish(true); }
    NumberAnimation {
        id: swipeAnim
        target: effect
        property: "swipeT"
        easing.type: Easing.BezierSpline
        easing.bezierCurve: effect.swipeEase
        onFinished: effect.swipeDone()
    }
    NumberAnimation {
        id: stripAnim
        target: effect
        property: "stripIn"
        easing.type: Easing.BezierSpline
        easing.bezierCurve: effect.swipeEase
        onFinished: if (effect.stripIn <= 0.001 && effect.swiping) effect.swipeFinish(true)
    }
    Timer {
        id: stripTimer
        onTriggered: effect.swipeStrip(0)
    }
    SequentialAnimation {   // first/last project: the desktop gives a little and comes back
        id: bumpAnim
        NumberAnimation { target: effect; property: "swipeBump"; to: -effect.swipeDir * 0.025; duration: 120; easing.type: Easing.OutCubic }
        NumberAnimation { target: effect; property: "swipeBump"; to: 0; duration: 200; easing.type: Easing.OutBack; easing.overshoot: 3 }
    }
    // The switch did not land in time: show the real desktop anyway.
    Timer { id: swipeAwaitTimeout; interval: 1000; onTriggered: effect.swipeLanded() }
    // Landed: wait one frame so the real desktop is already drawn underneath.
    FrameAnimation { id: swipeKick; onTriggered: { running = false; if (effect.swipeAwait) effect.swipeLanded(); } }

    component Swipe: KWinComponents.SwipeGestureHandler {
        id: sw
        property int fired: 0              // thresholds passed in this swipe
        property var thresholds: [0.15]    // progress points that act once each
        signal act()
        signal moved(real p)               // every progress update
        signal released()                  // fingers up: activated or cancelled
        deviceType: KWinComponents.SwipeGestureHandler.Device.Touchpad
        onProgressChanged: { moved(progress); while (fired < thresholds.length && progress >= thresholds[fired]) { fired++; act(); } }
        onActivated: { if (fired === 0) act(); fired = 0; released(); }
        onCancelled: { fired = 0; released(); }
    }
    // 4 fingers on the desktop follow the fingers (swipe mode); with the board open they step its projects.
    component ProjectSwipe: Swipe {
        required property int d
        onAct: if (effect.isOpen) effect.swipeStep(d)
        onMoved: p => effect.swipeMove(d, p)
        onReleased: effect.swipeRelease()
    }
    ProjectSwipe { direction: KWinComponents.SwipeGestureHandler.Direction.Up; fingerCount: 4; d: 1 }
    ProjectSwipe { direction: KWinComponents.SwipeGestureHandler.Direction.Down; fingerCount: 4; d: -1 }
    Swipe { direction: KWinComponents.SwipeGestureHandler.Direction.Up; fingerCount: 3; onAct: effect.swipeStep(1) }
    Swipe { direction: KWinComponents.SwipeGestureHandler.Direction.Down; fingerCount: 3; onAct: effect.swipeStep(-1) }
    KWinComponents.ShortcutHandler {
        name: "Project Board Window"
        text: "Project board with the focused window selected"
        sequence: "Meta+Shift+Space"
        onActivated: { if (!effect.isOpen) effect.open(true); else if (effect.viewUp) effect.close(); }
    }

    delegate: FocusScope {
        id: view
        focus: true
        Component.onCompleted: effect.viewUp = true
        readonly property bool primary: KWinComponents.SceneView.screen.name === effect.boardScreen   // keyboard focus only
        readonly property var wps: effect.wpsFor(KWinComponents.SceneView.screen.name)
        readonly property var wallSrcs: boardL.item ? boardL.item.wallSrcs : ({})
        Kirigami.Theme.colorSet: Kirigami.Theme.View
        Kirigami.Theme.inherit: false

        Item {
            anchors.fill: parent
            visible: !effect.swiping
            opacity: effect.gridVal
            readonly property bool wp: view.wps[KWinComponents.Workspace.currentActivity] !== undefined
            ShaderEffect { anchors.fill: parent; visible: parent.wp; property variant source: view.wallSrcs[KWinComponents.Workspace.currentActivity] || null }
            Loader {
                id: backdropL
                active: !parent.wp && !effect.swiping
                anchors.fill: parent
                visible: false
                sourceComponent: KWinComponents.DesktopBackground {
                    id: backdropSrc
                    activity: KWinComponents.Workspace.currentActivity
                    desktop: KWinComponents.Workspace.currentDesktop
                    outputName: KWinComponents.SceneView.screen.name
                }
            }
            MultiEffect {
                id: backdropBlur
                source: backdropL.item
                anchors.fill: parent
                visible: !parent.wp && effect.gridVal > 0.04   // the blur is the priciest part of the first frame; it is invisible at ~0 opacity
                blurEnabled: true
                blur: 0.7
                blurMax: 48
                scale: 1.04
            }
            Rectangle { anchors.fill: parent; color: Qt.rgba(0, 0, 0, 0.55) }
        }
        // A click outside the panels closes the board.
        MouseArea {
            anchors.fill: parent
            enabled: effect.isOpen
            onClicked: effect.close()
        }
        Loader {
            id: boardL
            anchors.fill: parent
            active: !effect.swiping
            focus: view.primary
            sourceComponent: board
        }
        Loader {
            anchors.fill: parent
            active: effect.swiping
            sourceComponent: swipeView
        }
        // Esc or any click ends swipe mode at once.
        MouseArea { anchors.fill: parent; enabled: effect.swiping; onPressed: effect.swipeFinish(true) }
        Keys.onEscapePressed: if (effect.swiping) effect.swipeFinish(true)
    }


    // One desktop of one project: its live desktop (widgets included) and its windows at their real geometry.
    component DeskLayer: Item {
        id: dl
        required property string act
        required property var wins
        required property rect sg
        required property string out
        clip: true
        KWinComponents.DesktopBackground {
            anchors.fill: parent
            activity: dl.act
            desktop: KWinComponents.Workspace.currentDesktop
            outputName: dl.out
        }
        Repeater {
            model: dl.wins.filter(w => w.output && w.output.name === dl.out)
            delegate: KWinComponents.WindowThumbnail {
                required property var modelData
                client: modelData
                x: modelData.frameGeometry.x - dl.sg.x
                y: modelData.frameGeometry.y - dl.sg.y
                width: modelData.frameGeometry.width
                height: modelData.frameGeometry.height
            }
        }
    }

    Component {
        id: swipeView

        Item {
            id: sv
            readonly property var scr: KWinComponents.SceneView.screen
            readonly property rect sg: scr.geometry
            readonly property real t: effect.swipeT
            readonly property int d: effect.swipeDir
            readonly property bool rm: effect.swipeReduced
            readonly property int slot: Array.from(KWinComponents.Workspace.desktops).indexOf(KWinComponents.Workspace.currentDesktop)

            Rectangle { anchors.fill: parent; color: "black" }
            // Old desktop: recedes and dims.
            DeskLayer {
                id: oldL
                width: parent.width
                height: parent.height
                act: effect.swipeFrom
                wins: effect.swipeOldWins
                sg: sv.sg
                out: sv.scr.name
                visible: sv.rm || sv.t < 1
                scale: sv.rm ? 1 : 1 - 0.05 * sv.t
                y: sv.rm ? 0 : (-sv.d * 0.02 * sv.t + effect.swipeBump) * height
                Rectangle { anchors.fill: parent; color: "black"; opacity: sv.rm ? 0 : 0.5 * sv.t }
            }
            // New desktop (same slot) slides over it, with a soft shadow on its leading edge.
            Kirigami.ShadowedRectangle {
                visible: !sv.rm && newL.active && sv.t > 0 && sv.t < 1
                width: parent.width
                height: parent.height
                y: newL.y
                color: "black"
                shadow.size: 80
                shadow.yOffset: -sv.d * 30
                shadow.color: Qt.rgba(0, 0, 0, 0.6)
            }
            Loader {
                id: newL
                active: effect.swipeTo !== ""
                width: parent.width
                height: parent.height
                visible: sv.t > 0
                opacity: sv.rm ? sv.t : 1
                y: sv.rm ? 0 : sv.d * (1 - sv.t) * height
                sourceComponent: DeskLayer {
                    act: effect.swipeTo
                    wins: effect.swipeNewWins
                    sg: sv.sg
                    out: sv.scr.name
                }
            }
            // Docks and panels stay put, drawn once on top.
            Repeater {
                model: effect.swipeDocks.filter(w => w.output && w.output.name === sv.scr.name)
                delegate: KWinComponents.WindowThumbnail {
                    required property var modelData
                    client: modelData
                    x: modelData.frameGeometry.x - sv.sg.x
                    y: modelData.frameGeometry.y - sv.sg.y
                    width: modelData.frameGeometry.width
                    height: modelData.frameGeometry.height
                }
            }
            // Strip of projects, your slot lit in each.
            Item {
                id: strip
                anchors.left: parent.left
                anchors.leftMargin: parent.width * 0.014
                anchors.verticalCenter: parent.verticalCenter
                width: 96
                height: col.height
                opacity: effect.stripIn
                transform: Translate { x: sv.rm ? 0 : -(1 - effect.stripIn) * 1.3 * strip.width }
                Column {
                    id: col
                    spacing: 8
                    Repeater {
                        model: KWinComponents.Workspace.activities
                        delegate: Item {
                            id: th
                            required property string modelData
                            readonly property bool on: modelData === effect.swipeHi
                            readonly property color acc: effect.accent(modelData)
                            width: 96
                            height: 60
                            opacity: on ? 1 : 0.5
                            scale: on ? 1 : 0.92
                            Behavior on opacity { enabled: !sv.rm; NumberAnimation { duration: 250 } }
                            Behavior on scale { enabled: !sv.rm; NumberAnimation { duration: 350; easing.type: Easing.BezierSpline; easing.bezierCurve: effect.swipeEase } }
                            Kirigami.ShadowedRectangle {
                                anchors.fill: parent
                                radius: 7
                                color: "black"
                                opacity: th.on ? 1 : 0
                                shadow.size: 30
                                shadow.yOffset: 10
                                shadow.color: Qt.rgba(0, 0, 0, 0.5)
                            }
                            Rectangle {
                                anchors.fill: parent
                                anchors.margins: -2
                                radius: 9
                                color: "transparent"
                                border.width: 2
                                border.color: th.acc
                                visible: th.on
                            }
                            Item {
                                anchors.fill: parent
                                layer.enabled: true
                                layer.effect: MultiEffect { maskEnabled: true; maskSource: thMask }
                                Rectangle { anchors.fill: parent; color: Qt.darker(th.acc, 2.4) }
                                Image {
                                    anchors.fill: parent
                                    source: effect.wallpapers[th.modelData] || ""
                                    sourceSize: Qt.size(192, 120)
                                    fillMode: Image.PreserveAspectCrop
                                    asynchronous: true
                                    visible: source != ""
                                }
                                Grid {
                                    anchors.fill: parent
                                    anchors.margins: 3
                                    columns: 3
                                    spacing: 2
                                    Repeater {
                                        model: 9
                                        delegate: Rectangle {
                                            required property int index
                                            width: (parent.width - 4) / 3
                                            height: (parent.height - 4) / 3
                                            radius: 2
                                            color: index === sv.slot ? Qt.rgba(1, 1, 1, 0.4) : Qt.rgba(0, 0, 0, 0.25)
                                        }
                                    }
                                }
                                Text {
                                    x: 6
                                    y: parent.height - height - 4
                                    text: effect.name(th.modelData)
                                    color: "white"
                                    font.pixelSize: 10
                                    font.bold: true
                                    style: Text.Raised
                                    styleColor: "black"
                                }
                            }
                            Rectangle { id: thMask; visible: false; anchors.fill: parent; radius: 7; layer.enabled: true }
                        }
                    }
                }
            }
        }
    }

    Component {
        id: board

        FocusScope {
            id: root
            focus: true
            // Each monitor has its own board: this screen's geometry, windows and wallpaper.
            readonly property var scr: KWinComponents.SceneView.screen
            readonly property var screenGeo: scr.geometry
            readonly property bool primary: scr.name === effect.boardScreen
            readonly property var wps: effect.wpsFor(scr.name)
            property var wallSrcs: ({})   // activity id -> blurred wallpaper texture (a texture belongs to its own window)
            readonly property var projectRows: { effect.names; effect.query; KWinComponents.Workspace.activities; return effect.rows(); }
            readonly property real gap: Kirigami.Units.gridUnit
            // The first frame builds only the focus cell. One step per frame after it: the other cells'
            // window thumbnails (nearest the focus first, up to 4 steps a cell), then the rail's mini desktops.
            readonly property int nd: KWinComponents.Workspace.desktops.length
            readonly property int cellSteps: nd * 4
            property int stage: 0
            // One blurred texture per project, made from its wallpaper image (the live desktop with its widgets is far costlier
            // and the blur hides them anyway); every cell and rail mini of that project shows the same texture.
            Repeater {
                model: KWinComponents.Workspace.activities
                onItemAdded: (i, it) => { const m = Object.assign({}, root.wallSrcs); m[it.act] = it.master; root.wallSrcs = m; }
                delegate: Item {
                    id: wall
                    required property string modelData
                    readonly property string act: modelData
                    readonly property var master: wallTex
                    visible: false
                    width: 320
                    height: Math.round(width * root.screenGeo.height / Math.max(1, root.screenGeo.width))
                    Image {
                        id: wallImg
                        anchors.fill: parent
                        visible: false
                        source: root.wps[wall.act] || ""
                        sourceSize.width: 320
                        fillMode: Image.PreserveAspectCrop   // background-size: cover
                        asynchronous: true
                        cache: true
                        onStatusChanged: if (status === Image.Ready) { wallTex.live = true; wallSettle.restart(); }
                    }
                    MultiEffect { id: wallBlur; anchors.fill: parent; source: wallImg; blurEnabled: true; blur: 1.0; blurMax: 32 }
                    ShaderEffectSource { id: wallTex; sourceItem: wallBlur; live: true }
                    Timer { id: wallSettle; interval: 150; onTriggered: wallTex.live = false }   // static once the image has been drawn
                }
            }
            FrameAnimation { running: root.stage < root.cellSteps + root.nd * root.projectRows.length; onTriggered: root.stage++ }
            function cellRank(d) {
                const ds = Array.from(KWinComponents.Workspace.desktops), cols = Math.max(1, KWinComponents.Workspace.desktopGridWidth);
                const f = Math.max(0, ds.indexOf(effect.focusDesktop));
                const key = i => Math.max(Math.abs(Math.floor(i / cols) - Math.floor(f / cols)), Math.abs(i % cols - f % cols)) * 100 + i;
                const k = key(ds.indexOf(d));
                return ds.reduce((n, _, j) => n + (key(j) < k ? 1 : 0), 0);
            }

            // The focus desktop's cell, in grid coordinates (cells are laid out by
            // the grid, so x/y are untransformed).
            function focusRect() {
                for (let i = 0; i < grid.children.length; i++) {
                    const c = grid.children[i];
                    if (c.modelData === effect.focusDesktop && c.miniItem)
                        return Qt.rect(c.x + c.miniItem.x, c.y + c.miniItem.y, c.miniItem.width, c.miniItem.height);
                }
                return null;
            }
            // Scale + offset that put the focus cell over the real screen at
            // gridVal 0 and leave the grid in place at 1 (the cell's rect is
            // interpolated, so it travels in a straight line).
            readonly property var zoom: {
                const g = effect.geoVal;
                const r = effect.zoomOn && g < 1 ? focusRect() : null;
                if (!r || r.width <= 0 || r.height <= 0) return { sx: 1, sy: 1, tx: 0, ty: 0 };
                const o = gridHost.mapToItem(root, 0, 0);
                // Layout moves gridHost without a signal mapToItem would follow.
                gridHost.x; gridHost.y; gridHost.width; wrap.width; stage.x; stage.width;
                const vg = root.screenGeo;
                const tx = -o.x, ty = -o.y;
                const w = vg.width + (r.width - vg.width) * g;
                const x = tx + (r.x - tx) * g, y = ty + (r.y - ty) * g;
                const h = vg.height + (r.height - vg.height) * g;
                // Cells have the screen's aspect (see stage), so w / r.width == h / r.height.
                const sx = w / r.width, sy = h / r.height;
                return { sx: sx, sy: sy, tx: x - r.x * sx, ty: y - r.y * sy };
            }

            // The search field calls this first (a TextField would otherwise eat
            // Delete and Ctrl+Z); keys nothing focused takes come here directly.
            Keys.onPressed: event => root.handleKey(event)
            Keys.onReleased: event => {
                if (effect.dragWindow && event.key === Qt.Key_Control) { effect.dragCtrl = false; event.accepted = true; }
            }
            // ↑↓ (wraps) and the 3-finger swipe (stops at the ends): next/previous rail row.
            function stepProject(d, wrap = true) {
                const rowsNow = root.projectRows, n = rowsNow.length;
                effect.deskNav = false;
                if (!n) return;
                const i = effect.railIndex + (d > 0 ? 1 : -1);
                if (!wrap && (i < 0 || i >= n)) return;
                effect.railIndex = (i + n) % n;
                if (!rowsNow[effect.railIndex].create) root.pick(rowsNow[effect.railIndex].id);
            }
            Connections {
                target: effect
                function onStepRequested(d) { if (root.primary) root.stepProject(d, false); }
                function onSlideRequested(id) { root.slideTo(id); }
                function onPickRequested(id) {
                    if (!root.primary) return;
                    effect.query = "";
                    effect.railIndex = Math.max(0, root.projectRows.findIndex(r => r.id === id));
                    root.pick(id);
                }
            }
            function handleKey(event) {
                if (!effect.isOpen) { event.accepted = true; return; }
                const rowsNow = root.projectRows;
                if (effect.dragWindow) {
                    // Esc cancels; Ctrl pressed without moving the mouse still counts.
                    if (event.key === Qt.Key_Escape) root.dragCancel();
                    else if (event.key === Qt.Key_Control) root.ctrlOn();
                    event.accepted = true;
                } else if (event.key === Qt.Key_Escape) {
                    clickTimer.stop();
                    if (effect.deleting) effect.deleting = "";
                    else if (effect.renaming) effect.renaming = "";
                    else if (effect.focusedWindow) effect.focusedWindow = null;
                    else effect.close();
                    event.accepted = true;
                } else if (effect.deleting) {
                    deleteBox.handleKey(event);
                } else if (effect.renaming) {
                    return;
                } else if (event.key === Qt.Key_Z && (event.modifiers & Qt.ControlModifier)) {
                    effect.undo();
                    event.accepted = true;
                } else if (event.key === Qt.Key_Tab || event.key === Qt.Key_Backtab) {
                    root.cycle(event.key === Qt.Key_Backtab || (event.modifiers & Qt.ShiftModifier) ? -1 : 1);
                    event.accepted = true;
                } else if (effect.focusedWindow && root.focusKey(event)) {
                    event.accepted = true;
                } else if ((event.key === Qt.Key_Right || event.key === Qt.Key_Left) && !effect.query) {
                    const ds = Array.from(KWinComponents.Workspace.desktops), n = ds.length;
                    const i = Math.max(0, ds.indexOf(effect.selDesk));
                    effect.selDesk = ds[Math.max(0, Math.min(n - 1, i + (event.key === Qt.Key_Right ? 1 : -1)))];
                    effect.deskNav = true;
                    event.accepted = true;
                } else if (event.key === Qt.Key_Down || event.key === Qt.Key_Up) {
                    root.stepProject(event.key === Qt.Key_Down ? 1 : -1);
                    event.accepted = true;
                } else if (event.key === Qt.Key_Return || event.key === Qt.Key_Enter) {
                    const row = rowsNow[Math.min(effect.railIndex, rowsNow.length - 1)];
                    if (row) row.create ? effect.create(effect.query) : effect.switchTo(row.id, effect.deskNav && row.id === effect.selected ? effect.selDesk : null);
                    event.accepted = true;
                } else if (event.key === Qt.Key_F2) {
                    const row = rowsNow[effect.railIndex];
                    if (row && !row.create) effect.renaming = row.id;
                    event.accepted = true;
                } else if (event.key === Qt.Key_Delete && !effect.query) {
                    const row = rowsNow[effect.railIndex];
                    if (row && !row.create) effect.askDelete(row.id);
                    event.accepted = true;
                }
            }
            function gridWindows() {
                const out = [];
                for (const d of KWinComponents.Workspace.desktops) {
                    const c = cellOf(d.id), ws = [];
                    if (!c) continue;
                    for (let k = 0; k < c.tiles.count; k++) {
                        const t = c.tiles.itemAt(k);
                        if (t && t.visible && !out.some(o => o.w === t.window)) ws.push(t.window);
                    }
                    for (const w of ws) out.push({ w: w, d: d });
                }
                return out;
            }
            function cycle(dir) {
                const l = gridWindows(), n = l.length;
                if (!n) { effect.say("No windows in this project"); return; }
                const i = l.findIndex(o => o.w === effect.focusedWindow);
                const f = l[i < 0 ? (dir > 0 ? 0 : n - 1) : (i + dir + n) % n];
                effect.focusedWindow = f.w;
                effect.focusDesk = f.d;
                effect.selDesk = f.d;
            }
            // Keys with a focused window; false = not one of them.
            function focusKey(event) {
                const w = effect.focusedWindow, p = effect.selected, k = event.key, typing = effect.query !== "";   // search field owns 0-9 and Delete
                const ds = Array.from(KWinComponents.Workspace.desktops), here = effect.desksIn(w, p);
                const d = here.indexOf(effect.focusDesk && effect.focusDesk.id) !== -1 ? effect.focusDesk : ds.find(x => x.id === here[0]);
                if (k === Qt.Key_Return || k === Qt.Key_Enter) effect.switchTo(p, d, w);
                else if (k >= Qt.Key_1 && k <= Qt.Key_9 && !typing) {
                    const to = ds[k - Qt.Key_1];
                    if (!to) return true;
                    effect.focusDesk = to;
                    effect.selDesk = to;
                    if (here.length !== 1 || here[0] !== to.id) {
                        const m = effect.mapOf(w);
                        effect.remember(w);
                        m[p] = [to.id];
                        effect.setPlacement(w, m);
                        effect.say("Moved " + w.caption + " to desktop " + (k - Qt.Key_0));
                    }
                } else if (k === Qt.Key_0 && !typing) effect.toggleAllDesktops(w, p, d);
                else if (k === Qt.Key_Delete && !typing) effect.removeHere(w, p, d);
                else if (k === Qt.Key_W && (event.modifiers & Qt.ControlModifier)) effect.closeWin(w);
                else return false;
                return true;
            }

            // --- Project switch: slide ----------------------------------------
            // The outgoing grid and header are frozen into snapshots (taken a frame before `selected` changes) that
            // slide out while the live ones, already bound to the new project, slide in.
            property string pendId: ""
            property int slideDir: 1
            property real gridIn: 1
            readonly property bool sliding: slideAnim.running
            function cutSlide() { kick.running = false; pendId = ""; if (slideAnim.running) slideAnim.complete(); }
            function pick(id) {
                if (effect.zooming || !effect.isOpen) { cutSlide(); effect.selected = id; return; }
                effect.slideRequested(id);
            }
            property string slideFrom: ""
            property string grownFor: ""
            function slideTo(id) {
                if (id === effect.selected && pendId === "") return;
                slideFrom = effect.selected;
                if (slideAnim.running) slideAnim.complete();
                pendId = id;
                headSnap.cw = head.width; headSnap.ch = head.height;
                gridSnap.scheduleUpdate();
                headSnap.scheduleUpdate();
                kick.ticks = 0;
                kick.running = true;
            }
            FrameAnimation {
                id: kick
                property int ticks: 0
                // Two ticks: the snapshot must be rendered once before the project changes.
                onTriggered: {
                    if (++ticks < 2) return;
                    running = false;
                    const id = root.pendId;
                    root.pendId = "";
                    const rows = root.projectRows, a = rows.findIndex(r => r.id === root.slideFrom), b = rows.findIndex(r => r.id === id);
                    if (!effect.isOpen || effect.zooming || id === root.slideFrom) return;
                    root.slideDir = b < a ? -1 : 1;
                    effect.selected = id;
                    slideAnim.restart();
                }
            }
            ParallelAnimation {
                id: slideAnim
                readonly property var ez: [0.16, 1, 0.3, 1, 1, 1]   // cubic-bezier(.16, 1, .3, 1)
                readonly property real gd: root.reduced ? 0 : stage.height * 0.22 * root.slideDir
                readonly property real hd: root.reduced ? 0 : 14 * root.slideDir
                NumberAnimation { target: gridTr; property: "y"; from: slideAnim.gd; to: 0; duration: root.reduced ? 120 : 160; easing.type: Easing.BezierSpline; easing.bezierCurve: slideAnim.ez }
                NumberAnimation { target: root; property: "gridIn"; from: 0; to: 1; duration: root.reduced ? 120 : 160; easing.type: Easing.BezierSpline; easing.bezierCurve: slideAnim.ez }
                NumberAnimation { target: gridOldTr; property: "y"; from: 0; to: -slideAnim.gd; duration: root.reduced ? 120 : 120; easing.type: Easing.BezierSpline; easing.bezierCurve: slideAnim.ez }
                NumberAnimation { target: gridSnap; property: "opacity"; from: 1; to: 0.001; duration: root.reduced ? 120 : 120; easing.type: Easing.BezierSpline; easing.bezierCurve: slideAnim.ez }
                NumberAnimation { target: headTr; property: "y"; from: slideAnim.hd; to: 0; duration: root.reduced ? 120 : 150; easing.type: Easing.BezierSpline; easing.bezierCurve: slideAnim.ez }
                NumberAnimation { target: head; property: "opacity"; from: 0; to: 1; duration: root.reduced ? 120 : 150; easing.type: Easing.BezierSpline; easing.bezierCurve: slideAnim.ez }
                NumberAnimation { target: headOldTr; property: "y"; from: 0; to: -slideAnim.hd; duration: root.reduced ? 120 : 100; easing.type: Easing.BezierSpline; easing.bezierCurve: slideAnim.ez }
                NumberAnimation { target: headSnap; property: "opacity"; from: 1; to: 0.001; duration: root.reduced ? 120 : 100; easing.type: Easing.BezierSpline; easing.bezierCurve: slideAnim.ez }
                onRunningChanged: if (!running) threads.requestPaint()
            }

            // --- Drag with the Magnet feel -------------------------------------
            readonly property bool reduced: Kirigami.Units.longDuration === 0
            property bool ghostOn: false
            property var ghostWindow: null
            property real ghostW: 0
            property real ghostH: 0
            property real gx: 0
            property real gy: 0
            property real gs: 1
            property real gr: 0
            property real gop: 1
            property real gvx: 0
            property real px: 0              // pointer
            property real py: 0
            property real offX: 0            // grab offset, easing out over 180 ms
            property real offY: 0
            property real gt0: 0
            property Item landTile: null     // tile hidden until the ghost has landed on it

            function esc(t) { return String(t).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;"); }
            function dnum(id) { return Array.from(KWinComponents.Workspace.desktops, d => d.id).indexOf(id) + 1; }
            function ordered(ids) { return ids.slice().sort((a, b) => dnum(a) - dnum(b)); }
            function deskList(ids) {
                const n = KWinComponents.Workspace.desktops.length;
                return ids.length === n ? "all desktops" : (ids.length > 1 ? "desktops " : "desktop ") + ordered(ids).map(dnum).join(", ");
            }
            // What a release would do right now.
            readonly property string dragTip: {
                const e = effect;
                if (!e.dragWindow) return "";
                const c = e.dragCtrl, home = e.selected === e.dragFrom, hp = e.hotP, hd = e.hotD;
                const B = t => "<b>" + root.esc(t) + "</b>", here = B(e.name(e.selected));
                const names = Object.keys(e.dragMap0).map(p => root.esc(e.name(p))).join(", ");
                if (hp) {
                    const open = hp !== e.selected ? " · hold to open it and pick " + (c ? "desktops" : "a desktop") : "";
                    return c ? "Ctrl release: also in " + B(e.name(hp)) + " · desktops unchanged" + open
                             : "Release <b>moves</b> it to " + B(e.name(hp)) + " only" + open;
                }
                if (hd) {
                    const d = "<b>desktop " + root.dnum(hd) + "</b>";
                    if (c) return home ? "Ctrl release: on <b>" + root.deskList(e.dragDs) + "</b> · sweep back to remove"
                                       : "Ctrl release: also in " + here + " on " + d + " · stays where it is in " + names;
                    return home ? "Release <b>moves</b> it to " + d + " only · hold Ctrl to add instead"
                                : "Release: in " + here + " only · on " + d + " only · hold Ctrl to add instead";
                }
                return "Drop on a desktop, or on a project · hold a project to open it · Ctrl adds instead of moving";
            }

            function dragStart(tile, p) {
                const w = tile.window;
                clickTimer.stop();
                flight.stop();
                effect.hoveredWindow = null;
                effect.focusedWindow = null;
                const m = effect.mapOf(w), c = tile.mapToItem(root, tile.width / 2, tile.height / 2);
                effect.dragFrom = effect.selected;
                effect.dragMap0 = m;
                effect.dragDs = (m[effect.selected] || []).slice();
                effect.dragCtrl = false;
                effect.hotP = "";
                effect.hotD = "";
                effect.springP = "";
                effect.dragWindow = w;
                ghostWindow = w;
                ghostW = tile.width;
                ghostH = tile.height;
                landTile = null;
                px = p.x; py = p.y;
                gx = c.x; gy = c.y; gs = 1; gr = 0; gvx = 0; gop = 1;
                offX = c.x - p.x; offY = c.y - p.y;
                gt0 = Date.now();
                ghostOn = true;
            }
            function ctrlOn() {
                if (effect.dragCtrl) return;
                effect.dragCtrl = true;
                if (effect.hotD && effect.selected === effect.dragFrom && effect.dragDs.indexOf(effect.hotD) === -1)
                    effect.dragDs = effect.dragDs.concat([effect.hotD]);
            }
            function spring(pid) {
                springTimer.stop();
                effect.springP = "";
                if (pid && pid !== effect.selected) { effect.springP = pid; springTimer.restart(); }
            }
            Timer {
                id: springTimer
                interval: 450
                onTriggered: {
                    const pid = effect.springP;
                    effect.springP = "";
                    if (!effect.dragWindow || !pid) return;
                    root.pick(pid);
                    effect.railIndex = Math.max(0, root.projectRows.findIndex(r => r.id === pid));
                }
            }
            function dragMove(p, ctrlHeld) {
                px = p.x; py = p.y;
                if (ctrlHeld) ctrlOn(); else effect.dragCtrl = false;
                let pid = "", dd = "";
                const r = rail.mapFromItem(root, p.x, p.y);
                if (r.x >= 0 && r.y >= 0 && r.x <= rail.width && r.y <= rail.height) {
                    const l = railList.mapFromItem(root, p.x, p.y);
                    const it = railList.itemAt(l.x + railList.contentX, l.y + railList.contentY);
                    if (it && !it.modelData.create) pid = it.pid;
                } else {
                    const g = grid.mapFromItem(root, p.x, p.y), c = grid.childAt(g.x, g.y + gridTr.y);   // final layout, not mid-slide
                    if (c && c.modelData) dd = c.modelData.id;
                }
                if (effect.dragCtrl && effect.selected === effect.dragFrom && dd && dd !== effect.hotD
                    && (effect.dragMap0[effect.dragFrom] || []).indexOf(dd) === -1) {
                    const i = effect.dragDs.indexOf(dd);
                    effect.dragDs = i === -1 ? effect.dragDs.concat([dd]) : effect.dragDs.filter(x => x !== dd);
                }
                if (pid !== effect.hotP) spring(pid);
                effect.hotP = pid;
                effect.hotD = dd;
            }
            function magnet() {
                if (effect.hotD) {
                    const c = cellOf(effect.hotD);
                    if (c) { const m = c.miniItem, q = m.mapToItem(root, m.width / 2, m.height / 2); return { x: q.x, y: q.y, w: m.width * 0.42 }; }
                } else if (effect.hotP) {
                    const r = railRow(effect.hotP);
                    if (r) { const q = r.card.mapToItem(root, r.card.width / 2, r.card.height / 2); return { x: q.x, y: q.y, w: r.card.width / 3.3 }; }
                }
                return null;
            }
            function gTick() {
                if (!effect.dragWindow) return;
                const rm = root.reduced;
                const k = Math.min(1, (Date.now() - gt0) / 180), e = 1 - Math.pow(1 - k, 3);
                let tx = px + offX * (1 - e), ty = py + offY * (1 - e), ts = 1;
                const m = rm ? null : magnet();
                if (m) {
                    tx += (m.x - tx) * 0.3;
                    ty += (m.y - ty) * 0.3;
                    ts = Math.max(0.2, Math.min(1, m.w / Math.max(1, ghostW)));
                }
                const ox = gx;
                if (rm) { gx = tx; gy = ty; } else { gx += (tx - gx) * 0.45; gy += (ty - gy) * 0.45; }
                gvx = gx - ox;
                gs += (ts - gs) * (rm ? 1 : 0.22);
                if (!rm) gr += (Math.max(-8, Math.min(8, gvx * 0.45)) - gr) * 0.2;
            }
            FrameAnimation { running: root.ghostOn && effect.dragWindow !== null; onTriggered: root.gTick() }

            // The window's tiles in the grid.
            function tilesOf(w) {
                const out = [];
                for (let i = 0; i < grid.children.length; i++) {
                    const c = grid.children[i];
                    if (!c.tiles) continue;
                    for (let k = 0; k < c.tiles.count; k++) {
                        const t = c.tiles.itemAt(k);
                        if (t && t.window === w && t.visible) out.push(t);
                    }
                }
                return out;
            }
            function land(w) { Qt.callLater(() => landNow(w)); }
            function landNow(w) {
                let tile = null, best = Infinity;
                for (const t of effect.shown(w, effect.selected) ? tilesOf(w) : []) {
                    const c = t.mapToItem(root, t.width / 2, t.height / 2), d = Math.hypot(c.x - gx, c.y - gy);
                    if (d < best) { best = d; tile = t; }
                }
                let target = tile;
                if (!tile) {
                    const m = effect.mapOf(w), pid = Object.keys(m)[0], row = pid ? railRow(pid) : null;
                    target = row && m[pid].length ? row.miniCell(m[pid][0]) : null;
                }
                if (!target) { ghostOn = false; return; }
                const c = target.mapToItem(root, target.width / 2, target.height / 2);
                landTile = tile;
                const rm = root.reduced;
                flight.ms = rm ? 120 : 300;
                fx.from = gx; fx.to = rm ? gx : c.x;
                fy.from = gy; fy.to = rm ? gy : c.y;
                fs.from = gs; fs.to = rm ? gs : target.width / Math.max(1, ghostW);
                fr.from = gr; fr.to = 0;
                fo.from = gop; fo.to = tile && !rm ? 1 : 0;
                flight.start();
            }
            ParallelAnimation {
                id: flight
                property int ms: 300
                NumberAnimation { id: fx; target: root; property: "gx"; duration: flight.ms; easing.type: Easing.OutExpo }
                NumberAnimation { id: fy; target: root; property: "gy"; duration: flight.ms; easing.type: Easing.OutExpo }
                NumberAnimation { id: fs; target: root; property: "gs"; duration: flight.ms; easing.type: Easing.OutExpo }
                NumberAnimation { id: fr; target: root; property: "gr"; duration: flight.ms; easing.type: Easing.OutExpo }
                NumberAnimation { id: fo; target: root; property: "gop"; duration: flight.ms; easing.type: Easing.OutExpo }
                onFinished: { root.ghostOn = false; root.landTile = null; root.gop = 1; }
            }
            Connections {
                target: effect
                function onIsOpenChanged() {
                    if (effect.isOpen) return;
                    flight.stop();
                    springTimer.stop();
                    root.ghostOn = false;
                    root.landTile = null;
                }
            }

            function dragCancel() {
                const w = effect.dragWindow;
                if (!w) return;
                springTimer.stop();
                root.cutSlide();
                effect.selected = effect.dragFrom;
                effect.railIndex = Math.max(0, projectRows.findIndex(r => r.id === effect.dragFrom));
                effect.cancelDrag();
                effect.say("Drag cancelled");
                land(w);
            }
            function dragEnd(p, ctrlHeld) {
                const w = effect.dragWindow;
                if (!w) return;
                dragMove(p, ctrlHeld);
                springTimer.stop();
                const sel = effect.selected, home = sel === effect.dragFrom, ctrl = effect.dragCtrl, hp = effect.hotP, hd = effect.hotD;
                const dk0 = effect.dragMap0, ds0 = dk0[effect.dragFrom] || [], ds = effect.dragDs.slice(), cap = w.caption;
                effect.cancelDrag();
                const norm = m => JSON.stringify(Object.keys(m).sort().map(k => [k, ordered(m[k])]));
                const done = (dk, msg) => {
                    if (norm(dk) !== norm(dk0)) { effect.remember(w); effect.setPlacement(w, dk); effect.say(msg); }
                };
                if (hp) {
                    if (ctrl) done(Object.assign({}, dk0, { [hp]: dk0[hp] || ds0 }), cap + " also in " + effect.name(hp));
                    else done({ [hp]: dk0[hp] || ds0 }, "Moved " + cap + " to " + effect.name(hp));
                } else if (hd) {
                    const n = "desktop " + dnum(hd);
                    if (home) {
                        if (ctrl) done(Object.assign({}, dk0, { [sel]: ds }), cap + " on " + deskList(ds));
                        else done(Object.assign({}, dk0, { [sel]: [hd] }), "Moved " + cap + " to " + n);
                    } else if (ctrl) {
                        done(Object.assign({}, dk0, { [sel]: Array.from(new Set((dk0[sel] || []).concat([hd]))) }), cap + " also in " + effect.name(sel) + " · " + n);
                    } else done({ [sel]: [hd] }, "Moved " + cap + " to " + effect.name(sel) + " · " + n);
                }
                land(w);
            }

            function cellOf(did) {
                for (let i = 0; i < grid.children.length; i++) {
                    const c = grid.children[i];
                    if (c.modelData && c.modelData.id === did) return c;
                }
                return null;
            }
            function railRow(pid) {
                const ch = railList.contentItem.children;
                for (let i = 0; i < ch.length; i++) if (ch[i].pid === pid) return ch[i];
                return null;
            }
            // Branch A threads for window w: arcs between its copies in the grid, and per
            function drawLinks(ctx, w, alpha) {
                const hl = effect.acc, T = [], prs = [];
                for (const t of tilesOf(w)) {
                    const p = t.mapToItem(threads, t.width / 2, t.height / 2);
                    T.push([p.x, p.y]);
                }
                if (!T.length) return;
                for (const pid of effect.projectsOf(w)) {
                    const row = railRow(pid), Q = [];
                    if (!row) continue;
                    for (const did of effect.desksIn(w, pid)) {
                        const m = row.miniCell(did);
                        if (!m) continue;
                        const p = m.mapToItem(threads, m.width / 2, m.height / 2);
                        Q.push([p.x, p.y]);
                    }
                    if (!Q.length) continue;
                    const j = row.card.mapToItem(threads, row.card.width + 16, row.card.height / 2);
                    prs.push({ c: row.accent, J: [j.x, j.y], Q: Q });
                }
                const dist = (a, b) => Math.hypot(a[0] - b[0], a[1] - b[1]);
                const ends = prs.map(p => p.Q.length === 1 ? p.Q[0] : p.J);
                let si = 0, best = Infinity;
                T.forEach((t, i) => {
                    const cost = T.reduce((n, u, k) => n + (k === i ? 0 : dist(t, u)), 0) + ends.reduce((n, e) => n + dist(t, e), 0);
                    if (cost < best) { best = cost; si = i; }
                });
                const S = T[si];
                const line = (col, lw, a, draw) => {
                    ctx.globalAlpha = alpha * a; ctx.strokeStyle = col; ctx.lineWidth = lw;
                    ctx.beginPath(); ctx.moveTo(S[0], S[1]); draw(); ctx.stroke();
                };
                const dot = (x, y, r, fill, stroke, lw, a) => {
                    ctx.globalAlpha = alpha * a;
                    ctx.beginPath(); ctx.arc(x, y, r, 0, 2 * Math.PI);
                    if (fill) { ctx.fillStyle = fill; ctx.fill(); }
                    if (stroke) { ctx.strokeStyle = stroke; ctx.lineWidth = lw; ctx.stroke(); }
                };
                const ring = (q, col) => { dot(q[0], q[1], 6.5, null, col, 1.5, 0.55); dot(q[0], q[1], 3, col, null, 0, 1); };
                const trunk = (q, col) => {
                    const k = Math.max(60, (S[0] - q[0]) * 0.45);
                    line(col, 2.2, 0.9, () => ctx.bezierCurveTo(S[0] - k, S[1], q[0] + k, q[1], q[0], q[1]));
                };
                T.forEach((t, i) => {
                    if (i === si) return;
                    line(hl, 1.6, 0.8, () => ctx.quadraticCurveTo((S[0] + t[0]) / 2, Math.min(S[1], t[1]) - 60, t[0], t[1]));
                    dot(t[0], t[1], 4, hl, null, 0, 1);
                });
                for (const p of prs) {
                    if (p.Q.length === 1) { trunk(p.Q[0], p.c); ring(p.Q[0], p.c); continue; }
                    trunk(p.J, p.c);
                    for (const q of p.Q) {
                        ctx.globalAlpha = alpha * 0.9; ctx.strokeStyle = p.c; ctx.lineWidth = 1.4;
                        ctx.beginPath(); ctx.moveTo(p.J[0], p.J[1]);
                        ctx.bezierCurveTo(p.J[0] - 12, p.J[1], q[0] + 18, q[1], q[0], q[1]);
                        ctx.stroke();
                        ring(q, p.c);
                    }
                    dot(p.J[0], p.J[1], 4.5, "#12141b", p.c, 2, 1);
                }
                dot(S[0], S[1], 6, null, "#ffffff", 2, 1);
            }

            // Swallow clicks on the board so only the dimmed margin closes it.
            MouseArea { anchors.fill: wrap; onClicked: {} }
            MouseArea { anchors.fill: rail; onClicked: {} }

            Item {
                id: wrap
                height: root.height - 50
                width: Math.min(height * 16 / 10.7, root.width - 208)
                x: root.width / 2 + 92 - width / 2
                y: 12

                Item {
                    id: bar
                    height: 40
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.leftMargin: 4
                    anchors.rightMargin: 4
                    opacity: effect.gridVal
                    readonly property real side: (width - 380 - 28) / 2
                    readonly property bool renamingSel: root.primary && effect.renaming !== "" && effect.renaming === effect.selected

                    // Frozen outgoing header (see root.pick); never hidden, or it would not be re-rendered.
                    ShaderEffectSource {
                        id: headSnap
                        property real cw: 0
                        property real ch: 0
                        anchors.left: parent.left
                        anchors.verticalCenter: parent.verticalCenter
                        width: cw; height: ch
                        sourceItem: head
                        live: false
                        opacity: 0.001
                        textureSize: Qt.size(Math.max(1, width * Screen.devicePixelRatio), Math.max(1, height * Screen.devicePixelRatio))
                        transform: Translate { id: headOldTr }
                    }
                    Row {
                        id: head
                        anchors.left: parent.left
                        anchors.verticalCenter: parent.verticalCenter
                        spacing: 10
                        transform: Translate { id: headTr }
                        Rectangle {
                            anchors.verticalCenter: parent.verticalCenter
                            width: 10; height: 10; radius: 5
                            color: effect.accent(effect.selected)
                        }
                        Text {
                            id: headName
                            anchors.verticalCenter: parent.verticalCenter
                            visible: !bar.renamingSel
                            width: Math.min(implicitWidth, Math.max(60, bar.side - 170))
                            elide: Text.ElideRight
                            font.family: "Noto Sans"
                            font.pixelSize: 21
                            font.weight: Font.DemiBold
                            font.letterSpacing: -0.21
                            color: effect.ink
                            text: effect.name(effect.selected)
                        }
                        Item {
                            visible: bar.renamingSel
                            anchors.verticalCenter: parent.verticalCenter
                            width: 200; height: 30
                            TextInput {
                                id: renInput
                                anchors.fill: parent
                                anchors.bottomMargin: 2
                                verticalAlignment: TextInput.AlignVCenter
                                focus: bar.renamingSel
                                font.family: "Noto Sans"
                                font.pixelSize: 21
                                font.weight: Font.DemiBold
                                color: effect.ink
                                selectionColor: effect.acc
                                selectedTextColor: "#0b1420"
                                clip: true
                                text: effect.name(effect.selected)
                                Accessible.name: "New name for " + effect.name(effect.selected)
                                onVisibleChanged: if (visible) { text = effect.name(effect.selected); forceActiveFocus(); selectAll(); }
                                function commit() {
                                    const id = effect.selected, go = id === effect.fresh;
                                    effect.rename(id, text);
                                    if (go) effect.switchTo(id);
                                }
                                Keys.onReturnPressed: event => { commit(); event.accepted = true; }
                                Keys.onEnterPressed: event => { commit(); event.accepted = true; }
                            }
                            Rectangle {
                                anchors.bottom: parent.bottom
                                height: 2
                                color: effect.acc
                                width: parent.visible ? parent.width : 0
                                Behavior on width { enabled: !root.reduced; NumberAnimation { duration: 260; easing.type: Easing.BezierSpline; easing.bezierCurve: slideAnim.ez } }
                            }
                        }
                        Rectangle {
                            visible: effect.selected === KWinComponents.Workspace.currentActivity
                            anchors.verticalCenter: parent.verticalCenter
                            width: hereLabel.implicitWidth + 12
                            height: 16
                            radius: 5
                            color: effect.accSoft
                            Text {
                                id: hereLabel
                                anchors.centerIn: parent
                                font.family: "Noto Sans"
                                font.pixelSize: 10
                                font.weight: Font.DemiBold
                                font.letterSpacing: 0.6
                                font.capitalization: Font.AllUppercase
                                color: effect.acc
                                text: "here"
                            }
                        }
                        Text {
                            anchors.verticalCenter: parent.verticalCenter
                            font.family: "Noto Sans"
                            font.pixelSize: 11
                            color: effect.mute
                            text: { const n = effect.windowsIn(effect.selected, root.scr.name).length; return n + (n === 1 ? " window" : " windows"); }
                        }
                    }

                    Rectangle {
                        id: field
                        x: (bar.width - width) / 2
                        anchors.verticalCenter: parent.verticalCenter
                        width: 380; height: 40; radius: 20
                        color: Qt.rgba(22 / 255, 25 / 255, 33 / 255, 0.8)
                        Rectangle {
                            anchors.fill: parent
                            radius: 20
                            color: "transparent"
                            border.width: search.activeFocus ? 1.5 : 1
                            border.color: search.activeFocus ? effect.acc : effect.line
                        }
                        Text {
                            id: glyph
                            x: 16
                            anchors.verticalCenter: parent.verticalCenter
                            font.family: "Noto Sans"
                            font.pixelSize: 13
                            color: effect.faint
                            text: "⌕"
                        }
                        Text {
                            anchors.left: search.left
                            anchors.verticalCenter: parent.verticalCenter
                            visible: search.text === ""
                            font.family: "Noto Sans"
                            font.pixelSize: 14
                            color: effect.faint
                            text: "Find or create a project…"
                        }
                        TextInput {
                            id: search
                            anchors.left: glyph.right
                            anchors.leftMargin: 8
                            anchors.right: parent.right
                            anchors.rightMargin: 16
                            anchors.verticalCenter: parent.verticalCenter
                            clip: true
                            focus: !effect.renaming
                            font.family: "Noto Sans"
                            font.pixelSize: 14
                            color: effect.ink
                            selectionColor: effect.acc
                            selectedTextColor: "#0b1420"
                            text: effect.query
                            onTextChanged: { effect.query = text; effect.railIndex = 0; }
                            Keys.onPressed: event => root.handleKey(event)
                            Accessible.name: "Find or create a project"
                            Accessible.description: {
                                const r = root.projectRows[effect.railIndex];
                                return !r ? "" : r.create ? "Enter creates " + effect.query.trim() : "Enter switches to " + effect.name(r.id);
                            }
                            Connections {
                                target: effect
                                function onQueryChanged() { if (search.text !== effect.query) search.text = effect.query; }
                            }
                        }
                    }

                    Text {
                        anchors.right: parent.right
                        anchors.verticalCenter: parent.verticalCenter
                        width: Math.min(implicitWidth, bar.side)
                        horizontalAlignment: Text.AlignRight
                        elide: Text.ElideRight
                        font.family: "Noto Sans"
                        font.pixelSize: 12
                        color: effect.faint
                        text: {
                            const w = effect.focusedWindow;
                            if (w) return w.caption + " · in " + effect.projectsOf(w).length + " project" + (effect.projectsOf(w).length > 1 ? "s" : "") + " · on " + root.deskList(effect.desksIn(w, effect.selected));
                            return effect.deskNav && effect.selDesk ? "Desktop " + root.dnum(effect.selDesk.id) + " · Enter goes there" : "";
                        }
                    }
                }

                Item {
                    id: stage
                    // Every desktop cell has exactly the screen's aspect, so the zoom is a uniform scale (no letterboxed thumbnails).
                    readonly property int cols: Math.max(1, KWinComponents.Workspace.desktopGridWidth)
                    readonly property int rows: Math.max(1, Math.ceil(root.nd / cols))
                    readonly property real ar: root.screenGeo.width / Math.max(1, root.screenGeo.height)
                    // Whole-pixel cells (the layout rounds fractions, which would skew the aspect again): width a multiple of the screen's reduced ratio.
                    readonly property real step: {
                        const w = Math.round(root.screenGeo.width), h = Math.round(root.screenGeo.height);
                        let a = w, b = h;
                        while (b) [a, b] = [b, a % b];
                        return w / a <= 32 ? w / a : 1;
                    }
                    readonly property real cellW: Math.max(step, Math.floor(Math.min((parent.width - 14 - (cols - 1) * 6) / cols,
                                                                                    (parent.height - 48 - 14 - (rows - 1) * 6) / rows * ar) / step) * step)
                    x: (parent.width - width) / 2
                    y: 48
                    width: cellW * cols + (cols - 1) * 6 + 14
                    height: cellW / ar * rows + (rows - 1) * 6 + 14

                    Kirigami.ShadowedRectangle {
                        anchors.fill: parent
                        radius: 14
                        color: Qt.rgba(22 / 255, 25 / 255, 33 / 255, 0.6)
                        opacity: effect.gridVal
                        shadow.size: 80
                        shadow.yOffset: 30
                        shadow.color: Qt.rgba(0, 0, 0, 0.55)
                    }
                    Rectangle {
                        anchors.fill: parent
                        opacity: effect.gridVal
                        radius: 14
                        color: "transparent"
                        border.width: 1
                        border.color: effect.line
                    }

                    Item {
                        id: gridHost
                        anchors.fill: parent
                        anchors.margins: 7
                        clip: root.sliding

                        GridLayout {
                            id: grid
                            anchors.fill: parent
                            opacity: (effect.zoomOn ? 1 : effect.gridVal) * root.gridIn
                            transform: [
                                Scale { xScale: root.zoom.sx; yScale: root.zoom.sy },
                                Translate { x: root.zoom.tx; y: root.zoom.ty },
                                Translate { id: gridTr }
                            ]
                            columns: Math.max(1, KWinComponents.Workspace.desktopGridWidth)
                            rowSpacing: 6
                            columnSpacing: 6

                            Repeater {
                                model: KWinComponents.Workspace.desktops
                                delegate: Item {
                                    id: cell
                                    required property var modelData
                                    required property int index
                                    readonly property bool current: modelData === KWinComponents.Workspace.currentDesktop
                                                                   && effect.selected === KWinComponents.Workspace.currentActivity
                                    readonly property real sx: mini.width / root.screenGeo.width
                                    readonly property real sy: mini.height / root.screenGeo.height
                                    Layout.fillWidth: true
                                    Layout.fillHeight: true
                                    opacity: effect.lacks(effect.selected, modelData.id) ? 0.38 : 1
                                    Behavior on opacity { NumberAnimation { duration: 220; easing.type: Easing.OutCubic } }
                                    readonly property Item miniItem: mini
                                    readonly property string wp: root.wps[effect.selected] || ""
                                    // The live desktop is only needed sharp (focus cell, zoom start) or when no wallpaper image is known.
                                    readonly property bool live: modelData === effect.focusDesktop || wp === ""
                                    // No wallpaper image known: the blurred live desktop is captured once (it would otherwise re-render every frame), per project.
                                    property string stillFor: ""
                                    property string heldFor: ""
                                    property string goneFor: ""
                                    readonly property int rank: root.cellRank(modelData)
                                    readonly property bool drop: effect.dragWindow !== null
                                        && (effect.dragCtrl && effect.selected === effect.dragFrom && effect.hotD !== ""
                                            ? effect.dragDs.indexOf(modelData.id) !== -1 : effect.hotD === modelData.id)
                                    readonly property var tiles: thumbs
                                    readonly property bool kbd: effect.deskNav && effect.selDesk === modelData
                                    readonly property var wins: rank === 0 || root.stage >= rank * 4 - 3 ? effect.deskWindows(effect.selected, modelData.id, root.scr.name) : []
                                    readonly property var rects: effect.layoutRects(wins, mini.width, mini.height, 0.07, 0.05, 0.04)
                                    Accessible.role: Accessible.Button
                                    Accessible.name: "Desktop " + modelData.name + " in " + effect.name(effect.selected)

                                    Kirigami.ShadowedRectangle {
                                        anchors.fill: parent
                                        radius: 7
                                        color: "black"
                                        opacity: effect.gridVal
                                        shadow.size: 14
                                        shadow.yOffset: 4
                                        shadow.color: Qt.rgba(0, 0, 0, 0.4)
                                    }

                                    Rectangle { id: miniMask; visible: false; anchors.fill: parent; radius: 7; layer.enabled: true }
                                    Item {
                                        id: mini
                                        anchors.fill: parent
                                        // Static content (background + dim), rendered once; texture sized for the start of the zoom so it stays sharp.
                                        // The focus cell's sharp desktop (widgets) fades out over the zoom and is not drawn at all once the board has settled.
                                        opacity: cell.modelData === effect.focusDesktop ? Math.min(1, (1 - effect.geoVal) / 0.15) : 1
                                        layer.enabled: cell.live
                                        layer.textureSize: {
                                            // The focus cell is zoomed up to full screen at the start of the zoom; the others stay small.
                                            const k = Screen.devicePixelRatio * (cell.modelData === effect.focusDesktop ? Math.max(1, root.screenGeo.width / Math.max(1, width)) : 1);
                                            return Qt.size(Math.ceil(width * k), Math.ceil(height * k));
                                        }
                                        layer.smooth: true
                                        layer.effect: MultiEffect { maskEnabled: true; maskSource: miniMask }
                                        Loader {
                                            id: cellBgL
                                            anchors.fill: parent
                                            // Loaded only while something draws from it: the zoom, or the blur still to be captured.
                                            active: cell.live && ((cell.wp === "" && cell.goneFor !== effect.selected)
                                                                  || (cell.modelData === effect.focusDesktop && effect.zoomOn && (effect.geoVal < 1 || !effect.isOpen)))
                                            sourceComponent: KWinComponents.DesktopBackground {
                                                activity: effect.selected
                                                desktop: cell.modelData
                                                outputName: root.scr.name
                                            }
                                        }

                                        MouseArea {
                                            id: tileInput
                                            anchors.fill: parent
                                            property point pressAt
                                            property bool dragged
                                            property var pressTile: null
                                            property var hoverWin: null
                                            acceptedButtons: Qt.LeftButton | Qt.MiddleButton | Qt.RightButton
                                            hoverEnabled: true
                                            preventStealing: true
                                            function tileAt(x, y) {
                                                for (let i = thumbs.count - 1; i >= 0; i--) {   // last = on top
                                                    const t = thumbs.itemAt(i);
                                                    if (t && t.visible && x >= t.x && x < t.x + t.width && y >= t.y && y < t.y + t.height) return t;
                                                }
                                                return null;
                                            }
                                            onEntered: effect.hoverDesk = cell.modelData
                                            onExited: {
                                                if (effect.hoverDesk === cell.modelData) effect.hoverDesk = null;
                                                if (effect.hoveredWindow === hoverWin) effect.hoverTo(null);
                                                hoverWin = null;
                                            }
                                            onPressed: mouse => { pressAt = Qt.point(mouse.x, mouse.y); dragged = false; pressTile = mouse.button === Qt.RightButton ? null : tileAt(mouse.x, mouse.y); }
                                            onPositionChanged: mouse => {
                                                if (!(mouse.buttons & Qt.LeftButton)) {
                                                    if (!effect.isOpen || effect.dragWindow) return;
                                                    const t = tileAt(mouse.x, mouse.y), w = t ? t.window : null;
                                                    hoverWin = w;
                                                    effect.hoverTo(w);
                                                    return;
                                                }
                                                // pressTile dies when the drag springs into another project; the drag goes on.
                                                if (!pressTile && !effect.dragWindow) return;
                                                const p = mapToItem(root, mouse.x, mouse.y);
                                                if (!effect.dragWindow && !dragged && Math.hypot(mouse.x - pressAt.x, mouse.y - pressAt.y) > 8) {
                                                    dragged = true;
                                                    clickTimer.stop();
                                                    root.dragStart(pressTile, p);
                                                }
                                                if (effect.dragWindow) root.dragMove(p, (mouse.modifiers & Qt.ControlModifier) !== 0);
                                            }
                                            onReleased: mouse => {
                                                if (effect.dragWindow) root.dragEnd(mapToItem(root, mouse.x, mouse.y), (mouse.modifiers & Qt.ControlModifier) !== 0);
                                            }
                                            onCanceled: if (effect.dragWindow) root.dragCancel()
                                            onClicked: mouse => {
                                                const t = tileAt(mouse.x, mouse.y);
                                                if (mouse.button === Qt.RightButton) {
                                                    if (t) effect.toggleAllDesktops(t.window, effect.selected, cell.modelData);
                                                } else if (mouse.button === Qt.MiddleButton) {
                                                    if (!t) return;
                                                    if (mouse.modifiers & Qt.ControlModifier) effect.closeWin(t.window);
                                                    else effect.removeHere(t.window, effect.selected, cell.modelData);
                                                } else if (dragged) {
                                                    return;
                                                } else if (t) {
                                                    clickTimer.desk = cell.modelData;
                                                    clickTimer.win = t.window;
                                                    clickTimer.restart();
                                                } else effect.switchTo(effect.selected, cell.modelData);
                                            }
                                        }
                                    }

                                    // Blurred copy of the desktop, rendered once at cell size and crossfaded over the sharp one:
                                    // the focus cell starts the zoom sharp and blurs in with geoVal, the others are always blurred.
                                    Item {
                                        anchors.fill: parent
                                        opacity: cell.modelData === effect.focusDesktop ? effect.geoVal : 1
                                        visible: opacity > 0
                                        layer.enabled: visible
                                        layer.textureSize: Qt.size(Math.ceil(width / 2), Math.ceil(height / 2))   // soft anyway: half resolution
                                        layer.smooth: true
                                        layer.effect: MultiEffect { maskEnabled: true; maskSource: miniMask }
                                        ShaderEffect { anchors.fill: parent; visible: cell.wp !== ""; property variant source: root.wallSrcs[effect.selected] || null }
                                        // No wallpaper image known: the blurred live desktop is captured once, then unloaded (a live DesktopBackground re-renders the board every frame).
                                        ShaderEffectSource { id: cellLive; visible: false; anchors.fill: parent; sourceItem: cellBgL.item; live: cell.stillFor !== effect.selected }
                                        ShaderEffectSource { id: cellHeld; visible: false; anchors.fill: parent; sourceItem: cellLive; live: cell.heldFor !== effect.selected }
                                        MultiEffect {
                                            anchors.fill: parent
                                            visible: cell.wp === ""
                                            source: cellHeld
                                            blurEnabled: true
                                            blur: 1.0
                                            blurMax: 32
                                            scale: 1.1
                                        }
                                        Timer {
                                            running: cell.wp === "" && cell.goneFor !== effect.selected && cellBgL.item !== null && !effect.zooming && effect.geoVal >= 1 && effect.isOpen && !root.sliding
                                            interval: cell.stillFor !== effect.selected ? 500 + cell.index * 40 : 150
                                            onTriggered: { const p = effect.selected; if (cell.stillFor !== p) cell.stillFor = p; else if (cell.heldFor !== p) cell.heldFor = p; else cell.goneFor = p; }
                                        }
                                    }

                                    // Dim and drop tint change every frame, so they sit outside the cached layer.
                                    Kirigami.ShadowedRectangle { anchors.fill: parent; radius: 7; color: Qt.rgba(0, 0, 0, 0.45 * effect.gridVal) }
                                    Kirigami.ShadowedRectangle {
                                        anchors.fill: parent
                                        radius: 7
                                        visible: cell.drop
                                        color: Qt.rgba(95 / 255, 168 / 255, 232 / 255, 0.18)
                                    }

                                    // Window thumbnails live outside the masked cell layer (they never reach its corners).
                                    Item {
                                        anchors.fill: mini
                                        clip: true
                                        Repeater {
                                            id: thumbs
                                            model: cell.wins
                                            delegate: Item {
                                                id: thumb
                                                required property var modelData
                                                required property int index
                                                readonly property var window: modelData
                                                readonly property var rc: cell.rects[index]
                                                readonly property real g: effect.geoVal
                                                readonly property bool lifted: effect.dragWindow === window
                                                readonly property bool isLit: effect.lit === window
                                                readonly property bool isSel: isLit || effect.selectedWindow === window
                                                readonly property var dks: effect.desksIn(window, effect.selected)
                                                readonly property var others: effect.projectsOf(window).filter(p => p !== effect.selected)
                                                x: rc ? (window.x - root.screenGeo.x) * cell.sx * (1 - g) + rc.x * g : 0
                                                y: rc ? (window.y - root.screenGeo.y) * cell.sy * (1 - g) + rc.y * g : 0
                                                width: rc ? window.width * cell.sx * (1 - g) + rc.w * g : 0
                                                height: rc ? window.height * cell.sy * (1 - g) + rc.h * g : 0
                                                // The focus cell is on screen from the first frame; the others build one thumbnail per frame, nearest first, and fade in.
                                                readonly property bool on: cell.rank === 0 || root.stage >= cell.rank * 4 + index
                                                opacity: on ? (window.minimized ? 0.5 : 1) : 0
                                                Behavior on opacity { NumberAnimation { duration: 200; easing.type: Easing.OutCubic } }
                                                z: isLit ? 3 : 0
                                                Accessible.role: Accessible.Button
                                                Accessible.name: window.caption

                                                Loader {
                                                    anchors.fill: parent
                                                    visible: !thumb.lifted
                                                    active: thumb.on
                                                    sourceComponent: Item {
                                                        id: vis
                                                        scale: thumb.isLit ? 1.04 : 1
                                                        Behavior on scale { NumberAnimation { duration: 200; easing.type: Easing.OutCubic } }

                                                        Kirigami.ShadowedRectangle {
                                                            anchors.fill: parent
                                                            radius: 5
                                                            color: "black"
                                                            opacity: thumb.g
                                                            shadow.size: 18
                                                            shadow.yOffset: 6
                                                            shadow.color: Qt.rgba(0, 0, 0, 0.55)
                                                        }
                                                        // Fixed-size content scaled to the animated tile, so the permanent layer (and its mask) renders once, not every frame of the zoom.
                                                        Item {
                                                            id: tex
                                                            width: thumb.rc ? thumb.rc.w : 1
                                                            height: thumb.rc ? thumb.rc.h : 1
                                                            visible: root.landTile !== thumb
                                                            transform: Scale { xScale: thumb.width / tex.width; yScale: thumb.height / tex.height }
                                                            layer.enabled: true
                                                            layer.smooth: true
                                                            // Device resolution times the zoom the focus cell starts from.
                                                            layer.textureSize: {
                                                                const k = Screen.devicePixelRatio * (cell.modelData === effect.focusDesktop ? Math.max(1, root.screenGeo.width / Math.max(1, cell.width)) : 1);
                                                                return Qt.size(Math.ceil(width * k), Math.ceil(height * k));
                                                            }
                                                            layer.effect: MultiEffect { maskEnabled: true; maskSource: thumbMask }
                                                            Rectangle { id: thumbMask; visible: false; anchors.fill: parent; radius: 5; layer.enabled: true }
                                                            KWinComponents.WindowThumbnail {
                                                                anchors.fill: parent
                                                                client: thumb.window
                                                            }
                                                        }
                                                        Rectangle {
                                                            anchors.fill: parent
                                                            radius: 5
                                                            color: "transparent"
                                                            opacity: thumb.g
                                                            border.width: 1
                                                            border.color: Qt.rgba(1, 1, 1, 0.08)
                                                        }
                                                        Rectangle {
                                                            anchors.fill: parent
                                                            anchors.margins: -2.5
                                                            radius: 7.5
                                                            color: "transparent"
                                                            visible: opacity > 0
                                                            opacity: thumb.isSel ? thumb.g : 0
                                                            Behavior on opacity { NumberAnimation { duration: 160; easing.type: Easing.OutCubic } }
                                                            border.width: 2.5
                                                            border.color: effect.acc
                                                        }
                                                        Kirigami.Icon {
                                                            x: 4; y: 4
                                                            width: 16; height: 16
                                                            visible: root.landTile !== thumb
                                                            source: thumb.window.icon
                                                            opacity: thumb.g
                                                        }
                                                        Rectangle {
                                                            visible: thumb.dks.length > 1 && root.landTile !== thumb
                                                            x: 24; y: 4
                                                            height: 16
                                                            width: pinLabel.implicitWidth + 10
                                                            radius: 4
                                                            color: effect.acc
                                                            opacity: thumb.g
                                                            Text {
                                                                id: pinLabel
                                                                anchors.centerIn: parent
                                                                font.family: "Noto Sans"
                                                                font.pointSize: 7.125
                                                                font.bold: true
                                                                font.letterSpacing: 0.38
                                                                font.capitalization: Font.AllUppercase
                                                                color: "#0b1420"
                                                                text: thumb.dks.length === KWinComponents.Workspace.desktops.length ? "all" : "×" + thumb.dks.length
                                                            }
                                                        }
                                                        Rectangle {
                                                            visible: thumb.others.length > 0 && root.landTile !== thumb
                                                            anchors.right: parent.right
                                                            anchors.bottom: parent.bottom
                                                            anchors.margins: 4
                                                            width: alsoRow.width + 6
                                                            height: 13
                                                            radius: 6
                                                            color: Qt.rgba(10 / 255, 12 / 255, 18 / 255, 0.7)
                                                            opacity: thumb.g
                                                            Row {
                                                                id: alsoRow
                                                                anchors.centerIn: parent
                                                                spacing: 2
                                                                Repeater {
                                                                    model: thumb.others
                                                                    delegate: Rectangle { required property string modelData; width: 7; height: 7; radius: 3.5; color: effect.accent(modelData) }
                                                                }
                                                            }
                                                        }
                                                        Rectangle {
                                                            visible: thumb.isSel
                                                            anchors.horizontalCenter: parent.horizontalCenter
                                                            y: parent.height + 5
                                                            width: capLabel.implicitWidth + 14
                                                            height: 11 + 6
                                                            radius: 5
                                                            color: Qt.rgba(10 / 255, 12 / 255, 18 / 255, 0.88)
                                                            Text {
                                                                id: capLabel
                                                                anchors.centerIn: parent
                                                                font.family: "Noto Sans"
                                                                font.pixelSize: 11
                                                                color: effect.ink
                                                                text: thumb.window.caption
                                                            }
                                                        }
                                                    }
                                                }
                                                Loader {
                                                    anchors.fill: parent
                                                    active: thumb.lifted
                                                    sourceComponent: Shape {
                                                        ShapePath {
                                                            strokeColor: Qt.rgba(1, 1, 1, 0.32)
                                                            strokeWidth: 1.5
                                                            strokeStyle: ShapePath.DashLine
                                                            dashPattern: [4, 3]
                                                            fillColor: "transparent"
                                                            startX: 1; startY: 1
                                                            PathLine { x: thumb.width - 1; y: 1 }
                                                            PathLine { x: thumb.width - 1; y: thumb.height - 1 }
                                                            PathLine { x: 1; y: thumb.height - 1 }
                                                            PathLine { x: 1; y: 1 }
                                                        }
                                                    }
                                                }
                                            }
                                        }
                                    }

                                    Rectangle {
                                        anchors.fill: parent
                                        anchors.margins: -2
                                        radius: 9
                                        color: "transparent"
                                        visible: cell.current || cell.drop
                                        opacity: effect.gridVal
                                        border.width: 2
                                        border.color: effect.acc
                                    }
                                    Rectangle {
                                        anchors.fill: parent
                                        anchors.margins: -5
                                        radius: 12
                                        color: "transparent"
                                        visible: cell.kbd
                                        opacity: effect.gridVal
                                        border.width: 3
                                        border.color: Qt.rgba(95 / 255, 168 / 255, 232 / 255, 0.5)
                                    }
                                    Rectangle {
                                        anchors.fill: parent
                                        anchors.margins: -2
                                        radius: 9
                                        color: "transparent"
                                        visible: cell.kbd
                                        opacity: effect.gridVal
                                        border.width: 2
                                        border.color: "white"
                                    }
                                    Rectangle {
                                        x: 6
                                        y: parent.height - height - 5
                                        width: numLabel.implicitWidth + 12
                                        height: 10.5 + 6
                                        radius: 4
                                        color: Qt.rgba(10 / 255, 12 / 255, 18 / 255, 0.62)
                                        opacity: effect.gridVal * effect.gridVal
                                        Text {
                                            id: numLabel
                                            anchors.centerIn: parent
                                            font.family: "Noto Sans"
                                            font.pointSize: 7.875
                                            font.weight: Font.DemiBold
                                            color: effect.mute
                                            text: (cell.index + 1) + (cell.current ? " · here" : "")
                                        }
                                    }
                                }
                            }
                        }

                        // Frozen outgoing grid (see root.pick); stays visible at ~0 opacity so scheduleUpdate renders it.
                        ShaderEffectSource {
                            id: gridSnap
                            anchors.fill: parent
                            sourceItem: grid
                            live: false
                            opacity: 0.001
                            textureSize: Qt.size(Math.max(1, width * Screen.devicePixelRatio), Math.max(1, height * Screen.devicePixelRatio))
                            transform: Translate { id: gridOldTr }
                        }
                    }
                }
            }

            // Drag tip, centred over the board.
            Rectangle {
                visible: effect.dragWindow !== null
                x: root.width / 2 + 92 - width / 2
                y: 64
                z: 5
                width: tipText.implicitWidth + 28
                height: tipText.implicitHeight + 14
                radius: 10
                color: Qt.rgba(12 / 255, 14 / 255, 20 / 255, 0.9)
                Text {
                    id: tipText
                    anchors.centerIn: parent
                    textFormat: Text.StyledText
                    font.family: "Noto Sans"
                    font.pixelSize: 13
                    color: effect.mute
                    text: root.dragTip.replace(/<b>/g, "<b><font color=\"#eef1f6\">").replace(/<\/b>/g, "</font></b>")
                }
            }

            // --- Projects rail: one card per project, each a mini 3x3 of its desktops
            Item {
                id: rail
                x: 12
                y: 12
                width: 172
                height: root.height - 12 - 38
                opacity: effect.gridVal

                ListView {
                    id: railList
                    anchors.fill: parent
                    anchors.leftMargin: 4
                    anchors.rightMargin: 8
                    anchors.topMargin: 4
                    anchors.bottomMargin: 4
                    clip: true
                    spacing: 12
                    model: root.projectRows
                    currentIndex: effect.railIndex
                    Accessible.role: Accessible.List
                    Accessible.name: "Projects"

                    // The selection ring: glides to the new card instead of jumping (fades when motion is reduced).
                    Rectangle {
                        id: railRing
                        readonly property Item cur: railList.currentItem
                        z: 2
                        x: -2
                        y: cur ? cur.y - 2 : 0
                        width: railList.width + 4
                        height: cur ? cur.cardH + 4 : 0
                        radius: 11
                        color: "transparent"
                        border.width: 2
                        border.color: effect.acc
                        visible: cur !== null && !cur.modelData.create && effect.lit === null
                        Behavior on y {
                            enabled: root.stage >= root.cellSteps && !effect.zooming && !root.reduced
                            NumberAnimation { duration: 140; easing.type: Easing.BezierSpline; easing.bezierCurve: slideAnim.ez }
                        }
                        onYChanged: if (root.reduced && root.stage >= root.cellSteps && !effect.zooming) ringFade.restart()
                        NumberAnimation { id: ringFade; target: railRing; property: "opacity"; from: 0; to: 1; duration: 120 }
                    }

                    footer: Item {
                        width: railList.width
                        height: effect.query ? 0 : newCol.implicitHeight + 12
                        visible: !effect.query
                        opacity: newHover.hovered ? 0.85 : 0.55
                        HoverHandler { id: newHover }
                        MouseArea {
                            id: newPress
                            anchors.fill: parent
                            onClicked: effect.createQuick()
                        }
                        Column {
                            id: newCol
                            y: 12
                            scale: newPress.pressed ? 0.95 : 1
                            Behavior on scale { NumberAnimation { duration: 160; easing.type: Easing.OutBack } }
                            width: parent.width
                            spacing: 7
                            Rectangle {
                                width: parent.width
                                height: width * 10 / 16
                                radius: 9
                                color: "transparent"
                                border.width: 1.5
                                border.color: Qt.rgba(1, 1, 1, 0.14)
                                Text { anchors.centerIn: parent; font.family: "Noto Sans"; font.pixelSize: 24; color: effect.faint; text: "+" }
                            }
                            Text { font.family: "Noto Sans"; font.pixelSize: 12; font.weight: Font.DemiBold; color: effect.mute; text: "New project" }
                        }
                    }

                    delegate: Item {
                        id: row
                        required property var modelData
                        required property int index
                        readonly property string pid: modelData.id
                        readonly property bool here: !modelData.create && pid === KWinComponents.Workspace.currentActivity
                        readonly property bool inIt: effect.dragWindow !== null && !modelData.create && effect.shown(effect.dragWindow, pid)
                        readonly property bool hot: effect.dragWindow !== null && effect.hotP === pid
                        readonly property bool spring: effect.dragWindow !== null && effect.springP === pid
                        readonly property bool lit: hot || (effect.dragCtrl && inIt)
                        readonly property bool cur: index === effect.railIndex
                        readonly property color accent: effect.accent(pid)
                        readonly property int cols: Math.max(1, KWinComponents.Workspace.desktopGridWidth)
                        readonly property int rowsN: Math.max(1, Math.ceil(KWinComponents.Workspace.desktops.length / cols))
                        readonly property real cardH: width * 10 / 16
                        readonly property real cellW: (width - 8 - (cols - 1) * 2) / cols
                        readonly property real cellH: (cardH - 8 - (rowsN - 1) * 2) / rowsN
                        width: railList.width
                        // A card made with "+" grows in (height pushes the "+" card down).
                        property real grow: 1
                        // Once per board (growPending is cleared on open): a rebuilt rail must not grow it again.
                        Component.onCompleted: if (pid === effect.growPending && root.grownFor !== pid) { root.grownFor = pid; if (!root.reduced) growIn.start(); }
                        NumberAnimation { id: growIn; target: row; property: "grow"; from: 0; to: 1; duration: 340; easing.type: Easing.BezierSpline; easing.bezierCurve: slideAnim.ez }
                        height: cardCol.implicitHeight * grow
                        scale: 0.9 + 0.1 * grow
                        transformOrigin: Item.Top
                        clip: grow < 1
                        opacity: effect.lit ? (!modelData.create && effect.shown(effect.lit, pid) ? (cur ? 1 : 0.55) : 0.28)
                               : effect.dragWindow ? (hot ? 1 : 0.8)
                               : cur ? 1 : rowHover.hovered ? 0.85 : 0.55
                        Behavior on opacity { NumberAnimation { duration: 220; easing.type: Easing.OutCubic } }
                        readonly property Item card: card
                        function miniCell(did) {
                            for (let i = 0; i < miniGrid.children.length; i++) {
                                const c = miniGrid.children[i];
                                if (c.modelData && c.modelData.id === did) return c;
                            }
                            return null;
                        }
                        Accessible.role: Accessible.ListItem
                        Accessible.name: modelData.create ? "Create " + effect.query.trim()
                                       : effect.name(pid) + (here ? ", current project" : "") + ", " + effect.windowsIn(pid).length + " windows"

                        HoverHandler {
                            id: rowHover
                            onHoveredChanged: if (hovered && !row.modelData.create && row.pid !== effect.selected && !effect.dragWindow) pickTimer.restart(); else pickTimer.stop()
                        }
                        Timer {
                            id: pickTimer
                            interval: 40
                            onTriggered: if (!effect.dragWindow) { effect.railIndex = row.index; root.pick(row.pid); }
                        }

                        MouseArea {
                            anchors.fill: parent
                            z: -1
                            acceptedButtons: Qt.LeftButton | Qt.MiddleButton
                            onClicked: mouse => {
                                effect.railIndex = row.index;
                                if (mouse.button === Qt.MiddleButton) { if (!row.modelData.create) effect.askDelete(row.pid); }
                                else if (row.modelData.create) effect.create(effect.query);
                                // Go there, on the same desktop slot as now (hover already previews it).
                                else { root.cutSlide(); effect.selected = row.pid; effect.switchTo(row.pid, KWinComponents.Workspace.currentDesktop); }   // zooms into that slot
                            }
                        }

                        ColumnLayout {
                            id: cardCol
                            opacity: row.grow
                            width: parent.width
                            spacing: 7
                            transform: Translate { x: row.hot ? 4 : 0; Behavior on x { NumberAnimation { duration: 200; easing.type: Easing.OutCubic } } }

                            Rectangle {
                                id: card
                                Layout.fillWidth: true
                                Layout.preferredHeight: row.cardH
                                radius: 9
                                color: row.modelData.create ? "transparent" : Qt.rgba(22 / 255, 25 / 255, 33 / 255, 0.75)

                                Text {
                                    anchors.centerIn: parent
                                    visible: row.modelData.create
                                    font.family: "Noto Sans"
                                    font.pixelSize: 24
                                    color: row.cur ? effect.ink : effect.faint
                                    text: "+"
                                }
                                Grid {
                                    id: miniGrid
                                    x: 4
                                    y: 4
                                    columns: row.cols
                                    spacing: 2
                                    Repeater {
                                        model: row.modelData.create ? [] : KWinComponents.Workspace.desktops
                                        delegate: Item {
                                            id: mc
                                            required property var modelData
                                            required property int index
                                            readonly property var wins: on ? effect.deskWindows(row.pid, modelData.id, root.scr.name) : []
                                            readonly property var rects: effect.layoutRects(wins, width, height, 0.12, 0.08, 0.06)
                                            width: row.cellW
                                            height: row.cellH
                                            // Built one per frame after the cells (see root.stage), fading in.
                                            readonly property bool on: root.stage >= root.cellSteps + root.nd * row.index + index
                                            readonly property string wp: root.wps[row.pid] || ""
                                            property string stillFor: ""   // project whose live desktop is captured / held / unloaded
                                            property string heldFor: ""
                                            property string goneFor: ""
                                            layer.enabled: on
                                            layer.effect: MultiEffect { maskEnabled: true; maskSource: mcMask }
                                            Rectangle { id: mcMask; visible: false; anchors.fill: parent; radius: 2; layer.enabled: mc.on }
                                            opacity: on ? (effect.lacks(row.pid, modelData.id) ? 0.3 : 1) : 0
                                            Behavior on opacity { NumberAnimation { duration: 220; easing.type: Easing.OutCubic } }
                                            Loader {
                                                anchors.fill: parent
                                                active: mc.on
                                                sourceComponent: Item {
                                                    ShaderEffect { anchors.fill: parent; visible: mc.wp !== ""; property variant source: root.wallSrcs[row.pid] || null }
                                                    // The blurred live desktop is captured once (a 49 px blur shows no live widgets), then the desktop is unloaded:
                                                    // a live DesktopBackground re-renders the board every frame.
                                                    Loader {
                                                        id: mcBgL
                                                        anchors.fill: parent
                                                        visible: false
                                                        active: mc.wp === "" && mc.goneFor !== row.pid
                                                        sourceComponent: KWinComponents.DesktopBackground {
                                                            activity: row.pid
                                                            desktop: mc.modelData
                                                            outputName: root.scr.name
                                                        }
                                                    }
                                                    // Two hops: the second texture keeps the picture once the first one loses its source.
                                                    ShaderEffectSource { id: mcLive; visible: false; anchors.fill: parent; sourceItem: mcBgL.item; live: mc.stillFor !== row.pid }
                                                    ShaderEffectSource { id: mcHeld; visible: false; anchors.fill: parent; sourceItem: mcLive; live: mc.heldFor !== row.pid }
                                                    MultiEffect { anchors.fill: parent; visible: mc.wp === ""; source: mcHeld; blurEnabled: true; blur: 1.0; blurMax: 8; scale: 1.1 }
                                                    Timer {
                                                        running: mc.wp === "" && mc.goneFor !== row.pid && mcBgL.item !== null && effect.isOpen && !effect.zooming && !root.sliding
                                                        interval: mc.stillFor !== row.pid ? 600 + (row.index * root.nd + mc.index) * 25 : 150
                                                        onTriggered: { if (mc.stillFor !== row.pid) mc.stillFor = row.pid; else if (mc.heldFor !== row.pid) mc.heldFor = row.pid; else mc.goneFor = row.pid; }
                                                    }
                                                    Rectangle { anchors.fill: parent; color: Qt.rgba(0, 0, 0, 0.45) }
                                                    Repeater {
                                                        model: mc.wins
                                                        delegate: Item {
                                                            id: mt
                                                            required property var modelData
                                                            required property int index
                                                            readonly property var window: modelData
                                                            readonly property var rc: mc.rects[index]
                                                            x: rc ? rc.x : 0
                                                            y: rc ? rc.y : 0
                                                            width: rc ? rc.w : 0
                                                            height: rc ? rc.h : 0
                                                            KWinComponents.WindowThumbnail {
                                                                anchors.fill: parent
                                                                client: mt.window
                                                            }
                                                        }
                                                    }
                                                    Rectangle {
                                                        anchors.fill: parent
                                                        radius: 2
                                                        color: "transparent"
                                                        border.width: 1.5
                                                        border.color: effect.acc
                                                        visible: effect.lit !== null && !effect.lacks(row.pid, mc.modelData.id)
                                                    }
                                                }
                                            }
                                        }
                                    }
                                }

                                Rectangle {
                                    anchors.fill: parent
                                    anchors.margins: row.modelData.create ? 0 : -(border.width)
                                    radius: row.modelData.create ? 9 : 9 + border.width
                                    color: "transparent"
                                    visible: row.modelData.create || (row.cur && effect.lit !== null) || row.lit || (effect.lit !== null && effect.shown(effect.lit, row.pid))   // the plain selection ring is railRing
                                    border.width: effect.lit !== null && !row.lit ? (row.cur ? 2.5 : 1.5) : 2
                                    border.color: row.modelData.create && !row.cur ? Qt.rgba(1, 1, 1, 0.14) : effect.acc
                                }
                                Rectangle {
                                    id: springFill
                                    property real k: 0
                                    visible: row.spring
                                    anchors.fill: parent
                                    anchors.margins: -3 * k
                                    radius: 9 + 3 * k
                                    color: Qt.rgba(95 / 255, 168 / 255, 232 / 255, 0.18 * k)
                                    border.width: 3 * k
                                    border.color: effect.acc
                                    NumberAnimation on k { running: row.spring; from: 0; to: 1; duration: 450 }
                                }
                                Rectangle {
                                    visible: effect.dragWindow !== null && row.lit
                                    anchors.right: parent.right
                                    anchors.top: parent.top
                                    anchors.rightMargin: -6
                                    anchors.topMargin: -6
                                    width: 20; height: 20; radius: 10
                                    color: effect.acc
                                    Text { anchors.centerIn: parent; font.family: "Noto Sans"; font.pixelSize: 12; font.bold: true; color: "#0b1420"; text: "✓" }
                                }
                            }

                            RowLayout {
                                Layout.fillWidth: true
                                spacing: 6
                                Rectangle {
                                    visible: !row.modelData.create
                                    implicitWidth: 10
                                    implicitHeight: 10
                                    radius: 5
                                    color: row.accent
                                }
                                Text {
                                    Layout.fillWidth: true
                                    elide: Text.ElideRight
                                    font.family: "Noto Sans"
                                    font.pixelSize: 12
                                    font.weight: Font.DemiBold
                                    color: row.cur ? effect.ink : effect.mute
                                    text: row.modelData.create ? "Create “" + effect.query.trim() + "”" : effect.name(row.pid)
                                }
                                Text {
                                    visible: !row.modelData.create
                                    font.family: "Noto Sans"
                                    font.pixelSize: 10
                                    color: effect.faint
                                    text: String(effect.windowsIn(row.pid, root.scr.name).length)
                                }
                            }
                        }
                    }
                }
            }

            // Key hints, one line.
            Item {
                id: keys
                x: 184
                width: root.width - 184
                height: 17
                y: root.height - 9 - height
                clip: true
                opacity: effect.gridVal
                Row {
                    id: keyBar
                    anchors.horizontalCenter: parent.horizontalCenter
                    spacing: 12
                    readonly property var focusHints: [
                        ["Tab", "next window"], ["1–9", "move to desktop"], ["0", "all desktops"], ["Enter", "go"],
                        ["Del", "remove here"], ["Ctrl W", "close all"], ["Esc", "back"]
                    ]
                    readonly property var hints: effect.focusedWindow ? focusHints : normalHints
                    readonly property var normalHints: [
                        ["↑↓", "projects"], ["→←", "desktops"], ["Tab", "windows"], ["", "drag move"], ["Ctrl", "+drag add"],
                        ["", "click go"], ["", "right-click all desks"], ["", "mid-click remove"], ["Ctrl", "+mid-click close all"],
                        ["Enter", "go"], ["F2", "rename"], ["Del", "delete"], ["Ctrl Z", "undo"], ["Esc", "close"]
                    ]
                    Repeater {
                        model: keyBar.hints
                        delegate: Row {
                            required property var modelData
                            spacing: 3
                            height: 17
                            Rectangle {
                                visible: modelData[0] !== ""
                                anchors.verticalCenter: parent.verticalCenter
                                width: kbdLabel.implicitWidth + 12
                                height: 10.5 + 6
                                radius: 4
                                color: Qt.rgba(1, 1, 1, 0.1)
                                Text {
                                    id: kbdLabel
                                    anchors.centerIn: parent
                                    font.family: "Noto Sans Mono"
                                    font.pointSize: 7.875
                                    font.weight: Font.DemiBold
                                    color: effect.mute
                                    text: modelData[0]
                                }
                            }
                            Text {
                                anchors.verticalCenter: parent.verticalCenter
                                font.family: "Noto Sans"
                                font.pointSize: 8.625
                                color: effect.faint
                                text: modelData[1]
                            }
                        }
                    }
                }
            }

            // Threads: faint for every linked window, solid for the hovered one.
            Canvas {
                id: threads
                anchors.fill: parent
                visible: root.stage >= root.cellSteps   // a full-screen canvas costs a long frame; the threads only show once the zoom has settled
                onVisibleChanged: if (visible) requestPaint()
                opacity: effect.zooming || root.sliding ? 0 : 1
                renderStrategy: Canvas.Immediate    // threaded would trail the zoom by a frame
                onPaint: {
                    const ctx = getContext("2d");
                    ctx.clearRect(0, 0, width, height);
                    if (effect.zooming || root.sliding || effect.gridVal <= 0 || effect.dragWindow) return;
                    const hw = effect.lit;
                    if (hw) { if (effect.linked(hw)) root.drawLinks(ctx, hw, 1); return; }
                    for (const w of Array.from(KWinComponents.Workspace.windows))
                        if (effect.boardWindow(w) && effect.linked(w)) root.drawLinks(ctx, w, 0.18);
                }
                Connections {
                    target: effect
                    function onZoomingChanged() { threads.requestPaint(); }
                    function onLitChanged() { threads.requestPaint(); }
                    function onPlacementChanged() { threads.requestPaint(); }
                    function onSelectedChanged() { threads.requestPaint(); }
                    function onDragWindowChanged() { threads.requestPaint(); }
                }
                // Outside changes (windows moved or resized elsewhere) still repaint; an unchanged board does not.
                property string sig: ""
                Timer {
                    interval: 250; repeat: true; running: effect.isOpen
                    onTriggered: {
                        const s = Array.from(KWinComponents.Workspace.windows, w => w.internalId + ":" + w.x + "," + w.y + "," + w.width + "," + w.height + ":" + effect.deskIds(w).join() + ":" + w.activities.join()).join("|");
                        if (s === threads.sig) return;
                        threads.sig = s;
                        threads.requestPaint();
                    }
                }
            }

            // root.land flies it into its new slot (or home).
            Item {
                id: ghost
                visible: root.ghostOn
                z: 50
                width: root.ghostW
                height: root.ghostH
                x: root.gx - width / 2
                y: root.gy - height / 2
                scale: root.gs
                rotation: root.gr
                opacity: root.gop
                transformOrigin: Item.Center
                Kirigami.ShadowedRectangle {
                    anchors.fill: parent
                    radius: 7
                    color: "black"
                    shadow.size: 60
                    shadow.yOffset: effect.dragWindow !== null ? 28 : 6
                    shadow.color: Qt.rgba(0, 0, 0, effect.dragWindow !== null ? 0.75 : 0.5)
                }
                Rectangle { id: ghostMask; visible: false; anchors.fill: parent; radius: 7; layer.enabled: true }
                Loader {
                    anchors.fill: parent
                    layer.enabled: true
                    layer.effect: MultiEffect { maskEnabled: true; maskSource: ghostMask }
                    active: root.ghostWindow !== null
                    sourceComponent: KWinComponents.WindowThumbnail { client: root.ghostWindow }
                }
                Rectangle {
                    anchors.fill: parent
                    anchors.margins: effect.dragWindow !== null ? -2 : -1.5
                    radius: 8
                    color: "transparent"
                    border.width: effect.dragWindow !== null ? 2 : 1.5
                    border.color: effect.dragWindow !== null ? effect.acc : Qt.rgba(1, 1, 1, 0.5)
                }
            }

            // Delete confirmation.
            Rectangle {
                id: deleteBox
                visible: effect.deleting !== ""
                anchors.centerIn: parent
                width: Kirigami.Units.gridUnit * 24
                height: deleteCol.implicitHeight + Kirigami.Units.largeSpacing * 2
                radius: Kirigami.Units.cornerRadius
                color: Kirigami.Theme.backgroundColor
                border.color: Kirigami.Theme.negativeTextColor
                readonly property var dests: KWinComponents.Workspace.activities.filter(a => a !== effect.deleting).concat(["close"])

                function handleKey(event) {
                    const i = dests.indexOf(effect.deleteDest);
                    if (event.key === Qt.Key_Down || event.key === Qt.Key_Up) {
                        effect.deleteDest = dests[(i + (event.key === Qt.Key_Down ? 1 : dests.length - 1)) % dests.length];
                    } else if (event.key === Qt.Key_Return || event.key === Qt.Key_Enter) {
                        effect.confirmDelete();
                    }
                    event.accepted = true;
                }
                MouseArea { anchors.fill: parent }

                ColumnLayout {
                    id: deleteCol
                    anchors.fill: parent
                    anchors.margins: Kirigami.Units.largeSpacing
                    Kirigami.Heading {
                        level: 3
                        Layout.fillWidth: true
                        wrapMode: Text.WordWrap
                        text: "Delete “" + effect.name(effect.deleting) + "”?"
                    }
                    PC3.Label {
                        Layout.fillWidth: true
                        wrapMode: Text.WordWrap
                        text: "Windows only in this project go to:"
                    }
                    Repeater {
                        model: effect.deleting ? deleteBox.dests : []
                        delegate: PC3.RadioButton {
                            required property string modelData
                            text: modelData === "close" ? "Close them" : effect.name(modelData)
                            checked: effect.deleteDest === modelData
                            focusPolicy: Qt.NoFocus
                            onClicked: effect.deleteDest = modelData
                        }
                    }
                    RowLayout {
                        Layout.alignment: Qt.AlignRight
                        PC3.Button { text: "Cancel (Esc)"; focusPolicy: Qt.NoFocus; onClicked: effect.deleting = "" }
                        PC3.Button { text: "Delete (Enter)"; icon.name: "edit-delete"; focusPolicy: Qt.NoFocus; onClicked: effect.confirmDelete() }
                    }
                }
            }

            // Notice with undo.
            Rectangle {
                visible: effect.notice !== ""
                anchors.horizontalCenter: parent.horizontalCenter
                anchors.bottom: parent.bottom
                anchors.bottomMargin: root.gap * 3
                width: noticeRow.implicitWidth + Kirigami.Units.largeSpacing * 2
                height: noticeRow.implicitHeight + Kirigami.Units.largeSpacing
                radius: Kirigami.Units.cornerRadius
                color: Kirigami.Theme.backgroundColor
                border.color: Qt.alpha(Kirigami.Theme.textColor, 0.25)
                Accessible.role: Accessible.AlertMessage
                Accessible.name: effect.notice
                RowLayout {
                    id: noticeRow
                    anchors.centerIn: parent
                    PC3.Label { text: effect.notice }
                    PC3.Button {
                        visible: effect.undoStack.length > 0
                        text: "Undo (Ctrl+Z)"
                        focusPolicy: Qt.NoFocus
                        onClicked: effect.undo()
                    }
                }
            }
        }
    }
}
