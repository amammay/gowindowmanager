# Contributing

Issues and pull requests are welcome. For a larger change, open an issue first so the approach can be agreed before you write it.

## Building and testing

You need macOS, Go (the version in `go.mod`) and the Xcode Command Line Tools; native window control uses cgo.

```sh
go build ./...
go test -count=1 ./...
go vet ./...
gofmt -l .
go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...
```

CI runs these on macOS and, without cgo, on Linux. The tests use fake windows and displays and never move real windows. The opt-in native tests in [docs/native-validation.md](docs/native-validation.md) do act on real windows, so run them only where that is safe.

## Pull requests

- Keep each pull request to one change, with tests for new behaviour.
- Behaviour that follows Rectangle should match the pinned upstream commit in [PARITY.md](PARITY.md). Say in the description when a change departs from it.
- The application uses only the Go standard library. Ask in an issue before adding a dependency.
- Update the README or docs when user-visible behaviour changes.

By contributing you agree that your contribution is licensed under the [MIT License](LICENSE).
