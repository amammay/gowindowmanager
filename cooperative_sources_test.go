package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
	"testing"

	"github.com/stretchr/testify/require"
)

// The tests in this file pin which entry points reach the cooperative
// coordinator. Upstream's CooperativeResizeCoordinator.allowsResize(from:) allows
// only .keyboardShortcut and .dragToSnap; its CooperativeResizeSourceTests and
// testMenuItemSourceDoesNotCooperate / testMenuItemSourceDoesNotRunCleanup keep
// .menuItem, .url and .titleBar out. Mouse-button executions run as the keyboard
// source upstream, and the green button and new-window placements reach
// execute through the title bar and their own non-snapping paths. Every case
// here runs on fakes: no real window is enumerated or written.

// coopEntry is one entry point of the listener that places the window w.
type coopEntry struct {
	name       string
	cooperates bool
	run        func(t *testing.T, d *coopFakeDesktop, w *coopFakeWindow, action string)
}

func coopEntries() []coopEntry {
	return []coopEntry{
		{"keyboard shortcut", true, func(t *testing.T, d *coopFakeDesktop, w *coopFakeWindow, action string) {
			d.focused = w
			mustShortcut(t, d.session, Shortcut{Key: "left", Modifiers: []string{"ctrl", "option"}, Action: action})
		}},
		{"mouse button", true, func(t *testing.T, d *coopFakeDesktop, w *coopFakeWindow, action string) {
			noErr(t, d.session.performShortcutOnWindow(&coopFakeHandle{window: w}, Shortcut{Key: "left", Modifiers: []string{"ctrl", "option"}, Action: action}))
		}},
		{"drag to snap", true, func(t *testing.T, d *coopFakeDesktop, w *coopFakeWindow, action string) {
			noErr(t, d.session.performWindow(&coopFakeHandle{window: w}, action, nil, "", coop.SourceDragToSnap))
		}},
		{"menu item", false, func(t *testing.T, d *coopFakeDesktop, w *coopFakeWindow, action string) {
			d.focused = w
			noErr(t, d.session.PerformMenu(action))
		}},
		{"url", false, func(t *testing.T, d *coopFakeDesktop, w *coopFakeWindow, action string) {
			d.focused = w
			noErr(t, d.session.PerformURL(action))
		}},
		{"title bar", false, func(t *testing.T, d *coopFakeDesktop, w *coopFakeWindow, action string) {
			noErr(t, d.session.performTitleBarAction(&coopFakeHandle{window: w}, action, false))
		}},
		{"new window", false, func(t *testing.T, d *coopFakeDesktop, w *coopFakeWindow, action string) {
			c := &newWindowController{session: d.session, action: action, logf: func(string, ...any) {}}
			c.apply(&coopFakeHandle{window: w})
		}},
	}
}

// A repeated left-half from each entry point resizes the right neighbour only
// from the cooperating sources, and only those enumerate windows at all.
func TestCooperativeSourcesRepeatedHalf(t *testing.T) {
	for _, entry := range coopEntries() {
		t.Run(entry.name, func(t *testing.T) {
			left, right := sideBySide(true, true)
			d := newCoopFakeDesktop(t, oneDisplay(), SubsequentResize, 0, left, right)
			defer d.close()

			entry.run(t, d, left, "left-half")
			entry.run(t, d, left, "left-half")

			if entry.cooperates {
				if want := (Rect{1706, 0, 854, 1600}); right.frame != want {
					require.FailNowf(t, "test failure", "right neighbour frame = %+v; want %+v", right.frame, want)
				}
				require.NotEqual(t, 0, d.source.calls, "the coordinator never enumerated windows")
				return
			}
			if len(right.writes) != 0 {
				require.FailNowf(t, "test failure", "right neighbour was written %v; this source must not cooperate", right.writes)
			}
			if d.source.calls != 0 {
				require.FailNowf(t, "test failure", "the coordinator enumerated windows %d times; this source must not reach it", d.source.calls)
			}
		})
	}
}

// After a cooperative split, a maximize from a non-cooperating source runs no
// cleanup (upstream's testMenuItemSourceDoesNotRunCleanup), while the keyboard
// source does reach the cleanup pass.
func TestCooperativeSourcesCleanupAfterSplit(t *testing.T) {
	entries := append(coopEntries(), coopEntry{"green button", false, func(t *testing.T, d *coopFakeDesktop, w *coopFakeWindow, action string) {
		require.Equalf(t, string("maximize"), action, "the green button only maximizes, not %s", action)
		noErr(t, d.session.performGreenButtonAction(&coopFakeHandle{window: w}))
	}})
	for _, entry := range entries {
		t.Run(entry.name, func(t *testing.T) {
			left, right := sideBySide(true, true)
			d := newCoopFakeDesktop(t, oneDisplay(), SubsequentResize, 0, left, right)
			defer d.close()

			d.act(left, "left-half")
			d.act(left, "left-half")
			right.writes = nil
			d.source.calls = 0

			entry.run(t, d, left, "maximize")

			if want := (Rect{0, 0, 2560, 1600}); left.frame != want {
				require.FailNowf(t, "test failure", "focused frame = %+v; want %+v", left.frame, want)
			}
			if entry.cooperates {
				require.NotEqual(t, 0, d.source.calls, "the cleanup pass never enumerated windows")
				return
			}
			if len(right.writes) != 0 {
				require.FailNowf(t, "test failure", "right neighbour was written %v; this source must not run cleanup", right.writes)
			}
			if d.source.calls != 0 {
				require.FailNowf(t, "test failure", "the coordinator enumerated windows %d times; this source must not reach it", d.source.calls)
			}
		})
	}
}

// A one-shot command has no window source and no placement history, so it
// cannot host the coordinator: it places the focused window alone, as upstream's
// .url source does. The neighbour is never written.
func TestCooperativeOneShotPlacesFocusedOnly(t *testing.T) {
	left, right := sideBySide(true, true)
	settings := DefaultSettings()
	settings.CooperativeCornerResize = true
	{
		s := newActionSession(settings)
		require.True(t, (s.cooperativeWindows) == (nil), "a one-shot session has a cooperative window source")
	}
	open := func() (historyWindow, error) { return &coopFakeHandle{window: left}, nil }
	displays := func() ([]Display, int, error) { return oneDisplay(), 0, nil }
	for range 2 {
		noErr(t, performOneShotPlacement("left-half", settings, oneShotPlacementDeps{
			open:     open,
			displays: displays,
		}, nil))
	}
	if want := (Rect{0, 0, 1280, 1600}); left.frame != want {
		require.FailNowf(t, "test failure", "focused frame = %+v; want %+v", left.frame, want)
	}
	if len(right.writes) != 0 {
		require.FailNowf(t, "test failure", "one-shot wrote the neighbour %v", right.writes)
	}
}
