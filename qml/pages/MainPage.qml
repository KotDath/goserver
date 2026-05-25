import QtQuick 2.0
import Sailfish.Silica 1.0
import QtWebSockets 1.0

Page {
    objectName: "mainPage"
    allowedOrientations: Orientation.All

    property string responseText: ""
    property string connectionStatus: "Disconnected"

    PageHeader {
        objectName: "pageHeader"
        title: qsTr("GoServer")
        extraContent.children: [
            IconButton {
                objectName: "aboutButton"
                icon.source: "image://theme/icon-m-about"
                anchors.verticalCenter: parent.verticalCenter
                onClicked: pageStack.push(Qt.resolvedUrl("AboutPage.qml"))
            }
        ]
    }

    WebSocket {
        id: socket
        url: serverUrl.replace("http://", "ws://") + "/ws"
        active: true

        onTextMessageReceived: {
            try {
                var msg = JSON.parse(message)
                responseText = msg.content || message
            } catch (err) {
                responseText = message
            }
        }

        onStatusChanged: {
            switch (socket.status) {
            case WebSocket.Connecting:
                connectionStatus = "Connecting..."
                break
            case WebSocket.Open:
                connectionStatus = "Connected"
                break
            case WebSocket.Closing:
                connectionStatus = "Closing..."
                break
            case WebSocket.Closed:
            case WebSocket.Error:
                connectionStatus = "Disconnected"
                break
            }
        }
    }

    Column {
        anchors.centerIn: parent
        spacing: Theme.paddingLarge
        width: parent.width - 2 * Theme.horizontalPageMargin

        Label {
            width: parent.width
            text: qsTr("Status: %1").arg(connectionStatus)
            color: connectionStatus === "Connected" ? "green" : "red"
        }

        TextField {
            id: inputField
            width: parent.width
            placeholderText: qsTr("Enter text to send")
            text: "Hello from Aurora!"
        }

        Row {
            anchors.horizontalCenter: parent.horizontalCenter
            spacing: Theme.paddingMedium

            Button {
                text: qsTr("HTTP")
                onClicked: {
                    var xhr = new XMLHttpRequest();
                    xhr.onreadystatechange = function() {
                        if (xhr.readyState === XMLHttpRequest.DONE) {
                            if (xhr.status === 200) {
                                responseText = xhr.responseText;
                            } else {
                                responseText = "HTTP Error: " + xhr.status;
                            }
                        }
                    };
                    xhr.open("POST", serverUrl + "/echo");
                    xhr.setRequestHeader("Content-Type", "application/json");
                    xhr.send(JSON.stringify({ message: inputField.text }));
                }
            }

            Button {
                text: qsTr("WebSocket")
                enabled: socket.status === WebSocket.Open
                onClicked: {
                    var message = JSON.stringify({ type: "echo", content: inputField.text })
                    socket.sendTextMessage(message)
                }
            }

            Button {
                text: qsTr("Chat")
                onClicked: pageStack.push(Qt.resolvedUrl("ChatPage.qml"))
            }
        }

        Label {
            width: parent.width
            wrapMode: Text.Wrap
            text: responseText ? qsTr("Response: %1").arg(responseText) : qsTr("Press a button to send a message")
        }
    }
}
