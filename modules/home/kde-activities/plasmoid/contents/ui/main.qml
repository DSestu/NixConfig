// Project switcher: one Plasma activity per project. Type to filter, Enter to
// switch; a name nothing matches exactly offers "Create". With the `move` config
// key (second panel instance, own shortcut) Enter sends the window that was
// focused when the popup opened to the chosen project instead, and you stay put.
// The work is done by `kde-projects` (modules/home/kde-activities).
import QtQuick
import QtQuick.Layouts
import org.kde.plasma.plasmoid
import org.kde.plasma.components as PlasmaComponents
import org.kde.plasma.extras as PlasmaExtras
import org.kde.plasma.plasma5support as P5Support
import org.kde.taskmanager as TaskManager
import org.kde.activities as Activities
import org.kde.kirigami as Kirigami

PlasmoidItem {
    id: root

    readonly property bool moveMode: Plasmoid.configuration.move
    property var projects: [] // {id, name, current}
    property string query: ""
    property bool busy: false
    property int highlighted: 0
    // The window to move, captured when the popup opens (it takes focus after).
    property string target: "" // WinIdList, as text
    property string targetTitle: ""
    property var targetIcon: null
    // The popup may take focus before `expanded` flips, so remember the last
    // focused window and when focus left it.
    property var lastActive: null // {id, title, icon}
    property double lostAt: 0

    readonly property string needle: query.trim().toLowerCase()
    readonly property bool exact: projects.some(p => p.name.trim().toLowerCase() === needle)
    readonly property var rows: projects
        .filter(p => p.name.toLowerCase().includes(needle))
        .concat(needle && !exact ? [{ create: true, name: query.trim() }] : [])
    // Start on the first project you are not already in.
    onRowsChanged: highlighted = Math.max(0, rows.findIndex(r => !r.current))

    Plasmoid.icon: moveMode ? "transform-move" : "activities"
    toolTipMainText: moveMode ? "Move window to project" : "Project: " + here.name
    toolTipSubText: moveMode ? "Sends the focused window to another project" : "Switch to or create a project"

    Activities.ActivityInfo { id: here; activityId: ":current" }

    // A project created with "move" gets its desktop copied on the first visit.
    TaskManager.ActivityInfo {
        onCurrentActivityChanged: if (!root.moveMode) root.run("kde-projects settle", null)
    }

    TaskManager.TasksModel {
        id: tasks
        groupMode: TaskManager.TasksModel.GroupDisabled
    }

    P5Support.DataSource {
        id: shell
        engine: "executable"
        property var callbacks: ({})
        onNewData: (source, data) => {
            disconnectSource(source);
            const done = callbacks[source];
            delete callbacks[source];
            if (done) done(data["exit code"], data.stdout);
        }
    }

    function run(cmd, done) {
        shell.callbacks[cmd] = done;
        shell.connectSource(cmd);
    }

    function quoted(s) {
        return "'" + s.replace(/'/g, "'\\''") + "'";
    }

    function refresh() {
        run("kde-projects list", (code, out) => {
            root.projects = out.split("\n").filter(l => l).map(l => {
                const f = l.split("\t");
                return { id: f[0], name: f[1], current: f[2] === "1" };
            }).sort((a, b) => a.name.localeCompare(b.name));
        });
    }

    function activeInfo() {
        const i = tasks.activeTask;
        if (!i || !i.valid) return null;
        return { id: String(tasks.data(i, TaskManager.AbstractTasksModel.WinIdList)),
                 title: tasks.data(i, Qt.DisplayRole), icon: tasks.data(i, Qt.DecorationRole) };
    }

    // Focus on the desktop or nothing for longer than that means: no window.
    function captureTarget() {
        const w = activeInfo() || (Date.now() - lostAt < 500 ? lastActive : null);
        target = w ? w.id : "";
        targetTitle = w ? w.title : "";
        targetIcon = w ? w.icon : null;
    }

    Connections {
        target: tasks
        function onActiveTaskChanged() {
            const w = root.activeInfo();
            if (w) { root.lastActive = w; root.lostAt = 0; }
            else if (!root.expanded) root.lostAt = Date.now();
        }
    }

    function moveTo(activity) {
        for (let r = 0; r < tasks.count; r++) {
            const i = tasks.makeModelIndex(r);
            if (String(tasks.data(i, TaskManager.AbstractTasksModel.WinIdList)) !== target) continue;
            tasks.requestActivities(i, [activity]);
            return;
        }
    }

    function act(row) {
        if (!row || busy) return;
        if (moveMode) {
            if (!target) return;
            if (!row.create) { moveTo(row.id); root.expanded = false; return; }
            busy = true;
            run("kde-projects new " + quoted(row.name) + " --stay", (code, out) => {
                busy = false;
                if (code === 0) moveTo(out.trim().split("\n").pop());
                root.expanded = false;
            });
            return;
        }
        root.expanded = false;
        if (row.create) run("kde-projects new " + quoted(row.name), null);
        else if (!row.current) run("kde-projects switch " + row.id, null);
    }

    onExpandedChanged: if (root.expanded) { captureTarget(); refresh(); }
    Component.onCompleted: refresh()

    compactRepresentation: moveMode ? iconOnly : withName

    Component {
        id: iconOnly
        Kirigami.Icon {
            source: Plasmoid.icon
            active: mouse.containsMouse
            MouseArea {
                id: mouse
                anchors.fill: parent
                hoverEnabled: true
                onClicked: root.expanded = !root.expanded
            }
        }
    }

    Component {
        id: withName
        MouseArea {
            Layout.minimumWidth: row.implicitWidth + Kirigami.Units.smallSpacing * 2
            Layout.preferredWidth: Layout.minimumWidth
            onClicked: root.expanded = !root.expanded
            Accessible.name: "Project: " + here.name
            Accessible.role: Accessible.Button

            RowLayout {
                id: row
                anchors.centerIn: parent
                spacing: Kirigami.Units.smallSpacing
                Kirigami.Icon {
                    source: "activities"
                    Layout.preferredWidth: Kirigami.Units.iconSizes.small
                    Layout.preferredHeight: Kirigami.Units.iconSizes.small
                }
                PlasmaComponents.Label { text: here.name.trim() }
            }
        }
    }

    fullRepresentation: ColumnLayout {
        Layout.preferredWidth: Kirigami.Units.gridUnit * 20
        Layout.preferredHeight: Kirigami.Units.gridUnit * 18
        spacing: Kirigami.Units.smallSpacing

        RowLayout {
            visible: root.moveMode
            Layout.fillWidth: true
            spacing: Kirigami.Units.smallSpacing
            Kirigami.Icon {
                visible: !!root.target
                source: root.targetIcon
                Layout.preferredWidth: Kirigami.Units.iconSizes.small
                Layout.preferredHeight: Kirigami.Units.iconSizes.small
            }
            PlasmaComponents.Label {
                Layout.fillWidth: true
                elide: Text.ElideMiddle
                text: root.target ? "Move “" + root.targetTitle + "” to…" : "No window to move: focus one first"
            }
        }

        PlasmaExtras.SearchField {
            id: search
            Layout.fillWidth: true
            enabled: !root.busy
            placeholderText: root.moveMode ? "Move to project…" : "Switch to project…"
            // Focus stays here while arrows move the highlight: announce the row.
            Accessible.description: {
                const r = root.rows[root.highlighted];
                return !r ? "" : r.create ? "Create project " + r.name : r.name.trim() + (r.current ? ", current project" : "");
            }
            onTextChanged: root.query = text
            Keys.onEscapePressed: root.expanded = false
            Keys.onUpPressed: root.highlighted = Math.max(0, root.highlighted - 1)
            Keys.onDownPressed: root.highlighted = Math.min(root.rows.length - 1, root.highlighted + 1)
            Keys.onReturnPressed: root.act(root.rows[root.highlighted])
            Keys.onEnterPressed: root.act(root.rows[root.highlighted])

            Connections {
                target: root
                function onExpandedChanged() {
                    if (!root.expanded) return;
                    search.text = "";
                    search.forceActiveFocus();
                }
            }
        }

        PlasmaComponents.ScrollView {
            Layout.fillWidth: true
            Layout.fillHeight: true

            ListView {
                id: list
                model: root.rows
                clip: true

                Connections {
                    target: root
                    function onHighlightedChanged() { list.positionViewAtIndex(root.highlighted, ListView.Contain); }
                }

                PlasmaExtras.PlaceholderMessage {
                    anchors.centerIn: parent
                    width: parent.width - Kirigami.Units.gridUnit * 2
                    visible: root.rows.length === 0
                    text: root.projects.length ? "Type a name to create a project" : "kde-projects not found on PATH"
                }

                delegate: PlasmaComponents.ItemDelegate {
                    required property var modelData
                    required property int index
                    width: ListView.view.width
                    highlighted: index === root.highlighted
                    hoverEnabled: true
                    onHoveredChanged: if (hovered) root.highlighted = index
                    onClicked: root.act(modelData)
                    Accessible.name: modelData.create ? "Create project " + modelData.name
                                   : modelData.name + (modelData.current ? ", current project" : "")

                    contentItem: RowLayout {
                        spacing: Kirigami.Units.smallSpacing
                        Kirigami.Icon {
                            source: modelData.create ? "list-add" : (modelData.current ? "checkmark" : "activities")
                            Layout.preferredWidth: Kirigami.Units.iconSizes.small
                            Layout.preferredHeight: Kirigami.Units.iconSizes.small
                        }
                        PlasmaComponents.Label {
                            Layout.fillWidth: true
                            text: modelData.create ? "Create “" + modelData.name + "”" : modelData.name.trim()
                            elide: Text.ElideRight
                        }
                        PlasmaComponents.Label {
                            visible: !!modelData.current
                            text: "current"
                            font: Kirigami.Theme.smallFont
                        }
                    }
                }
            }
        }
    }
}
