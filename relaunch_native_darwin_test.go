//go:build darwin && cgo

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNativeRelaunch runs the relaunch handler that a second launch signals, against
// this process's own real status item and settings window. With relaunchOpensMenu on,
// the status menu opens from a performClick on this process's own status button, is
// probed while it tracks, and is cancelled in this process, as a click elsewhere would
// close it; with hideMenubarIcon on too, the item is added for that one click and
// removed afterwards. With relaunchOpensMenu off, the settings window opens. No input
// is posted to the system, no other application's window is touched, and no login
// item is read or changed (the controller has none). The status item shows in the menu
// bar for a few seconds, so the check runs only with GOWINDOWMANAGER_NATIVE_RELAUNCH=1.
func TestNativeRelaunch(t *testing.T) {
	if os.Getenv("GOWINDOWMANAGER_NATIVE_RELAUNCH") != "1" {
		t.Skip("set GOWINDOWMANAGER_NATIVE_RELAUNCH=1 to open this process's status menu and settings window")
	}
	require.True(t, (len(relaunchCaseResults)) != (0), "the relaunch cases did not run on the main thread")
	for _, c := range relaunchCaseResults {
		t.Run(c.name, func(t *testing.T) {
			for _, line := range c.rec.logs {
				t.Log(line)
			}
			for _, failure := range c.rec.fails {
				assert.Fail(t, failure)
			}
		})
	}
}

var relaunchCaseResults []panelCaseResult

// AppKit must run on the main thread, which TestMain owns, so the cases run there.
func init() {
	if os.Getenv("GOWINDOWMANAGER_NATIVE_RELAUNCH") == "1" {
		mainThreadChecks = append(mainThreadChecks, runNativeRelaunchCases)
	}
}

// relaunchLevelPopMenu is kCGPopUpMenuWindowLevel, as CGWindowLevelForKey reports it.
// The status button's own window is not checked in the window list, since the menu
// bar can host it outside this process.
const relaunchLevelPopMenu = 101

func runNativeRelaunchCases() {
	dir, err := os.MkdirTemp("", "gowindowmanager-relaunch")
	if err != nil {
		r := &recorder{}
		r.Errorf("temp dir: %v", err)
		relaunchCaseResults = append(relaunchCaseResults, panelCaseResult{"setup", r})
		return
	}
	defer os.RemoveAll(dir)
	cases := []struct {
		name      string
		opensMenu bool
		hidden    bool
	}{
		{"OpensMenu", true, false},
		{"OpensMenuWhileIconHidden", true, true},
		{"OpensSettingsWindow", false, false},
		{"OpensSettingsWindowWhileIconHidden", false, true},
	}
	for _, c := range cases {
		r := &recorder{}
		relaunchCase(r, filepath.Join(dir, c.name+".json"), c.opensMenu, c.hidden)
		for deadline := time.Now().Add(time.Second); time.Now().Before(deadline) && len(ownOnscreenWindows()) > 0; {
			spinMainRunLoop(20 * time.Millisecond)
		}
		if own := ownOnscreenWindows(); len(own) != 0 {
			r.Errorf("this process still has on-screen windows after the case: %+v", own)
		}
		relaunchCaseResults = append(relaunchCaseResults, panelCaseResult{c.name, r})
	}
}

func ownWindowsAtLevel(level int) []ownWindow {
	var out []ownWindow
	for _, w := range ownOnscreenWindows() {
		if w.Layer == level {
			out = append(out, w)
		}
	}
	return out
}

