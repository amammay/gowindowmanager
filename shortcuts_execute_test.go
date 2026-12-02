package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInvalidActionGroupConfigIsRejectedBeforeListenerStarts(t *testing.T) {
	path := t.TempDir() + "/invalid.json"
	noErr(t, os.WriteFile(path, []byte(`{"version":1,"shortcuts":[{"key":"A","modifiers":["cmd"],"action":"left","actions":["right"]}]}`), 0600))
	listens := 0
	err := execute([]string{"listen", "--config", path}, io.Discard, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
		listens++
		return nil
	})
	if err == nil || listens != 0 {
		t.Fatalf("error=%v listener starts=%d; want rejected before listener starts", err, listens)
	}
}

func TestInvalidConfigDoesNotStartListener(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "settings-*.json")
	require.NoError(t, err)
	{
		_, err := file.WriteString(`{"version":9}`)
		require.NoError(t, err)
	}
	noErr(t, file.Close())
	started := false
	err = execute([]string{"listen", "--config", file.Name()}, io.Discard, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
		started = true
		return nil
	})
	if err == nil || started {
		t.Fatalf("invalid config result err=%v listenerStarted=%v", err, started)
	}
}

func TestVersionedSettingsReachListenerSnapshot(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "settings-*.json")
	require.NoError(t, err)
	{
		_, err := file.WriteString(`{"version":1,"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left"}],"subsequentExecutionMode":"resize"}`)
		require.NoError(t, err)
	}
	noErr(t, file.Close())
	started := false
	err = execute([]string{"listen", "--config", file.Name()}, io.Discard, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(_ context.Context, settings listenerConfig, _ *listenerReload, _ listenOptions, _ func(error)) error {
		started = true
		if len(settings.Shortcuts) != 1 || settings.Shortcuts[0].Key != "A" || settings.Shortcuts[0].Action != "left-half" || settings.SubsequentExecutionMode != SubsequentResize {
			t.Fatalf("listener received incorrect settings snapshot: %+v", settings)
		}
		return nil
	})
	if err != nil || !started {
		t.Fatalf("execute err=%v listenerStarted=%v", err, started)
	}
}

func TestParseListenConfigArgs(t *testing.T) {
	cmd, path, help, err := parseCommand([]string{"listen", "--config", "/tmp/keys.json"})
	if err != nil || help || cmd != "listen" || path != "/tmp/keys.json" {
		t.Fatalf("got %q %q %v %v", cmd, path, help, err)
	}
	{
		_, _, _, err := parseCommand([]string{"listen", "--config"})
		require.Error(t, err, "expected malformed config args to fail")
	}
	cmd, path, help, err = parseCommand([]string{"specified", "--config", "/tmp/settings.json"})
	if err != nil || help || cmd != "specified" || path != "/tmp/settings.json" {
		t.Fatalf("one-shot config got %q %q %v %v", cmd, path, help, err)
	}
	{
		_, _, _, err := parseCommand([]string{"actions", "--config", "/tmp/settings.json"})
		require.Error(t, err, "actions must not accept a settings file")
	}
}

func TestOneShotConfigRoutingAndValidationBeforeAction(t *testing.T) {
	writeConfig := func(contents string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "settings.json")
		noErr(t, os.WriteFile(path, []byte(contents), 0o600))
		return path
	}

	t.Run("versioned settings reach action", func(t *testing.T) {
		path := writeConfig(`{"version":1,"specifiedWidth":900,"specifiedHeight":700,"subsequentExecutionMode":"resize","screensOrderedByX":1}`)
		called := false
		err := execute([]string{"specified", "--config", path}, io.Discard, io.Discard, func(action string, settings SettingsSnapshot) error {
			called = true
			if action != "specified" || settings.SpecifiedWidth != 900 || settings.SpecifiedHeight != 700 || settings.SubsequentExecutionMode != SubsequentResize || settings.ScreensOrderedByX != screenOrderingMidX {
				t.Fatalf("action=%q settings=%+v", action, settings)
			}
			return nil
		}, nil)
		if err != nil || !called {
			t.Fatalf("execute err=%v actionCalled=%v", err, called)
		}
	})

	t.Run("legacy settings reach action", func(t *testing.T) {
		path := writeConfig(`{"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left"}]}`)
		called := false
		err := execute([]string{"left-half", "--config", path}, io.Discard, io.Discard, func(_ string, settings SettingsSnapshot) error {
			called = true
			if len(settings.Shortcuts) != 1 || settings.Shortcuts[0].Action != "left-half" {
				t.Fatalf("settings=%+v", settings)
			}
			return nil
		}, nil)
		if err != nil || !called {
			t.Fatalf("execute err=%v actionCalled=%v", err, called)
		}
	})

	t.Run("invalid config prevents action", func(t *testing.T) {
		path := writeConfig(`{"version":1,"specifiedWidth":null}`)
		called := false
		err := execute([]string{"specified", "--config", path}, io.Discard, io.Discard, func(string, SettingsSnapshot) error {
			called = true
			return nil
		}, nil)
		if err == nil || called {
			t.Fatalf("execute err=%v actionCalled=%v", err, called)
		}
	})

	t.Run("no config preserves default action settings", func(t *testing.T) {
		called := false
		err := execute([]string{"right"}, io.Discard, io.Discard, func(action string, settings SettingsSnapshot) error {
			called = true
			defaults := DefaultSettings()
			if action != "right" || settings.SpecifiedWidth != defaults.SpecifiedWidth || settings.SizeOffset != defaults.SizeOffset || settings.SubsequentExecutionMode != SubsequentNone {
				t.Fatalf("action=%q settings=%+v defaults=%+v", action, settings, defaults)
			}
			return nil
		}, nil)
		if err != nil || !called {
			t.Fatalf("execute err=%v actionCalled=%v", err, called)
		}
	})
}

func TestExecuteEnablesReloadOnlyForExplicitConfig(t *testing.T) {
	var defaultReload *listenerReload
	err := execute([]string{"listen"}, io.Discard, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(_ context.Context, _ listenerConfig, reload *listenerReload, _ listenOptions, _ func(error)) error {
		defaultReload = reload
		return nil
	})
	if err != nil || defaultReload != nil {
		t.Fatalf("default listener reload=%+v err=%v", defaultReload, err)
	}
	path := t.TempDir() + "/config.json"
	noErr(t, os.WriteFile(path, []byte(`{"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left"}]}`), 0600))
	var configReload *listenerReload
	err = execute([]string{"listen", "--config", path}, io.Discard, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(_ context.Context, _ listenerConfig, reload *listenerReload, _ listenOptions, _ func(error)) error {
		configReload = reload
		return nil
	})
	if err != nil || configReload == nil || configReload.load == nil || configReload.signals == nil {
		t.Fatalf("explicit-config reload=%+v err=%v", configReload, err)
	}
	loaded, err := configReload.load()
	if err != nil || len(loaded.Shortcuts) != 1 || loaded.Shortcuts[0].Key != "A" {
		t.Fatalf("reload loader returned %+v, err=%v", loaded, err)
	}
}
