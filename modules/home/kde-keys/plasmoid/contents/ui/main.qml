// Searchable list of every global shortcut, yours (★) first. Rows come from
// `kde-keys --tsv`, which reads the live kglobalshortcutsrc.
import QtQuick
import QtQuick.Layouts
import org.kde.plasma.plasmoid
import org.kde.plasma.components as PlasmaComponents
import org.kde.plasma.extras as PlasmaExtras
import org.kde.plasma.plasma5support as P5Support
import org.kde.kirigami as Kirigami

PlasmoidItem {
    id: root

    property var rows: [] // {mine, keys, desc, comp}
    property string query: ""
    readonly property var shown: {
        const words = query.toLowerCase().split(/\s+/).filter(w => w);
        return rows.filter(r => {
            const hay = (r.keys + " " + r.desc + " " + r.comp).toLowerCase();
            return words.every(w => hay.includes(w));
        });
    }

    Plasmoid.icon: "input-keyboard"
    toolTipMainText: "Keyboard shortcuts"
    toolTipSubText: "★ = yours"
    // On the desktop it is big enough to show the list itself; in a panel it is an icon.
    switchWidth: Kirigami.Units.gridUnit * 12
    switchHeight: Kirigami.Units.gridUnit * 12

    P5Support.DataSource {
        id: runner
        engine: "executable"
        onNewData: (source, data) => {
            disconnectSource(source);
            root.rows = data.stdout.split("\n").filter(l => l).map(l => {
                const f = l.split("\t");
                return { mine: f[0] === "1", keys: f[1], desc: f[2], comp: f[3] };
            });
        }
    }

    function refresh() {
        runner.connectSource("kde-keys --tsv");
    }

    Component.onCompleted: refresh()
    onExpandedChanged: if (root.expanded) refresh()

    fullRepresentation: ColumnLayout {
        Layout.preferredWidth: Kirigami.Units.gridUnit * 30
        Layout.preferredHeight: Kirigami.Units.gridUnit * 28
        spacing: Kirigami.Units.smallSpacing

        PlasmaExtras.SearchField {
            id: search
            Layout.fillWidth: true
            onTextChanged: root.query = text
            Keys.onEscapePressed: root.expanded = false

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
                model: root.shown
                clip: true

                PlasmaExtras.PlaceholderMessage {
                    anchors.centerIn: parent
                    width: parent.width - Kirigami.Units.gridUnit * 2
                    visible: root.shown.length === 0
                    text: root.rows.length ? "No matching shortcut" : "kde-keys not found on PATH"
                }

                delegate: RowLayout {
                    required property var modelData
                    width: ListView.view.width
                    spacing: Kirigami.Units.largeSpacing

                    PlasmaComponents.Label {
                        Layout.preferredWidth: Kirigami.Units.gridUnit * 11
                        text: (modelData.mine ? "★ " : "   ") + modelData.keys
                        font.family: "monospace"
                        font.bold: modelData.mine
                        color: modelData.mine ? Kirigami.Theme.highlightColor : Kirigami.Theme.textColor
                        elide: Text.ElideRight
                    }
                    PlasmaComponents.Label {
                        Layout.fillWidth: true
                        text: modelData.desc
                        elide: Text.ElideRight
                    }
                    PlasmaComponents.Label {
                        Layout.maximumWidth: Kirigami.Units.gridUnit * 8
                        text: modelData.comp
                        font: Kirigami.Theme.smallFont
                        opacity: 0.6
                        elide: Text.ElideRight
                    }
                }
            }
        }
    }
}
