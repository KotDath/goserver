import QtQuick 2.0
import Sailfish.Silica 1.0
import QtWebSockets 1.0

Page {
    objectName: "chatPage"
    allowedOrientations: Orientation.All

    property var messages: []
    property bool isStreaming: false
    property int currentAssistantIndex: -1
    property string selectedRoute: ""
    property string selectedTool: ""
    property string selectedBackend: "cloud"
    property string selectedModel: "deepseek-v4-flash"

    WebSocket {
        id: chatSocket
        url: serverUrl.replace("http://", "ws://") + "/ws"
        active: true

        onTextMessageReceived: {
            var msg
            try {
                msg = JSON.parse(message)
            } catch (err) {
                addSystemMessage("Invalid server message: " + message)
                return
            }

            if (msg.type === "route") {
                selectedRoute = msg.route || ""
                selectedBackend = msg.backend || selectedBackend
                selectedModel = msg.model || selectedModel
                addSystemMessage("backend: " + selectedBackend
                                 + "\nmodel: " + selectedModel
                                 + "\nroute: " + selectedRoute
                                 + "\ntool policy: " + (msg.tool_policy || "not_allowed")
                                 + "\n" + (msg.content || ""))
                return
            }

            if (msg.type === "tool") {
                selectedTool = msg.tool || ""
                addSystemMessage("tool: " + selectedTool + "\n" + (msg.content || ""))
                return
            }

            if (msg.type === "chat") {
                if (msg.stage === "chat_done" || msg.done) {
                    isStreaming = false
                    currentAssistantIndex = -1
                    return
                }
                appendAssistantDelta(msg.content || "")
                return
            }

            if (msg.type === "clear") {
                messages = []
                selectedRoute = ""
                selectedTool = ""
                currentAssistantIndex = -1
                isStreaming = false
                refreshMessages()
                return
            }

            if (msg.type === "error") {
                isStreaming = false
                currentAssistantIndex = -1
                addSystemMessage("error: " + (msg.content || "unknown error"))
            }
        }
    }

    function refreshMessages() {
        messageList.model = null
        messageList.model = messages
        scrollToBottom()
    }

    function addSystemMessage(text) {
        messages.push({
            role: "system",
            text: text,
            isComplete: true
        })
        refreshMessages()
    }

    function appendAssistantDelta(text) {
        if (text === "") return
        if (currentAssistantIndex < 0) {
            currentAssistantIndex = messages.length
            messages.push({
                role: "assistant",
                text: "",
                isComplete: false
            })
        }
        messages[currentAssistantIndex].text = messages[currentAssistantIndex].text + text
        refreshMessages()
    }

    function scrollToBottom() {
        if (messageList.count > 0) {
            messageList.positionViewAtEnd()
        }
    }

    function sendMessage() {
        if (inputField.text.trim() === "" || isStreaming) return
        if (chatSocket.status !== WebSocket.Open) {
            addSystemMessage("error: websocket is not connected")
            return
        }

        var text = inputField.text.trim()
        messages.push({
            role: "user",
            text: text,
            isComplete: true
        })
        inputField.text = ""
        isStreaming = true
        currentAssistantIndex = -1
        selectedRoute = ""
        selectedTool = ""
        refreshMessages()

        chatSocket.sendTextMessage(JSON.stringify({
            type: "chat",
            backend: backendCombo.currentIndex === 1 ? "local" : "cloud",
            model: localModelCombo.currentIndex === 0 ? "lfm2.5-350m-q8" : "lfm2.5-1.2b-q6",
            content: text
        }))
    }

    function clearChat() {
        if (chatSocket.status === WebSocket.Open) {
            chatSocket.sendTextMessage(JSON.stringify({ type: "clear" }))
        }
    }

    PageHeader {
        id: pageHeader
        objectName: "pageHeader"
        title: qsTr("AI Chat")

        extraContent.children: [
            IconButton {
                icon.source: "image://theme/icon-m-clear"
                anchors.verticalCenter: parent.verticalCenter
                onClicked: clearChat()
            }
        ]
    }

    SilicaListView {
        id: messageList
        objectName: "messageList"
        anchors {
            top: optionsColumn.bottom
            left: parent.left
            right: parent.right
            bottom: inputContainer.top
        }
        spacing: Theme.paddingMedium
        clip: true

        delegate: Item {
            width: messageList.width
            height: messageRow.height + Theme.paddingSmall

            Row {
                id: messageRow
                width: parent.width
                layoutDirection: modelData.role === "user" ? Qt.RightToLeft : Qt.LeftToRight
                spacing: Theme.paddingMedium
                anchors {
                    left: parent.left
                    right: parent.right
                    margins: Theme.horizontalPageMargin
                }

                Rectangle {
                    id: avatar
                    width: Theme.iconSizeSmall
                    height: Theme.iconSizeSmall
                    radius: width / 2
                    color: modelData.role === "user"
                        ? Theme.highlightColor
                        : modelData.role === "system"
                            ? Theme.secondaryColor
                            : Theme.secondaryHighlightColor

                    Label {
                        anchors.centerIn: parent
                        text: modelData.role === "user" ? "U" : modelData.role === "system" ? "i" : "AI"
                        font.pixelSize: Theme.fontSizeExtraSmall
                        color: "white"
                    }
                }

                Rectangle {
                    id: bubble
                    width: modelData.role === "user"
                        ? Math.min(contentLabel.implicitWidth + Theme.paddingMedium * 2,
                                   messageRow.width - avatar.width - Theme.paddingMedium * 2)
                        : messageRow.width - avatar.width - Theme.paddingMedium * 2
                    height: contentLabel.height + Theme.paddingMedium * 2
                    radius: Theme.paddingMedium
                    color: modelData.role === "user"
                        ? Theme.rgba(Theme.highlightColor, 0.3)
                        : modelData.role === "system"
                            ? Theme.rgba(Theme.secondaryColor, 0.18)
                            : Theme.rgba(Theme.secondaryHighlightColor, 0.2)

                    Label {
                        id: contentLabel
                        anchors {
                            left: parent.left
                            right: parent.right
                            top: parent.top
                            margins: Theme.paddingMedium
                        }
                        text: modelData.text || ""
                        wrapMode: Text.WordWrap
                        color: modelData.role === "system" ? Theme.secondaryColor : Theme.primaryColor
                        font.pixelSize: Theme.fontSizeExtraSmall
                    }
                }
            }
        }

        footer: Item {
            width: messageList.width
            height: isStreaming ? Theme.itemSizeSmall : 0
            visible: isStreaming

            Row {
                anchors {
                    left: parent.left
                    verticalCenter: parent.verticalCenter
                    margins: Theme.horizontalPageMargin
                }
                spacing: Theme.paddingSmall

                Label {
                    text: selectedTool !== ""
                        ? qsTr("tool: %1").arg(selectedTool)
                        : selectedRoute !== ""
                            ? qsTr("route: %1").arg(selectedRoute)
                            : qsTr("thinking")
                    font.pixelSize: Theme.fontSizeExtraSmall
                    color: Theme.secondaryColor
                }

                BusyIndicator {
                    running: isStreaming
                    size: BusyIndicatorSize.Small
                }
            }
        }
    }

    Column {
        id: optionsColumn
        anchors {
            top: pageHeader.bottom
            left: parent.left
            right: parent.right
            margins: Theme.horizontalPageMargin
        }
        spacing: Theme.paddingSmall

        ComboBox {
            id: backendCombo
            width: parent.width
            label: qsTr("Backend")
            currentIndex: 0

            menu: ContextMenu {
                MenuItem { text: qsTr("Cloud") }
                MenuItem { text: qsTr("Local") }
            }
        }

        ComboBox {
            id: localModelCombo
            width: parent.width
            visible: backendCombo.currentIndex === 1
            label: qsTr("Local model")
            currentIndex: 1

            menu: ContextMenu {
                MenuItem { text: qsTr("LFM2.5 350M Q8") }
                MenuItem { text: qsTr("LFM2.5 1.2B Q6_K") }
            }
        }
    }

    Rectangle {
        id: inputContainer
        anchors {
            left: parent.left
            right: parent.right
            bottom: parent.bottom
        }
        height: inputRow.height + Theme.paddingMedium * 2
        color: Theme.rgba(Theme.highlightBackgroundColor, 0.1)

        Row {
            id: inputRow
            anchors {
                left: parent.left
                right: parent.right
                verticalCenter: parent.verticalCenter
                margins: Theme.horizontalPageMargin
            }
            spacing: Theme.paddingMedium

            TextField {
                id: inputField
                width: parent.width - sendButton.width - Theme.paddingMedium
                placeholderText: qsTr("Ask something...")
                enabled: !isStreaming
                font.pixelSize: Theme.fontSizeExtraSmall

                EnterKey.enabled: text.length > 0 && !isStreaming
                EnterKey.iconSource: "image://theme/icon-m-enter"
                EnterKey.onClicked: sendMessage()
            }

            IconButton {
                id: sendButton
                icon.source: "image://theme/icon-m-send"
                enabled: inputField.text.trim().length > 0 && !isStreaming
                anchors.verticalCenter: parent.verticalCenter
                onClicked: sendMessage()
            }
        }
    }
}
