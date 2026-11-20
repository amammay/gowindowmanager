package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	if _, err := editSettingsFile(path, WriteSettingsFile, func(s *SettingsSnapshot) bool {
		s.HideMenubarIcon = hide
		return true
	}); err != nil {
		t.Fatal(err)
	}
}

func TestMenuBarHiddenSettingCreatesNoItem(t *testing.T) {
	r := newMenuRig(t, false, hiddenMenuSettings())
	if r.native.starts != 0 || len(r.native.menus) != 0 || r.native.presenters != 0 || r.native.stops != 0 {
		t.Fatalf("hidden item touched the native side: starts=%d menus=%d presenters=%d stops=%d",
			r.native.starts, len(r.native.menus), r.native.presenters, r.native.stops)
	}
	if r.c.started {
		t.Fatal("controller started a hidden item")
	}
}

func TestMenuBarReloadTogglesItem(t *testing.T) {
	r := newMenuRig(t, true, menuTestSettings())
	if r.native.starts != 1 || len(r.native.menus) != 1 {
		t.Fatalf("visible item: starts=%d menus=%d", r.native.starts, len(r.native.menus))
	}
	setHideMenubarIcon(t, r.path, true)
	hidden, err := loadListenerConfig(r.path)
	if err != nil {
		t.Fatal(err)
	}
	r.c.Sync(hidden)
	if r.c.started || r.native.stops != 1 {
		t.Fatalf("reload to hidden: started=%v stops=%d", r.c.started, r.native.stops)
	}
	setHideMenubarIcon(t, r.path, false)
	shown, err := loadListenerConfig(r.path)
	if err != nil {
		t.Fatal(err)
	}
	r.c.Sync(shown)
	if !r.c.started || r.native.starts != 2 || len(r.native.menus) != 2 {
		t.Fatalf("reload to shown: started=%v starts=%d menus=%d", r.c.started, r.native.starts, len(r.native.menus))
	}
}

func TestMenuBarRemovalWritesSettingAndReloads(t *testing.T) {
	r := newMenuRig(t, true, menuTestSettings())
	r.native.removed = true
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	if r.reloads != 1 {
		t.Fatalf("reloads = %d, want 1", r.reloads)
	}
	if !r.fileSettings(t).HideMenubarIcon {
		t.Fatal("removal did not write hideMenubarIcon")
	}
	if r.c.started || r.native.stops != 1 {
		t.Fatalf("removed item still started: started=%v stops=%d", r.c.started, r.native.stops)
	}
	starts := r.native.starts
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	if r.native.starts != starts {
		t.Fatal("an idle poll brought the removed item back")
	}
}

func TestMenuBarRemovalWithoutConfigStaysHiddenForSession(t *testing.T) {
	r := newMenuRig(t, false, menuTestSettings())
	r.native.removed = true
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	if r.reloads != 0 || r.c.started || r.native.stops != 1 {
		t.Fatalf("reloads=%d started=%v stops=%d", r.reloads, r.c.started, r.native.stops)
	}
	if !logsContain(r.logs, "stays hidden for this session") {
		t.Fatalf("logs = %q, want the session-only notice", r.logs)
	}
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	if r.native.starts != 1 {
		t.Fatalf("starts = %d; the item came back without a settings change", r.native.starts)
	}
}

func TestMenuBarRemovalReturnsReloadError(t *testing.T) {
	r := newMenuRig(t, true, menuTestSettings())
	want := errors.New("reload refused")
	r.c.reload = func() error { return want }
	r.native.removed = true
	if err := r.c.Poll(); !errors.Is(err, want) {
		t.Fatalf("err = %v, want the reload error", err)
	}
}

func TestMenuBarOpenMenuAddsHiddenItemForOneClick(t *testing.T) {
	r := newMenuRig(t, true, hiddenMenuSettings())
	r.native.onButtonClick = func() {
		r.native.clicks = append(r.native.clicks, menuBarClick{Tag: menuTagLaunchAtLogin})
	}
	if err := r.c.OpenMenu(); err != nil {
		t.Fatal(err)
	}
	if r.native.starts != 1 || len(r.native.menus) != 1 {
		t.Fatalf("opening the hidden item: starts=%d menus=%d", r.native.starts, len(r.native.menus))
	}
	if r.native.buttonClicks != 1 {
		t.Fatalf("buttonClicks = %d, want 1", r.native.buttonClicks)
	}
	if !logsContain(r.logs, "Launch at Login unavailable") {
		t.Fatalf("the queued click did not run: logs = %q", r.logs)
	}
	if r.c.started || r.native.stops != 1 {
		t.Fatalf("hidden item left in the menu bar: started=%v stops=%d", r.c.started, r.native.stops)
	}
}

func TestMenuBarOpenMenuKeepsVisibleItem(t *testing.T) {
	r := newMenuRig(t, false, menuTestSettings())
	if err := r.c.OpenMenu(); err != nil {
		t.Fatal(err)
	}
	if r.native.buttonClicks != 1 || r.native.stops != 0 || !r.c.started {
		t.Fatalf("visible item: clicks=%d stops=%d started=%v", r.native.buttonClicks, r.native.stops, r.c.started)
	}
}

func TestMenuBarOpenMenuStartFailureOpensNothing(t *testing.T) {
	r := newMenuRig(t, false, hiddenMenuSettings())
	r.native.startErr = errors.New("no status bar")
	if err := r.c.OpenMenu(); err == nil {
		t.Fatal("expected the start failure")
	}
	if r.native.buttonClicks != 0 {
		t.Fatalf("clicked an item that did not start: %d", r.native.buttonClicks)
	}
}

func TestSettingsDecodeHideMenubarIconAndRelaunchOpensMenu(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	settings := DefaultSettings()
	settings.HideMenubarIcon = true
	settings.RelaunchOpensMenu = true
	if err := WriteSettingsFile(path, settings); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"hideMenubarIcon": true`) || !strings.Contains(string(data), `"relaunchOpensMenu": true`) {
		t.Fatalf("written file does not spell the keys: %s", data)
	}
	cfg, err := loadListenerConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.HideMenubarIcon || !cfg.RelaunchOpensMenu {
		t.Fatalf("decoded hideMenubarIcon=%v relaunchOpensMenu=%v", cfg.HideMenubarIcon, cfg.RelaunchOpensMenu)
	}
	defaults := DefaultSettings()
	if defaults.HideMenubarIcon || defaults.RelaunchOpensMenu {
		t.Fatal("hideMenubarIcon and relaunchOpensMenu must default to false")
	}
}
