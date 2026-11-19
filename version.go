package main

// version is the release version of this build. scripts/build_app.sh sets it at
// link time with -X main.version=<version>; a plain go build reports "dev".
var version = "dev"

// versionCommand prints the version. It is also reachable as --version.
const versionCommand = "version"
