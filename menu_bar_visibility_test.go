package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// hiddenMenuSettings is menuTestSettings with hideMenubarIcon on.
func hiddenMenuSettings() SettingsSnapshot {
	s := menuTestSettings()
	s.HideMenubarIcon = true
	return s
}

// logsContain reports whether one of the logged lines has text.
func logsContain(logs []string, text string) bool {
	for _, line := range logs {
		if strings.Contains(line, text) {
			return true
		}
	}
	return false
}

// setHideMenubarIcon writes hideMenubarIcon to a settings file, as the menu does.
func setHideMenubarIcon(t *testing.T, path string, hide bool) {
	t.Helper()
	{
		_, err := editSettingsFile(path, WriteSettingsFile, func(s *SettingsSnapshot) bool {
			s.HideMenubarIcon = hide
			return true
		})
		require.NoError(t, err)
	}
}

func TestMenuBarHiddenSettingCreatesNoItem(t *testing.T) {
	r := newMenuRig(t, false, hiddenMenuSettings())
	if r.native.starts != 0 || len(r.native.menus) != 0 || r.native.presenters != 0 || r.native.stops != 0 {
		require.FailNowf(t, "test failure", "hidden item touched the native side: starts=%d menus=%d presenters=%d stops=%d", r.native.starts, len(r.native.menus), r.native.presenters, r.native.stops)
	}
	require.False(t, r.c.started, "controller started a hidden item")
}

func TestMenuBarReloadTogglesItem(t *testing.T) {
	r := newMenuRig(t, true, menuTestSettings())
	if r.native.starts != 1 || len(r.native.menus) != 1 {
		require.FailNowf(t, "test failure", "visible item: starts=%d menus=%d", r.native.starts, len(r.native.menus))
	}
	setHideMenubarIcon(t, r.path, true)
	hidden, err := loadListenerConfig(r.path)
	require.NoError(t, err)
	r.c.Sync(hidden)
	if r.c.started || r.native.stops != 1 {
		require.FailNowf(t, "test failure", "reload to hidden: started=%v stops=%d", r.c.started, r.native.stops)
	}
	setHideMenubarIcon(t, r.path, false)
	shown, err := loadListenerConfig(r.path)
	require.NoError(t, err)
	r.c.Sync(shown)
	if !r.c.started || r.native.starts != 2 || len(r.native.menus) != 2 {
		require.FailNowf(t, "test failure", "reload to shown: started=%v starts=%d menus=%d", r.c.started, r.native.starts, len(r.native.menus))
	}
}

func TestMenuBarRemovalWritesSettingAndReloads(t *testing.T) {
	r := newMenuRig(t, true, menuTestSettings())
	r.native.removed = true
	noErr(t, r.c.Poll())
	if r.reloads != 1 {
		require.FailNowf(t, "test failure", "reloads = %d, want 1", r.reloads)
	}
	require.True(t, r.fileSettings(t).HideMenubarIcon, "removal did not write hideMenubarIcon")
	if r.c.started || r.native.stops != 1 {
		require.FailNowf(t, "test failure", "removed item still started: started=%v stops=%d", r.c.started, r.native.stops)
	}
	starts := r.native.starts
	noErr(t, r.c.Poll())
	require.Equal(t, starts, r.native.starts, "an idle poll brought the removed item back")
}

func TestMenuBarRemovalWithoutConfigStaysHiddenForSession(t *testing.T) {
	r := newMenuRig(t, false, menuTestSettings())
	r.native.removed = true
	noErr(t, r.c.Poll())
	if r.reloads != 0 || r.c.started || r.native.stops != 1 {
		require.FailNowf(t, "test failure", "reloads=%d started=%v stops=%d", r.reloads, r.c.started, r.native.stops)
	}
	if !logsContain(r.logs, "stays hidden for this session") {
		require.FailNowf(t, "test failure", "logs = %q, want the session-only notice", r.logs)
	}
	noErr(t, r.c.Poll())
	if r.native.starts != 1 {
		require.FailNowf(t, "test failure", "starts = %d; the item came back without a settings change", r.native.starts)
	}
}

func TestMenuBarRemovalReturnsReloadError(t *testing.T) {
	r := newMenuRig(t, true, menuTestSettings())
	want := errors.New("reload refused")
	r.c.reload = func() error { return want }
	r.native.removed = true
	{
		err := r.c.Poll()
		require.ErrorIsf(t, err, want, "err = %v, want the reload error", err)
	}
}

func TestMenuBarOpenMenuAddsHiddenItemForOneClick(t *testing.T) {
	r := newMenuRig(t, true, hiddenMenuSettings())
	r.native.onButtonClick = func() {
		r.native.clicks = append(r.native.clicks, menuBarClick{Tag: menuTagLaunchAtLogin})
	}
	noErr(t, r.c.OpenMenu())
	if r.native.starts != 1 || len(r.native.menus) != 1 {
		require.FailNowf(t, "test failure", "opening the hidden item: starts=%d menus=%d", r.native.starts, len(r.native.menus))
	}
	if r.native.buttonClicks != 1 {
		require.FailNowf(t, "test failure", "buttonClicks = %d, want 1", r.native.buttonClicks)
	}
	if !logsContain(r.logs, "Launch at Login unavailable") {
		require.FailNowf(t, "test failure", "the queued click did not run: logs = %q", r.logs)
	}
	if r.c.started || r.native.stops != 1 {
		require.FailNowf(t, "test failure", "hidden item left in the menu bar: started=%v stops=%d", r.c.started, r.native.stops)
	}
}

func TestMenuBarOpenMenuKeepsVisibleItem(t *testing.T) {
	r := newMenuRig(t, false, menuTestSettings())
	noErr(t, r.c.OpenMenu())
	if r.native.buttonClicks != 1 || r.native.stops != 0 || !r.c.started {
		require.FailNowf(t, "test failure", "visible item: clicks=%d stops=%d started=%v", r.native.buttonClicks, r.native.stops, r.c.started)
	}
}

func TestMenuBarOpenMenuStartFailureOpensNothing(t *testing.T) {
	r := newMenuRig(t, false, hiddenMenuSettings())
	r.native.startErr = errors.New("no status bar")
	{
		err := r.c.OpenMenu()
		require.Error(t, err, "expected the start failure")
	}
	if r.native.buttonClicks != 0 {
		require.FailNowf(t, "test failure", "clicked an item that did not start: %d", r.native.buttonClicks)
	}
}

func TestSettingsDecodeHideMenubarIconAndRelaunchOpensMenu(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	settings := DefaultSettings()
	settings.HideMenubarIcon = true
	settings.RelaunchOpensMenu = true
	noErr(t, WriteSettingsFile(path, settings))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Falsef(t, !strings.Contains(string(data), `"hideMenubarIcon": true`) || !strings.Contains(string(data), `"relaunchOpensMenu": true`), "written file does not spell the keys: %s", data)
	cfg, err := loadListenerConfig(path)
	require.NoError(t, err)
	require.Falsef(t, !cfg.HideMenubarIcon || !cfg.RelaunchOpensMenu, "decoded hideMenubarIcon=%v relaunchOpensMenu=%v", cfg.HideMenubarIcon, cfg.RelaunchOpensMenu)
	defaults := DefaultSettings()
	require.False(t, defaults.HideMenubarIcon || defaults.RelaunchOpensMenu, "hideMenubarIcon and relaunchOpensMenu must default to false")
}
