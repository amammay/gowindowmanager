package main

import "runtime/debug"

// version is the release version of this build. scripts/build_app.sh sets it at
// link time with -X main.version=<version>; a plain go build reports "dev".
var version = "dev"

func installedVersion() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return version
}

// versionCommand prints the version. It is also reachable as --version.
const versionCommand = "version"
