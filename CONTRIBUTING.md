# Contributing

GoWindowManager is open source but not open to contributions. Issues and pull requests are limited to the maintainer, so outside pull requests and issues are not accepted.

You are welcome to fork it under the [MIT License](LICENSE) and change it for your own use.

To report a security vulnerability, see [SECURITY.md](SECURITY.md).

## Building from a fork

You need macOS, Go (the version in `go.mod`) and the Xcode Command Line Tools; native window control uses cgo.

```sh
go build ./...
go test -count=1 ./...
```

The tests use fake windows and displays and never move real windows. The opt-in native tests in [docs/native-validation.md](docs/native-validation.md) do act on real windows, so run them only where that is safe.
