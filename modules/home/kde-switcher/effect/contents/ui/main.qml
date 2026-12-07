// Project board: one full-screen view of every project (Plasma activity).
// Left: projects (search, create, rename, delete). Middle: the selected
// project's desktops with live window thumbnails. Right: the selected window and
// the projects it shows in. Dragging a window over projects adds each one.
import QtQuick
import QtQuick.Layouts
import org.kde.kirigami as Kirigami
import org.kde.kwin as KWinComponents
import org.kde.plasma.components as PC3

KWinComponents.SceneEffect {
    id: effect

    // default.nix fills this with modules/home/kde-activities/copy-desktop.js.
    readonly property string copyScript: ""

    property var names: ({})              // activity id -> name
    property string selected: ""          // project shown in the grid
    property var selectedWindow: null
    property string query: ""
    property int railIndex: 0
    property string renaming: ""          // project id being renamed
    property string deleting: ""          // project id waiting for confirmation
    property string deleteDest: ""        // project id, or "close"
    property string previousActivity: ""
    property string lastActivity: KWinComponents.Workspace.currentActivity
    property string boardScreen: ""
    property var undoStack: []
    property string notice: ""
    property bool windowFocus: false      // keyboard in the window panel

    // Drag state (thumbnail onto the project rail).
    property var dragWindow: null
    property var picked: []               // projects swept over (added)
    property string hoverRow: ""
    property point dragPos
    property bool overTray: false
    property bool dragAlt: false

    function name(id) { return names[id] !== undefined ? names[id] : "…"; }
    function shown(w, id) { return w.activities.length === 0 || w.activities.indexOf(id) !== -1; }
    function boardWindow(w) { return w && w.normalWindow && !w.skipTaskbar; }
    function windowsIn(id) {
        return Array.from(KWinComponents.Workspace.windows).filter(w => boardWindow(w) && shown(w, id));
    }

    function rows() {
        const q = query.trim().toLowerCase();
        const ids = KWinComponents.Workspace.activities.filter(id => name(id).toLowerCase().indexOf(q) !== -1);
        const out = ids.map(id => ({ id: id, create: false }));
        if (q && !KWinComponents.Workspace.activities.some(id => name(id).trim().toLowerCase() === q))
            out.push({ id: "", create: true });
        return out;
    }

    function open(withWindow) {
        refreshNames();
        query = "";
        renaming = "";
        deleting = "";
        notice = "";
        undoStack = [];
        selected = KWinComponents.Workspace.currentActivity;
        const w = KWinComponents.Workspace.activeWindow;
        selectedWindow = withWindow && boardWindow(w) ? w : null;
        windowFocus = selectedWindow !== null;
        railIndex = Math.max(0, KWinComponents.Workspace.activities.indexOf(selected));
        boardScreen = KWinComponents.Workspace.activeScreen ? KWinComponents.Workspace.activeScreen.name : "";
        visible = true;
    }
    function close() {
        cancelDrag();
        visible = false;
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
    function refreshNames() {
        for (const id of KWinComponents.Workspace.activities)
            am("ActivityName", [id], r => { const n = Object.assign({}, names); n[id] = r[0]; names = n; });
    }

    function say(text) { notice = text; noticeTimer.restart(); }
    Timer { id: noticeTimer; interval: 6000; onTriggered: effect.notice = "" }

    // --- Project actions ---------------------------------------------------
    function switchTo(id, desktop, window) {
        close();
        KWinComponents.Workspace.currentActivity = id;
        if (desktop) KWinComponents.Workspace.currentDesktop = desktop;
        if (window) KWinComponents.Workspace.activeWindow = window;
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
    function setActivities(w, list, text) {
        remember(w);
        w.activities = list;
        say(text);
    }
    function remember(w) {
        undoStack = undoStack.concat([{ window: w, activities: Array.from(w.activities), desktops: Array.from(w.desktops) }]);
    }
    function projectList(w) {
        return w.activities.length === 0 ? "every project" : w.activities.map(name).join(", ");
    }
    function toggleIn(w, id) {
        if (!id) return;
        if (w.activities.length === 0) {
            setActivities(w, KWinComponents.Workspace.activities.filter(a => a !== id), w.caption + " left " + name(id));
            return;
        }
        const has = w.activities.indexOf(id) !== -1;
        if (has && w.activities.length === 1) { say("A window stays in at least one project"); return; }
        const list = has ? w.activities.filter(a => a !== id) : w.activities.concat([id]);
        setActivities(w, list, w.caption + (has ? " left " : " now also in ") + name(id));
    }
    function toggleEverywhere(w) {
        const every = w.activities.length === 0;
        setActivities(w, every ? [KWinComponents.Workspace.currentActivity] : [], w.caption + (every ? ": this project only" : ": every project"));
    }
    function undo() {
        if (!undoStack.length) { say("Nothing to undo"); return; }
        const last = undoStack[undoStack.length - 1];
        undoStack = undoStack.slice(0, -1);
        if (Array.from(KWinComponents.Workspace.windows).indexOf(last.window) === -1) { say("That window is closed"); return; }
        last.window.activities = last.activities;
        if (last.desktops.length) last.window.desktops = last.desktops;
        say("Undone · " + last.window.caption + " back in " + projectList(last.window));
    }

    // --- Drag --------------------------------------------------------------
    function startDrag(w, pos) {
        dragWindow = w;
        selectedWindow = w;
        picked = [];
        hoverRow = "";
        dragPos = pos;
        overTray = false;
    }
    // Sweep: entering a project row adds it; entering it again removes it.
    function hover(id) {
        // Gaps between rows ("") don't count as leaving one, so jitter can't un-add it.
        if (!id || id === hoverRow) return;
        hoverRow = id;
        if (!dragWindow || dragWindow.activities.indexOf(id) !== -1 && !dragAlt) return;
        picked = picked.indexOf(id) !== -1 ? picked.filter(p => p !== id) : picked.concat([id]);
    }
    function drop(alt) {
        const w = dragWindow;
        const list = picked;
        cancelDrag();
        if (!w || !list.length) return;
        // Add, never drop what the window is in; Alt moves instead.
        const base = w.activities.length === 0 ? [] : w.activities;
        const next = alt ? list : Array.from(new Set(base.concat(list)));
        if (!alt && base.length === 0) { say(w.caption + " is already in every project"); return; }
        setActivities(w, next, w.caption + " now shows in " + next.map(name).join(", "));
    }
    function dropOnDesktop(desktop) {
        const w = dragWindow;
        cancelDrag();
        if (!w) return;
        remember(w);
        if (!shown(w, selected)) w.activities = w.activities.concat([selected]);
        w.desktops = [desktop];
        say(w.caption + " now on " + desktop.name + " in " + name(selected));
    }
    function cancelDrag() {
        dragWindow = null;
        picked = [];
        hoverRow = "";
        overTray = false;
    }

    Connections {
        target: KWinComponents.Workspace
        function onCurrentActivityChanged(id) {
            effect.previousActivity = effect.lastActivity;
            effect.lastActivity = id;
        }
        function onActivitiesChanged() { effect.refreshNames(); }
    }

    KWinComponents.ShortcutHandler {
        name: "Project Board"
        text: "Project board: switch, create, organize projects"
        sequence: "Meta+Space"
        onActivated: effect.visible ? effect.close() : effect.open(false)
    }
    KWinComponents.ShortcutHandler {
        name: "Project Board Window"
        text: "Project board with the focused window selected"
        sequence: "Meta+Shift+Space"
        onActivated: effect.visible ? effect.close() : effect.open(true)
    }

    delegate: FocusScope {
        id: view
        focus: true
        readonly property bool primary: KWinComponents.SceneView.screen.name === effect.boardScreen
        Kirigami.Theme.colorSet: Kirigami.Theme.View
        Kirigami.Theme.inherit: false

        Rectangle {
            anchors.fill: parent
            color: Qt.alpha(Kirigami.Theme.backgroundColor, 0.96)
        }
        // A click outside the panels closes the board.
        MouseArea {
            anchors.fill: parent
            onClicked: effect.close()
        }
        Loader {
            anchors.fill: parent
            active: view.primary
            focus: true
            sourceComponent: board
        }
    }

    Component {
        id: board

        FocusScope {
            id: root
            focus: true
            readonly property var screenGeo: KWinComponents.Workspace.virtualScreenGeometry
            readonly property var projectRows: { effect.names; effect.query; KWinComponents.Workspace.activities; return effect.rows(); }
            readonly property real gap: Kirigami.Units.gridUnit

            // The search field calls this first (a TextField would otherwise eat
            // Delete and Ctrl+Z); keys nothing focused takes come here directly.
            Keys.onPressed: event => root.handleKey(event)
            function handleKey(event) {
                const rowsNow = root.projectRows;
                if (event.key === Qt.Key_Escape) {
                    if (effect.dragWindow) effect.cancelDrag();
                    else if (effect.deleting) effect.deleting = "";
                    else if (effect.renaming) effect.renaming = "";
                    else effect.close();
                    event.accepted = true;
                } else if (event.key === Qt.Key_Z && (event.modifiers & Qt.ControlModifier)) {
                    effect.undo();
                    event.accepted = true;
                } else if (effect.deleting) {
                    deleteBox.handleKey(event);
                } else if (effect.renaming) {
                    return;
                } else if (event.key === Qt.Key_Tab || event.key === Qt.Key_Backtab) {
                    effect.windowFocus = !effect.windowFocus && effect.selectedWindow !== null;
                    event.accepted = true;
                } else if (effect.windowFocus) {
                    windowPanel.handleKey(event);
                } else if (event.key === Qt.Key_Down || event.key === Qt.Key_Up) {
                    const n = rowsNow.length;
                    if (n) {
                        effect.railIndex = (effect.railIndex + (event.key === Qt.Key_Down ? 1 : n - 1)) % n;
                        if (!rowsNow[effect.railIndex].create) effect.selected = rowsNow[effect.railIndex].id;
                    }
                    event.accepted = true;
                } else if (event.key === Qt.Key_Return || event.key === Qt.Key_Enter) {
                    const row = rowsNow[Math.min(effect.railIndex, rowsNow.length - 1)];
                    if (row) row.create ? effect.create(effect.query) : effect.switchTo(row.id);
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

            // Swallow clicks on the board so only the dimmed margin closes it.
            MouseArea {
                anchors.fill: layout
                onClicked: {}
            }

            RowLayout {
                id: layout
                anchors.fill: parent
                anchors.margins: root.gap * 2
                spacing: root.gap

                // --- Projects rail / drop tray ----------------------------
                Rectangle {
                    id: rail
                    Layout.preferredWidth: Kirigami.Units.gridUnit * 16
                    Layout.fillHeight: true
                    radius: Kirigami.Units.cornerRadius
                    color: effect.dragWindow ? Qt.alpha(Kirigami.Theme.highlightColor, 0.12) : Kirigami.Theme.alternateBackgroundColor
                    border.width: effect.dragWindow ? 2 : 1
                    border.color: effect.dragWindow ? Kirigami.Theme.highlightColor : Qt.alpha(Kirigami.Theme.textColor, 0.15)

                    ColumnLayout {
                        anchors.fill: parent
                        anchors.margins: Kirigami.Units.largeSpacing
                        spacing: Kirigami.Units.smallSpacing

                        PC3.Label {
                            visible: effect.dragWindow !== null
                            Layout.fillWidth: true
                            wrapMode: Text.WordWrap
                            text: "Sweep over projects to add them · release here to apply · Alt+release moves · Esc cancels"
                        }
                        PC3.TextField {
                            id: search
                            visible: effect.dragWindow === null
                            Layout.fillWidth: true
                            focus: !effect.windowFocus && !effect.renaming
                            placeholderText: "Find or create a project…"
                            text: effect.query
                            onTextChanged: { effect.query = text; effect.railIndex = 0; }
                            Keys.onPressed: event => root.handleKey(event)
                            Accessible.name: "Find or create a project"
                            Accessible.description: {
                                const r = root.projectRows[effect.railIndex];
                                return !r ? "" : r.create ? "Enter creates " + effect.query.trim() : "Enter switches to " + effect.name(r.id);
                            }
                        }

                        ListView {
                            id: railList
                            Layout.fillWidth: true
                            Layout.fillHeight: true
                            clip: true
                            spacing: Kirigami.Units.smallSpacing
                            model: root.projectRows
                            currentIndex: effect.railIndex
                            Accessible.role: Accessible.List
                            Accessible.name: "Projects"

                            delegate: Rectangle {
                                id: row
                                required property var modelData
                                required property int index
                                readonly property string pid: modelData.id
                                readonly property bool here: !modelData.create && pid === KWinComponents.Workspace.currentActivity
                                readonly property bool inIt: effect.dragWindow !== null && !modelData.create && effect.shown(effect.dragWindow, pid)
                                readonly property bool added: effect.picked.indexOf(pid) !== -1
                                width: railList.width
                                height: effect.dragWindow ? Kirigami.Units.gridUnit * 3.5 : Kirigami.Units.gridUnit * 2.2
                                radius: Kirigami.Units.cornerRadius
                                color: added ? Qt.alpha(Kirigami.Theme.highlightColor, 0.35)
                                     : (index === effect.railIndex && !effect.dragWindow) ? Qt.alpha(Kirigami.Theme.highlightColor, 0.25)
                                     : pid === effect.selected && !effect.dragWindow ? Qt.alpha(Kirigami.Theme.textColor, 0.06) : "transparent"
                                border.width: effect.dragWindow && effect.hoverRow === pid ? 2 : effect.dragWindow ? 1 : 0
                                border.color: effect.dragWindow && effect.hoverRow === pid ? Kirigami.Theme.highlightColor : Qt.alpha(Kirigami.Theme.textColor, 0.2)
                                Accessible.role: Accessible.ListItem
                                Accessible.name: modelData.create ? "Create " + effect.query.trim()
                                               : effect.name(pid) + (here ? ", current project" : "") + ", " + effect.windowsIn(pid).length + " windows"

                                RowLayout {
                                    anchors.fill: parent
                                    anchors.leftMargin: Kirigami.Units.largeSpacing
                                    anchors.rightMargin: Kirigami.Units.smallSpacing
                                    spacing: Kirigami.Units.smallSpacing
                                    visible: effect.renaming !== row.pid || row.modelData.create

                                    Kirigami.Icon {
                                        source: row.modelData.create ? "list-add" : row.here ? "go-next" : "activities"
                                        implicitWidth: Kirigami.Units.iconSizes.small
                                        implicitHeight: implicitWidth
                                    }
                                    PC3.Label {
                                        Layout.fillWidth: true
                                        elide: Text.ElideRight
                                        font.bold: row.here
                                        text: row.modelData.create ? "Create “" + effect.query.trim() + "”" : effect.name(row.pid)
                                    }
                                    PC3.Label {
                                        visible: !row.modelData.create
                                        opacity: 0.7
                                        text: effect.dragWindow
                                            ? (row.inIt && !effect.dragAlt ? "already here" : row.added ? "+ added" : "")
                                            : String(effect.windowsIn(row.pid).length)
                                    }
                                    PC3.ToolButton {
                                        visible: !row.modelData.create && !effect.dragWindow && row.index === effect.railIndex
                                        icon.name: "edit-rename"
                                        display: PC3.AbstractButton.IconOnly
                                        text: "Rename (F2)"
                                        PC3.ToolTip.text: text
                                        PC3.ToolTip.visible: hovered
                                        onClicked: effect.renaming = row.pid
                                    }
                                    PC3.ToolButton {
                                        visible: !row.modelData.create && !effect.dragWindow && row.index === effect.railIndex
                                        icon.name: "edit-delete"
                                        display: PC3.AbstractButton.IconOnly
                                        text: "Delete (Del)"
                                        PC3.ToolTip.text: text
                                        PC3.ToolTip.visible: hovered
                                        onClicked: effect.askDelete(row.pid)
                                    }
                                }

                                PC3.TextField {
                                    anchors.fill: parent
                                    visible: effect.renaming === row.pid && !row.modelData.create
                                    focus: visible
                                    text: effect.name(row.pid)
                                    Accessible.name: "New name for " + effect.name(row.pid)
                                    onVisibleChanged: if (visible) { forceActiveFocus(); selectAll(); }
                                    // Accept Enter here, or it reaches the board and switches project.
                                    Keys.onReturnPressed: event => { effect.rename(row.pid, text); event.accepted = true; }
                                    Keys.onEnterPressed: event => { effect.rename(row.pid, text); event.accepted = true; }
                                }

                                MouseArea {
                                    anchors.fill: parent
                                    z: -1
                                    acceptedButtons: Qt.LeftButton
                                    onClicked: {
                                        effect.railIndex = row.index;
                                        if (row.modelData.create) effect.create(effect.query);
                                        else effect.selected = row.pid;
                                    }
                                    onDoubleClicked: if (!row.modelData.create) effect.switchTo(row.pid)
                                }
                            }
                        }
                    }
                }

                // --- Desktop grid of the selected project ----------------
                ColumnLayout {
                    Layout.fillWidth: true
                    Layout.fillHeight: true
                    spacing: Kirigami.Units.smallSpacing

                    RowLayout {
                        Kirigami.Heading {
                            level: 2
                            text: effect.name(effect.selected)
                        }
                        PC3.Label {
                            opacity: 0.7
                            text: effect.selected === KWinComponents.Workspace.currentActivity
                                  ? "current project · " + (KWinComponents.Workspace.currentDesktop ? KWinComponents.Workspace.currentDesktop.name : "")
                                  : "click a desktop to go there · double-click a window to focus it"
                        }
                    }

                    GridLayout {
                        id: grid
                        Layout.fillWidth: true
                        Layout.fillHeight: true
                        columns: Math.max(1, KWinComponents.Workspace.desktopGridWidth)
                        rowSpacing: Kirigami.Units.smallSpacing
                        columnSpacing: Kirigami.Units.smallSpacing

                        Repeater {
                            model: KWinComponents.Workspace.desktops
                            delegate: Rectangle {
                                id: cell
                                required property var modelData
                                readonly property bool current: modelData === KWinComponents.Workspace.currentDesktop
                                                               && effect.selected === KWinComponents.Workspace.currentActivity
                                readonly property real sx: mini.width / root.screenGeo.width
                                readonly property real sy: mini.height / root.screenGeo.height
                                Layout.fillWidth: true
                                Layout.fillHeight: true
                                clip: true
                                radius: Kirigami.Units.cornerRadius
                                color: Kirigami.Theme.alternateBackgroundColor
                                border.width: current || dropArea.containsDrag ? 2 : 1
                                border.color: current || dropHover.hovered ? Kirigami.Theme.highlightColor : Qt.alpha(Kirigami.Theme.textColor, 0.15)
                                Accessible.role: Accessible.Button
                                Accessible.name: "Desktop " + modelData.name + " in " + effect.name(effect.selected)

                                // The desktop at its real aspect ratio, centred in the cell.
                                Item {
                                    id: mini
                                    readonly property real aspect: root.screenGeo.width / root.screenGeo.height
                                    width: Math.min(cell.width, cell.height * aspect)
                                    height: width / aspect
                                    anchors.centerIn: parent
                                KWinComponents.DesktopBackground {
                                    anchors.fill: parent
                                    activity: effect.selected
                                    desktop: cell.modelData
                                    outputName: effect.boardScreen
                                    opacity: 0.6
                                }
                                MouseArea {
                                    anchors.fill: parent
                                    onClicked: effect.switchTo(effect.selected, cell.modelData)
                                }
                                HoverHandler { id: dropHover; enabled: effect.dragWindow !== null }
                                Item { id: dropArea; property bool containsDrag: dropHover.hovered && effect.dragWindow !== null }

                                Repeater {
                                    model: KWinComponents.WindowFilterModel {
                                        activity: effect.selected
                                        desktop: cell.modelData
                                        minimizedWindows: true
                                        windowType: KWinComponents.WindowFilterModel.Normal | KWinComponents.WindowFilterModel.Dialog
                                        windowModel: KWinComponents.WindowModel {}
                                    }
                                    delegate: Item {
                                        id: thumb
                                        required property var window
                                        visible: !window.skipTaskbar
                                        x: (window.x - root.screenGeo.x) * cell.sx
                                        y: (window.y - root.screenGeo.y) * cell.sy
                                        width: window.width * cell.sx
                                        height: window.height * cell.sy
                                        opacity: effect.dragWindow === window ? 0.35 : window.minimized ? 0.5 : 1
                                        Accessible.role: Accessible.Button
                                        Accessible.name: window.caption

                                        KWinComponents.WindowThumbnail {
                                            anchors.fill: parent
                                            client: thumb.window
                                        }
                                        Rectangle {
                                            anchors.fill: parent
                                            color: "transparent"
                                            border.width: 2
                                            border.color: Kirigami.Theme.highlightColor
                                            visible: effect.selectedWindow === thumb.window
                                        }
                                        Kirigami.Icon {
                                            anchors.left: parent.left
                                            anchors.bottom: parent.bottom
                                            anchors.margins: Kirigami.Units.smallSpacing
                                            width: Kirigami.Units.iconSizes.small
                                            height: width
                                            source: thumb.window.icon
                                        }
                                        MouseArea {
                                            anchors.fill: parent
                                            property point pressAt
                                            preventStealing: true
                                            onPressed: mouse => pressAt = Qt.point(mouse.x, mouse.y)
                                            onPositionChanged: mouse => {
                                                const p = mapToItem(root, mouse.x, mouse.y);
                                                if (!effect.dragWindow && Math.hypot(mouse.x - pressAt.x, mouse.y - pressAt.y) > 8)
                                                    effect.startDrag(thumb.window, p);
                                                if (!effect.dragWindow) return;
                                                effect.dragPos = p;
                                                effect.dragAlt = (mouse.modifiers & Qt.AltModifier) !== 0;
                                                const r = rail.mapFromItem(root, p.x, p.y);
                                                effect.overTray = r.x >= 0 && r.y >= 0 && r.x <= rail.width && r.y <= rail.height;
                                                const l = railList.mapFromItem(root, p.x, p.y);
                                                const item = effect.overTray ? railList.itemAt(l.x + railList.contentX, l.y + railList.contentY) : null;
                                                effect.hover(item && !item.modelData.create ? item.pid : "");
                                            }
                                            onReleased: mouse => {
                                                if (!effect.dragWindow) return;
                                                const alt = (mouse.modifiers & Qt.AltModifier) !== 0;
                                                if (effect.overTray) { effect.drop(alt); return; }
                                                const g = grid.mapFromItem(root, effect.dragPos.x, effect.dragPos.y);
                                                const target = grid.childAt(g.x, g.y);
                                                if (target && target.modelData) effect.dropOnDesktop(target.modelData);
                                                else effect.cancelDrag();
                                            }
                                            onClicked: effect.selectedWindow = thumb.window
                                            onDoubleClicked: effect.switchTo(effect.selected, cell.modelData, thumb.window)
                                        }
                                    }
                                }
                                }
                                PC3.Label {
                                    anchors.right: parent.right
                                    anchors.bottom: parent.bottom
                                    anchors.margins: Kirigami.Units.smallSpacing
                                    opacity: 0.7
                                    text: cell.modelData.name
                                }
                            }
                        }
                    }
                }

                // --- Selected window ---------------------------------------
                Rectangle {
                    id: windowPanel
                    Layout.preferredWidth: Kirigami.Units.gridUnit * 15
                    Layout.fillHeight: true
                    radius: Kirigami.Units.cornerRadius
                    color: Kirigami.Theme.alternateBackgroundColor
                    border.width: effect.windowFocus ? 2 : 1
                    border.color: effect.windowFocus ? Kirigami.Theme.highlightColor : Qt.alpha(Kirigami.Theme.textColor, 0.15)
                    property int index: 0
                    readonly property var choices: KWinComponents.Workspace.activities.concat(["*"])

                    function handleKey(event) {
                        const w = effect.selectedWindow;
                        if (!w) return;
                        const n = choices.length;
                        index = Math.min(index, n - 1);
                        if (event.key === Qt.Key_Down || event.key === Qt.Key_Up) {
                            index = (index + (event.key === Qt.Key_Down ? 1 : n - 1)) % n;
                            event.accepted = true;
                        } else if (event.key === Qt.Key_Space || event.key === Qt.Key_Return || event.key === Qt.Key_Enter) {
                            const c = choices[index];
                            c === "*" ? effect.toggleEverywhere(w) : effect.toggleIn(w, c);
                            event.accepted = true;
                        }
                    }

                    ColumnLayout {
                        anchors.fill: parent
                        anchors.margins: Kirigami.Units.largeSpacing
                        spacing: Kirigami.Units.smallSpacing

                        PC3.Label {
                            opacity: 0.7
                            text: "Window"
                        }
                        RowLayout {
                            visible: effect.selectedWindow !== null
                            Kirigami.Icon {
                                source: effect.selectedWindow ? effect.selectedWindow.icon : ""
                                implicitWidth: Kirigami.Units.iconSizes.medium
                                implicitHeight: implicitWidth
                            }
                            PC3.Label {
                                Layout.fillWidth: true
                                wrapMode: Text.Wrap
                                maximumLineCount: 2
                                elide: Text.ElideRight
                                font.bold: true
                                text: effect.selectedWindow ? effect.selectedWindow.caption : ""
                            }
                        }
                        PC3.Label {
                            visible: effect.selectedWindow === null
                            Layout.fillWidth: true
                            wrapMode: Text.WordWrap
                            opacity: 0.7
                            text: "Click a window in the grid, or open the board with Meta+Shift+Space."
                        }
                        PC3.Label {
                            visible: effect.selectedWindow !== null
                            opacity: 0.7
                            text: "Shows in · Tab, then Space"
                        }
                        Repeater {
                            model: effect.selectedWindow ? windowPanel.choices : []
                            delegate: PC3.CheckBox {
                                required property string modelData
                                required property int index
                                Layout.fillWidth: true
                                readonly property var w: effect.selectedWindow
                                text: modelData === "*" ? "Every project (Meta+Shift+X)" : effect.name(modelData)
                                checked: w && (modelData === "*" ? w.activities.length === 0 : w.activities.indexOf(modelData) !== -1)
                                font.bold: effect.windowFocus && index === windowPanel.index
                                focusPolicy: Qt.NoFocus
                                Accessible.name: text + (checked ? ", shown" : ", not shown")
                                onClicked: {
                                    modelData === "*" ? effect.toggleEverywhere(w) : effect.toggleIn(w, modelData);
                                    checked = Qt.binding(() => w && (modelData === "*" ? w.activities.length === 0 : w.activities.indexOf(modelData) !== -1));
                                }
                            }
                        }
                        Item { Layout.fillHeight: true }
                        PC3.Label {
                            Layout.fillWidth: true
                            wrapMode: Text.WordWrap
                            opacity: 0.7
                            text: "Enter go · F2 rename · Del delete · Tab window panel · Ctrl+Z undo · Esc close"
                        }
                    }
                }
            }

            // Drag ghost.
            Rectangle {
                visible: effect.dragWindow !== null
                x: effect.dragPos.x + Kirigami.Units.largeSpacing
                y: effect.dragPos.y + Kirigami.Units.largeSpacing
                width: ghostRow.implicitWidth + Kirigami.Units.largeSpacing * 2
                height: ghostRow.implicitHeight + Kirigami.Units.largeSpacing
                radius: Kirigami.Units.cornerRadius
                color: Kirigami.Theme.backgroundColor
                border.color: Kirigami.Theme.highlightColor
                RowLayout {
                    id: ghostRow
                    anchors.centerIn: parent
                    Kirigami.Icon {
                        source: effect.dragWindow ? effect.dragWindow.icon : ""
                        implicitWidth: Kirigami.Units.iconSizes.small
                        implicitHeight: implicitWidth
                    }
                    PC3.Label { text: effect.dragWindow ? effect.dragWindow.caption : "" ; elide: Text.ElideRight; Layout.maximumWidth: Kirigami.Units.gridUnit * 14 }
                    PC3.Label {
                        font.bold: true
                        text: effect.picked.length ? (effect.dragAlt ? "→ move to " : "+ ") + effect.picked.length + " project" + (effect.picked.length > 1 ? "s" : "") : ""
                    }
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
