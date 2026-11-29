package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestBundleLaunchArgs(t *testing.T) {
	bundleExe := "/Applications/GoWindowManager.app/Contents/MacOS/gowindowmanager"
	plainExe := "/usr/local/bin/gowindowmanager"
	home := t.TempDir()
	configPath := filepath.Join(home, "Library", "Application Support", "GoWindowManager", "config.json")
	homeFn := func() (string, error) { return home, nil }

	// Without the settings file the bundle launch uses the defaults and creates nothing.
	got, err := bundleLaunchArgs(nil, bundleExe, homeFn)
	if err != nil || !reflect.DeepEqual(got, []string{"listen", menuBarFlag}) {
		t.Fatalf("missing config: args=%q err=%v", got, err)
	}
	if _, statErr := os.Stat(configPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("bundle launch created or found a settings file: %v", statErr)
	}

	// With the settings file it runs listen with --config and the menu bar item.
	noErr(t, os.MkdirAll(filepath.Dir(configPath), 0o755))
	noErr(t, WriteSettingsFile(configPath, DefaultSettings()))
	got, err = bundleLaunchArgs(nil, bundleExe, homeFn)
	if err != nil || !reflect.DeepEqual(got, []string{"listen", "--config", configPath, menuBarFlag}) {
		t.Fatalf("with config: args=%q err=%v", got, err)
	}

	// Any argument, or a binary outside a bundle, leaves the launch unchanged.
	for _, tc := range []struct {
		args []string
		exe  string
	}{
		{[]string{"listen"}, bundleExe},
		{[]string{"left"}, bundleExe},
		{nil, plainExe},
		{nil, ""},
	} {
		got, err := bundleLaunchArgs(tc.args, tc.exe, func() (string, error) {
			t.Fatal("home directory read for a launch that is not a bundle double click")
			return "", nil
		})
		if err != nil || !reflect.DeepEqual(got, tc.args) {
			t.Fatalf("bundleLaunchArgs(%q, %q) = %q %v", tc.args, tc.exe, got, err)
		}
	}
}

func TestBundleLaunchArgsReportsFailures(t *testing.T) {
	bundleExe := "/Applications/GoWindowManager.app/Contents/MacOS/gowindowmanager"
	if _, err := bundleLaunchArgs(nil, bundleExe, func() (string, error) { return "", errors.New("no home") }); err == nil {
		t.Fatal("home lookup failure was accepted")
	}
	// A settings path that cannot be checked is an error, not a silent default.
	blocker := filepath.Join(t.TempDir(), "file")
	noErr(t, os.WriteFile(blocker, nil, 0o644))
	if _, err := bundleLaunchArgs(nil, bundleExe, func() (string, error) { return blocker, nil }); err == nil {
		t.Fatal("unreadable settings location was accepted")
	}
}

func TestIsAppBundleExecutable(t *testing.T) {
	for path, want := range map[string]bool{
		"/Applications/GoWindowManager.app/Contents/MacOS/gowindowmanager":  true,
		"/Users/me/dist/GoWindowManager.app/Contents/MacOS/gowindowmanager": true,
		"/usr/local/bin/gowindowmanager":                                    false,
		"/Applications/GoWindowManager.app/Contents/Resources/x":            false,
		"": false,
	} {
		if got := isAppBundleExecutable(path); got != want {
			t.Fatalf("isAppBundleExecutable(%q) = %v", path, got)
		}
	}
}

func TestVersionCommand(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"--version"}} {
		command, path, help, err := parseCommand(args)
		if err != nil || help || command != versionCommand || path != "" {
			t.Fatalf("parseCommand(%q) = %q %q %v %v", args, command, path, help, err)
		}
	}
	if _, _, _, err := parseCommand([]string{"version", "extra"}); err == nil {
		t.Fatal("version with an extra argument was accepted")
	}

	original := version
	t.Cleanup(func() { version = original })
	version = "1.2.3"
	var out bytes.Buffer
	noErr(t, execute([]string{"version"}, &out, io.Discard, func(string, SettingsSnapshot) error {
		t.Fatal("version ran an action")
		return nil
	}, nil))
	if out.String() != "1.2.3\n" {
		t.Fatalf("version output = %q", out.String())
	}
	if !strings.Contains(usage, "version") {
		t.Fatal("usage does not list the version command")
	}
}