func relaunchCase(r *recorder, path string, opensMenu, hidden bool) {
	settings := DefaultSettings()
	settings.RelaunchOpensMenu = opensMenu
	settings.HideMenubarIcon = hidden
	if err := WriteSettingsFile(path, settings); err != nil {
		r.Fatalf("write %s: %v", path, err)
		return
	}
	config, err := loadListenerConfig(path)
	if err != nil {
		r.Fatalf("load %s: %v", path, err)
		return
	}
	if own := ownOnscreenWindows(); len(own) != 0 {
		r.Errorf("this process has %d on-screen windows before the case: %+v", len(own), own)
	}
	session := newActionSession(config)
	session.logf = r.Logf
	todo := newTodoHotkeys(session, config)
	c := &menuBarController{native: newMenuBarNative(), settingsWindow: newSettingsWindowNative(), session: session, todo: todo, configPath: path, logf: r.Logf, quit: func() {}}
	defer c.Close()
	c.Sync(config)
	spinMainRunLoop(300 * time.Millisecond)
	r.Logf("hideMenubarIcon %v: status item started %v before the relaunch", hidden, c.started)
	if c.started == hidden {
		r.Errorf("status item started = %v with hideMenubarIcon %v", c.started, hidden)
	}

	var logs []string
	h := &relaunchHandler{
		configPath: path,
		opensMenu:  func() bool { return config.RelaunchOpensMenu },
		openMenu:   c.OpenMenu,
		openFile:   func(path string) error { return fmt.Errorf("unexpected open of %s", path) },
		logf:       func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) },
	}
	if c.settingsWindow != nil {
		h.openSettings = c.openSettings
	}
	if opensMenu {
		armStatusMenuTest(400 * time.Millisecond)
	}
	began := time.Now()
	err = h.Handle()
	r.Logf("Handle returned %v after %v; logs %q", err, time.Since(began).Round(time.Millisecond), logs)
	if err != nil {
		r.Errorf("Handle: %v", err)
	}
	if len(logs) != 0 {
		r.Errorf("the relaunch logged %q; want no fallback", logs)
	}

	if opensMenu {
		p, ok := takeStatusMenuProbe()
		r.Logf("menu probe: clicked %v began %v visible item %v app active %v; %d items (%d shown), %d menu windows, menu %s below button %s",
			p.Clicked, p.Began, p.ItemVisible, p.AppActive, p.MenuItems, p.VisibleItems, p.MenuWindows, panelRect(p.MenuBounds), panelRect(p.ButtonBounds))
		if !ok || !p.Began {
			r.Errorf("the status menu did not track (clicked %v, began %v, recorded %v)", p.Clicked, p.Began, ok)
			return
		}
		if !p.ItemVisible || p.MenuWindows < 1 || p.VisibleItems < 5 {
			r.Errorf("item visible %v, %d menu windows, %d shown items; want a visible item and its open menu", p.ItemVisible, p.MenuWindows, p.VisibleItems)
		}
		// Upstream's openMenu adds a hidden item and clicks it at once, before the menu
		// bar has placed it, so the menu's position is checked only for a shown item.
		if !hidden && (p.ButtonBounds.Width <= 0 || p.MenuBounds.X > p.ButtonBounds.X+p.ButtonBounds.Width || p.MenuBounds.X+p.MenuBounds.Width < p.ButtonBounds.X) {
			r.Errorf("menu %s does not open under the status button %s", panelRect(p.MenuBounds), panelRect(p.ButtonBounds))
		}
		if p.AppActive {
			r.Error("opening the status menu activated this process")
		}
		spinMainRunLoop(300 * time.Millisecond)
		if menus := ownWindowsAtLevel(relaunchLevelPopMenu); len(menus) != 0 {
			r.Errorf("the menu is still on screen after it was cancelled: %+v", menus)
		}
		if c.started == hidden {
			r.Errorf("the controller's item started = %v after the relaunch with hideMenubarIcon %v", c.started, hidden)
		}
		return
	}

	var windows []ownWindow
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		spinMainRunLoop(50 * time.Millisecond)
		if windows = ownWindowsAtLevel(0); len(windows) > 0 {
			break
		}
	}
	r.Logf("settings route: %d normal-level windows %+v", len(windows), windows)
	if len(windows) != 1 || windows[0].Bounds.Width < 300 || windows[0].Bounds.Height < 200 {
		r.Errorf("want the settings window as this process's one normal-level window, got %+v", windows)
	}
	if menus := ownWindowsAtLevel(relaunchLevelPopMenu); len(menus) != 0 {
		r.Errorf("the status menu opened on the settings route: %+v", menus)
	}
	c.settingsWindow.Close()
}
