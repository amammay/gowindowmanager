package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// bundleExecutableDir is the path fragment of the directory that holds the
// executable inside an app bundle. A binary whose path contains it was launched
// from GoWindowManager.app, as scripts/build_app.sh assembles it.
const bundleExecutableDir = ".app/Contents/MacOS/"

// bundleConfigRelativePath is the settings file that a launch from the bundle with
// no arguments reads when it exists, relative to the home directory. The file is
// never created by the program.
var bundleConfigRelativePath = filepath.Join("Library", "Application Support", "GoWindowManager", "config.json")

// bundleLaunchArgs returns the arguments to run for args. Only a launch from the
// app bundle with no arguments (a double click in Finder) changes: it runs
// listen with the menu bar item, and with --config set to the bundle's settings
// file when that file exists. A missing file means the built-in defaults. Every
// other launch returns args unchanged. executable is the running binary's path,
// which may be empty when it is unknown; home returns the home directory and is
// called only for a bundle launch.
func bundleLaunchArgs(args []string, executable string, home func() (string, error)) ([]string, error) {
	if len(args) != 0 || !isAppBundleExecutable(executable) {
		return args, nil
	}
	dir, err := home()
	if err != nil {
		return nil, fmt.Errorf("find home directory: %w", err)
	}
	configPath := filepath.Join(dir, bundleConfigRelativePath)
	_, err = os.Stat(configPath)
	switch {
	case err == nil:
		return []string{"listen", "--config", configPath, menuBarFlag}, nil
	case errors.Is(err, fs.ErrNotExist):
		return []string{"listen", menuBarFlag}, nil
	default:
		return nil, fmt.Errorf("check settings file %s: %w", configPath, err)
	}
}

// isAppBundleExecutable reports whether the executable path is inside an app
// bundle's MacOS directory.
func isAppBundleExecutable(executable string) bool {
	return strings.Contains(filepath.ToSlash(executable), bundleExecutableDir)
}

// runningExecutablePath returns the path of the running binary as the operating
// system reports it, or "" when that is unknown.
func runningExecutablePath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return exe
}
