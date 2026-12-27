# Run `just` to see these commands.

set windows-shell := ["powershell.exe", "-NoLogo", "-NoProfile", "-Command"]

export CGO_ENABLED := "0"

# Set it for a release: just version=0.2.0 release
version := "dev"

_default:
    @just --list --unsorted

# Download the web packages. Run once, and after package changes
[working-directory: 'web']
setup:
    npm ci

# Build the pages and the program for this computer
build: web
    go build -trimpath -ldflags "-s -w -X main.version={{ version }}" -o bin/ ./cmd/sidetrack

# Build only the pages
[working-directory: 'web']
web:
    npm run build

# Build and run the app in this terminal
run *args: build
    ./bin/sidetrack serve {{ args }}

# Check and test everything
test:
    go vet ./...
    go test ./...

# Build the app and use all of it in Chrome. Needs uv; set CHROME to use another Chromium
e2e: build
    uv run --no-project --with playwright==1.66.1 python e2e/run.py

# Install for real and check the systemd service. Only runs in CI
[linux]
e2e-login: build
    ./e2e/login-linux.sh

# Build the Mac menu bar app in bin/Sidetrack.app. Apple Silicon only
[macos]
mac-app: build
    ./mac/build.sh {{ version }}

# Open, quit and update the Mac app for real. Only runs in CI
[macos]
e2e-mac-app:
    just version=0.10.0 mac-app
    go build -trimpath -ldflags "-s -w -X main.version=0.9.0" -o bin/sidetrack-0.9.0 ./cmd/sidetrack
    go build -trimpath -ldflags "-s -w -X main.version=0.11.0" -o bin/sidetrack-0.11.0 ./cmd/sidetrack
    ./e2e/mac-app.sh

# Build the Mac app, signed and checked by Apple, ready to share. Set it up first: see mac/release.sh
[macos]
mac-release: build
    ./mac/release.sh {{ version }}

# Add the Mac app to the draft release from CI and make it public: just version=0.2.0 publish
[macos]
publish:
    ./mac/publish.sh {{ version }}

# Build the programs for every system, ready to share
release: web (_program "darwin" "arm64" "mac-arm64") (_program "darwin" "amd64" "mac-intel") (_program "linux" "amd64" "linux-amd64") (_program "linux" "arm64" "linux-arm64") (_program "windows" "amd64" "windows-amd64.exe")

_program $GOOS $GOARCH name:
    go build -trimpath -ldflags "-s -w -X main.version={{ version }}" -o bin/sidetrack-{{ name }} ./cmd/sidetrack
