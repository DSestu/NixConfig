// Window rules the project board (modules/home/kde-switcher) relies on:
// alwaysEverywhere classes and Meta+Shift+X put a window in every activity, and
// Chrome PiP keeps its framerate while its window is in another activity.
// Never change a window's desktops here, even briefly: the board saves them on a
// project switch and Krohnkite tiles by them, so a temporary value sticks.
import QtQuick
import QtQuick.Window
import QtQml
import org.kde.kwin

Item {
    id: root

    // Window classes kept in every activity; default.nix fills this from its list.
    readonly property var alwaysEverywhere: []

    function osd(text) {
        osdCall.arguments = ["window-pin", text];
        osdCall.call();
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
        function onWindowAdded(w) {
            root.keepEverywhere(w);
            hideKeep.restart();
        }
        function onWindowRemoved() { hideKeep.restart(); }
    }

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
