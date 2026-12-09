// Window rules the project board (modules/home/kde-switcher) relies on: windows
// on several desktops stay still during desktop slides, alwaysEverywhere classes
// and Meta+Shift+X put a window in every activity, and Chrome PiP keeps its
// framerate while its window is in another activity.
import QtQuick
import QtQuick.Window
import QtQml
import org.kde.kwin

Item {
    id: root

    // Window classes kept in every activity; default.nix fills this from its list.
    readonly property var alwaysEverywhere: []

    property var held: new Map()    // window -> its real desktops, while held still for a slide

    function osd(text) {
        osdCall.arguments = ["window-pin", text];
        osdCall.call();
    }

    // A list of every desktop becomes the flag, so the window is never held again.
    function setDesks(w, desks) {
        if (Workspace.desktops.every(d => desks.indexOf(d) !== -1)) w.onAllDesktops = true;
        else w.desktops = desks;
    }

    function inActivity(w, act) {
        return w.activities.length === 0 || w.activities.indexOf(act) !== -1;
    }

    // An empty activity list means "all activities".
    function keepEverywhere(w) {
        if (w.normalWindow && alwaysEverywhere.indexOf(w.resourceClass.toLowerCase()) !== -1)
            w.activities = [];
    }

    Component.onCompleted: {
        const windows = Workspace.windows;
        for (let i = 0; i < windows.length; i++) keepEverywhere(windows[i]);
        refreshPip();
    }

    ShortcutHandler {
        name: "ToggleAllActivities"
        text: "Window on all activities / this activity only"
        sequence: "Meta+Shift+X"
        onActivated: {
            const w = Workspace.activeWindow;
            if (!w || !w.normalWindow) return;   // app windows only, never shell parts
            const everywhere = w.activities.length === 0;
            w.activities = everywhere ? [Workspace.currentActivity] : [];
            root.osd((everywhere ? "This activity only · " : "All activities · ") + w.caption);
        }
    }

    DBusCall {
        id: osdCall
        service: "org.kde.plasmashell"
        path: "/org/kde/osdService"
        dbusInterface: "org.kde.osdService"
        method: "showText"
    }

    Connections {
        target: Workspace
        function onCurrentDesktopChanged(previous) {
            const desk = Workspace.currentDesktop;
            // A window still held from the previous switch must not show on a
            // desktop it isn't on: give it its own list back before this slide.
            for (const [w, desks] of root.held) {
                if (desks.indexOf(desk) !== -1) continue;
                root.setDesks(w, desks);
                root.held.delete(w);
            }
            // KWin's slide only keeps "all desktops" windows still; a window on both
            // the old and new desktop would slide out and back in. Flag it as all
            // desktops for the animation, then restore its list (holdTimer).
            const windows = Workspace.windows; // QML API: a list property, not windowList()
            for (let i = 0; i < windows.length; i++) {
                const w = windows[i];
                if (!w.normalWindow || w.onAllDesktops || root.held.has(w)) continue;
                if (w.desktops.indexOf(previous) === -1 || w.desktops.indexOf(desk) === -1) continue;
                root.held.set(w, Array.from(w.desktops));
                w.onAllDesktops = true;
            }
            holdTimer.restart();
        }
        function onWindowAdded(w) {
            root.keepEverywhere(w);
            hideKeep.restart();
        }
        function onWindowRemoved(w) {
            root.held.delete(w);
            hideKeep.restart();
        }
    }

    // Outlasts the slide animation; restarted on each switch so rapid switches
    // keep held windows still until the last one settles.
    Timer {
        id: holdTimer
        interval: 1000
        onTriggered: {
            for (const [w, desks] of root.held) root.setDesks(w, desks);
            root.held.clear();
        }
    }

    // A 3-finger swipe slides desktops while the fingers move, but currentDesktopChanged
    // only fires on release: hold the windows on both this desktop and the one swiped
    // toward from the first move. Fingers left = desktop on the right (content follows).
    function preHold(dx, dy) {
        const ds = Array.from(Workspace.desktops), cw = Workspace.desktopGridWidth;
        const cur = Workspace.currentDesktop, i = ds.indexOf(cur);
        const col = i % cw + dx, j = (Math.floor(i / cw) + dy) * cw + col;
        if (col < 0 || col >= cw || j < 0 || j >= ds.length) return;   // shortcut: no wrap-around, KWin's default
        const to = ds[j];
        for (const w of Array.from(Workspace.windows)) {
            if (!w.normalWindow || w.onAllDesktops || held.has(w)) continue;
            if (w.desktops.indexOf(cur) === -1 || w.desktops.indexOf(to) === -1) continue;
            held.set(w, Array.from(w.desktops));
            w.onAllDesktops = true;
        }
        holdTimer.stop();   // a slow swipe must not be restored mid-way
    }
    component HoldSwipe: SwipeGestureHandler {
        property int dx
        property int dy
        property bool started: false
        fingerCount: 3
        deviceType: SwipeGestureHandler.Device.Touchpad
        onProgressChanged: if (!started && progress > 0) { started = true; root.preHold(dx, dy); }
        onActivated: { started = false; holdTimer.restart(); }
        onCancelled: { started = false; holdTimer.restart(); }
    }
    HoldSwipe { direction: SwipeGestureHandler.Direction.Left; dx: 1 }
    HoldSwipe { direction: SwipeGestureHandler.Direction.Right; dx: -1 }
    HoldSwipe { direction: SwipeGestureHandler.Direction.Up; dy: 1 }
    HoldSwipe { direction: SwipeGestureHandler.Direction.Down; dy: -1 }

    // Chrome on Wayland draws only when KWin reports its last frame shown, and a window in
    // another activity is never shown: its tab's picture-in-picture stutters. While a PiP is
    // open, a 1 px near-transparent thumbnail of each hidden Chrome window keeps it shown.
    readonly property string keepTitle: "kwin-carry pip keep-alive"
    // The keep-alive thumbnails are windows too: out of the taskbar, Alt+Tab and the project
    // board. Swept a moment after a window appears, as its title arrives after windowAdded.
    Timer {
        id: hideKeep
        interval: 200
        onTriggered: {
            for (const w of Array.from(Workspace.windows))
                if (w.caption === root.keepTitle && !w.skipTaskbar) w.skipTaskbar = w.skipSwitcher = w.skipPager = true;
            root.refreshPip();
        }
    }
    // Workspace.windows has no change signal, so a binding on it never updates after load:
    // refresh by hand, on the same delayed sweep (window added or removed, title arrived).
    property bool pipOpen: false
    property var chromes: []    // Chrome windows other than the PiP, each gets a keep-alive
    function refreshPip() {
        const ws = Array.from(Workspace.windows);
        pipOpen = ws.some(w => w.caption === "Picture-in-picture");
        const cs = ws.filter(w => w.normalWindow && w.caption !== "Picture-in-picture"
                                  && String(w.resourceClass).toLowerCase().indexOf("chrome") !== -1);
        // Reassign only on a real change: a new model rebuilds every keep-alive window.
        if (cs.length !== chromes.length || cs.some((w, i) => w !== chromes[i])) chromes = cs;
    }
    Instantiator {
        model: root.chromes
        delegate: Window {
            id: keep
            title: root.keepTitle
            required property var modelData
            flags: Qt.BypassWindowManagerHint | Qt.FramelessWindowHint
                   | Qt.WindowTransparentForInput | Qt.WindowDoesNotAcceptFocus
            color: "transparent"
            x: 0
            y: 0
            width: 1
            height: 1
            visible: root.pipOpen && !root.inActivity(modelData, Workspace.currentActivity)
            WindowThumbnail { anchors.fill: parent; client: keep.modelData; opacity: 0.01 }
        }
    }
}
