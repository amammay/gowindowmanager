#!/usr/bin/env bash
# Static analysis with pinned tool versions. Run from anywhere; it checks the
# repository it lives in. The first run downloads the tools through the Go
# module proxy.
#
#   scripts/lint.sh
#
# go vet (darwin, and the cgo-less Linux stub), the cgo-less build,
# staticcheck and golangci-lint (configured by .golangci.yml, which follows the
# Google Go style guide) decide the exit status. The deadcode list is report-only: it
# names the cgo callbacks that only C calls.
set -euo pipefail

STATICCHECK="honnef.co/go/tools/cmd/staticcheck@v0.8.2"
DEADCODE="golang.org/x/tools/cmd/deadcode@v0.53.0"
GOLANGCI_LINT="github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0"

cd "$(dirname "$0")/.."
status=0

check() {
	echo "== $*"
	"$@" || status=1
}

check go vet ./...
check env CGO_ENABLED=0 GOOS=linux go vet ./...
check env CGO_ENABLED=0 go build ./...
check go run "$STATICCHECK" ./...
check go run "$GOLANGCI_LINT" run ./...

echo "== deadcode -test (report only)"
go run "$DEADCODE" -test ./... || status=1

exit "$status"
