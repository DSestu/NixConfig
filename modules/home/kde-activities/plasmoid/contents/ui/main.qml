// The current project's name (one Plasma activity per project) in the panel.
// Clicking it opens the project board (modules/home/kde-switcher), which does
// the switching, creating and moving.
import QtQuick
import QtQuick.Layouts
import org.kde.plasma.plasmoid
import org.kde.plasma.components as PlasmaComponents
import org.kde.plasma.plasma5support as P5Support
import org.kde.activities as Activities
import org.kde.kirigami as Kirigami

PlasmoidItem {
    id: root

    Plasmoid.icon: "activities"
    toolTipMainText: "Project: " + here.name
    toolTipSubText: "Open the project board"
    preferredRepresentation: compactRepresentation

    Activities.ActivityInfo { id: here; activityId: ":current" }

    P5Support.DataSource {
        id: shell
        engine: "executable"
        onNewData: source => disconnectSource(source)
    }

    function openBoard() {
        shell.connectSource("busctl --user call org.kde.kglobalaccel /component/kwin org.kde.kglobalaccel.Component invokeShortcut s 'Project Board'");
    }

    compactRepresentation: MouseArea {
        Layout.minimumWidth: row.implicitWidth + Kirigami.Units.smallSpacing * 2
        Layout.preferredWidth: Layout.minimumWidth
        onClicked: root.openBoard()
        Accessible.name: "Project: " + here.name
        Accessible.description: "Open the project board"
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
