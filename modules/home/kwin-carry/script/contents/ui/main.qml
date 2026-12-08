// Carry mode: a carried window sits on all desktops (so desktop switches leave
// it fixed, like "show on all desktops"); when carry ends it keeps only the
// desktops visited meanwhile. Carried windows get an accent outline; toggling
// shows a Plasma OSD.
import QtQuick
import QtQuick.Window
import QtQml
import org.kde.kwin
import org.kde.kirigami as Kirigami

Item {
    id: root

    // Window classes kept in every activity; default.nix fills this from its list.
    readonly property var alwaysEverywhere: []

    property var carried: []
    property var visited: new Map() // carried window -> desktops visited while carried
    property var held: new Map()    // window -> its real desktops, while held still for a slide

    // The window's own desktops, as a copy (w.desktops is a live view that empties
    // once onAllDesktops is set). Takes the window out of a slide hold.
    function ownDesktops(w) {
        const desks = held.has(w) ? held.get(w)
                    : Array.from(w.onAllDesktops ? Workspace.desktops : w.desktops);
        held.delete(w);
        return desks;
    }

    function startCarry(w) {
        const desks = ownDesktops(w);
        visited.set(w, desks.indexOf(Workspace.currentDesktop) !== -1
                       ? desks : desks.concat([Workspace.currentDesktop]));
        w.onAllDesktops = true;
        carried = carried.concat([w]);
    }

    function stopCarry(w) {
        const v = visited.get(w);
        // Visited every desktop: keep the "all desktops" flag rather than a fixed list.
        if (Workspace.desktops.every(d => v.indexOf(d) !== -1)) w.onAllDesktops = true;
        else w.desktops = v;
        visited.delete(w);
        carried = carried.filter(x => x !== w);
    }

    // Only app windows: never the desktop background, panels or other shell parts.
    function carriable(w) {
        return w && w.normalWindow;
    }

    function osd(text) {
        osdCall.arguments = ["window-pin", text];
        osdCall.call();
    }

    // A list of every desktop becomes the flag, so the window is never held again.
    function setDesks(w, desks) {
        if (Workspace.desktops.every(d => desks.indexOf(d) !== -1)) w.onAllDesktops = true;
        else w.desktops = desks;
    }

    function onDesktop(w, desk) {
        return w.onAllDesktops || w.desktops.indexOf(desk) !== -1;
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
    }

    ShortcutHandler {
        name: "ToggleAllActivities"
        text: "Window on all activities / this activity only"
        sequence: "Meta+Shift+X"
        onActivated: {
            const w = Workspace.activeWindow;
            if (!root.carriable(w)) return;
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

    ShortcutHandler {
        name: "PinCarry"
        text: "Carry window across desktops"
        sequence: "Meta+Y"
        onActivated: {
            const w = Workspace.activeWindow;
            if (!root.carriable(w)) return;
            if (root.carried.indexOf(w) !== -1) {
                root.stopCarry(w);
                root.osd("Carry off · " + w.caption);
            } else {
                root.startCarry(w);
                root.osd("Carrying · " + w.caption);
            }
        }
    }

    ShortcutHandler {
        name: "PinDrop"
        text: "Remove window from this desktop"
        sequence: "Meta+Shift+Y"
        onActivated: {
            const w = Workspace.activeWindow;
            if (!root.carriable(w)) return;
            if (root.carried.indexOf(w) !== -1) root.stopCarry(w); // dropping ends carry
            const cur = root.ownDesktops(w);
            const next = cur.filter(d => d !== Workspace.currentDesktop);
            if (!next.length) { w.desktops = cur; return; } // never leave a window on zero desktops
            w.desktops = next;
            root.osd("Removed from this desktop · " + w.caption);
        }
    }

    Connections {
        target: Workspace
        function onCurrentDesktopChanged(previous) {
            const desk = Workspace.currentDesktop;
            for (const w of root.carried) {
                const v = root.visited.get(w);
                if (v.indexOf(desk) === -1) root.visited.set(w, v.concat([desk]));
            }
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
            if (root.carried.indexOf(w) === -1) return;
            root.visited.delete(w);
            root.carried = root.carried.filter(x => x !== w);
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
        }
    }
    readonly property bool pipOpen: Array.from(Workspace.windows).some(w => w.caption === "Picture-in-picture")
    Instantiator {
        model: Workspace.windows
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
            visible: root.pipOpen && modelData.normalWindow && modelData.caption !== "Picture-in-picture"
                     && modelData.resourceClass.toLowerCase().indexOf("chrome") !== -1
                     && !root.inActivity(modelData, Workspace.currentActivity)
            WindowThumbnail { anchors.fill: parent; client: keep.modelData; opacity: 0.01 }
        }
    }

    // One click-through outline per carried window, drawn like KWin's tile outline.
    Instantiator {
        model: root.carried
        delegate: Window {
            required property var modelData

            flags: Qt.BypassWindowManagerHint | Qt.FramelessWindowHint
                   | Qt.WindowTransparentForInput | Qt.WindowDoesNotAcceptFocus
            color: "transparent"
            x: modelData.frameGeometry.x
            y: modelData.frameGeometry.y
            width: modelData.frameGeometry.width
            height: modelData.frameGeometry.height
            visible: !modelData.minimized && root.onDesktop(modelData, Workspace.currentDesktop)
                     && root.inActivity(modelData, Workspace.currentActivity)

            Rectangle {
                anchors.fill: parent
                color: "transparent"
                radius: 4
                border.width: 3
                border.color: Kirigami.Theme.highlightColor
            }
        }
    }
}
