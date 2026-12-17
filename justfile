set windows-shell := ["powershell.exe", "-NoProfile", "-NonInteractive", "-Command"]
export CGO_ENABLED := "0"

[private]
default:
    @just --list

# Build the native CLI in build/
[group('build')]
[windows]
build:
    go build -o build/dots.exe ./cmd/dots

# Build the native CLI in build/
[group('build')]
[unix]
build:
    go build -o build/dots ./cmd/dots

# Install dots.exe in the user's Programs directory
[group('build')]
[windows]
install:
    go build -o "$env:LOCALAPPDATA\Programs\dots\dots.exe" ./cmd/dots

# Install dots in ~/.local/bin
[group('build')]
[unix]
install:
    go build -o "$HOME/.local/bin/dots" ./cmd/dots

# Remove local build outputs
[group('build')]
[windows]
clean:
    if (Test-Path -LiteralPath 'build/dots.exe') { Remove-Item -LiteralPath 'build/dots.exe' }

# Remove local build outputs
[group('build')]
[macos]
[linux]
clean:
    rm -f build/dots

# Format Go files and imports
[group('quality')]
fmt:
    golangci-lint fmt ./...

# Run the configured Go linters and verify formatting
[group('quality')]
[windows]
lint:
    $diff = (golangci-lint fmt --diff ./... | Out-String).Trim(); if ($diff) { Write-Error "Unformatted Go files (run 'just fmt'):`n$diff"; exit 1 }
    golangci-lint run ./...

# Run the configured Go linters and verify formatting
[group('quality')]
[unix]
lint:
    diff="$(golangci-lint fmt --diff ./...)" && [ -z "$diff" ] || { printf 'Unformatted Go files (run just fmt):\n%s\n' "$diff" >&2; exit 1; }
    golangci-lint run ./...

# Run all Go tests
[group('quality')]
test:
    go test ./...

# Lint, test and vet the code
[group('quality')]
check: lint test
    go vet ./...

# Check the local tools, manifests and tracked configs
[group('setup')]
doctor:
    go run ./cmd/dots doctor
