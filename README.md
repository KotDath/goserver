# GoServer

Standalone Go HTTP/WebSocket server for Aurora OS apps, bundled inside a Qt/QML app.

## Features

- **HTTP Server** (port 6543)
  - `GET /health` - Health check
  - `POST /echo` - Echoes received JSON
- **WebSocket Server** (port 6543)
  - `ws://127.0.0.1:6543/ws` - Bidirectional messaging
  - Adds `"server_time": "received"` to echoed messages

## Architecture

- **Qt/QML App** - Aurora OS UI, launches Go server on startup
- **Go Server** - Bundled binary, runs as subprocess via `QProcess`
- **Communication** - HTTP + WebSocket from QML to localhost

## Build

```bash
cd /home/kotdath/omp/work/qt_aurora/goserver
sfdk build
sfdk deploy --device "YOUR_DEVICE"
```

The Go server is built automatically during CMake build. Dependencies are downloaded during the build.

## Conan

Go toolchain is installed via Conan:
```bash
conan-install-if-modified --source-folder=. --output-folder=conan-libs
```

## WebSocket Demo

The app UI shows two buttons:
- **HTTP** - Sends POST request to `/echo`
- **WebSocket** - Sends message via WebSocket to `/ws`

Both display the server response in real-time.
