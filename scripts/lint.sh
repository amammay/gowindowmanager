#!/usr/bin/env bash
# Static analysis with pinned tool versions. Run from anywhere; it checks the
# repository it lives in. The first run downloads the tools through the Go
# module proxy.
#
#   scripts/lint.sh
#
# go vet (darwin, and the cgo-less Linux stub), the cgo-less build and
# staticcheck decide the exit status. The deadcode list is report-only: it
# names the cgo callbacks that only C calls.
set -euo pipefail

STATICCHECK="honnef.co/go/tools/cmd/staticcheck@v0.8.2"
DEADCODE="golang.org/x/tools/cmd/deadcode@v0.53.0"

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

echo "== deadcode -test (report only)"
go run "$DEADCODE" -test ./... || status=1

exit "$status"
