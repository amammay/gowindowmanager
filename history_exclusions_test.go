package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConfiguredOrderingRoutesOneShotAndCycleMonitor(t *testing.T) {
	a := Display{Frame: Rect{X: 0, Y: 100, Width: 100, Height: 100}, Visible: Rect{X: 0, Y: 100, Width: 100, Height: 100}}
	b := Display{Frame: Rect{X: 40, Y: 100, Width: 400, Height: 100}, Visible: Rect{X: 40, Y: 100, Width: 400, Height: 100}}
	c := Display{Frame: Rect{X: 150, Y: 0, Width: 80, Height: 80}, Visible: Rect{X: 150, Y: 0, Width: 80, Height: 80}}
	displays := []Display{a, b, c}
	window := Rect{X: 10, Y: 110, Width: 20, Height: 20}

	settings := DefaultSettings()
	settings.ScreensOrderedByX = screenOrderingMidX
	oneShot, err := newActionSession(settings).staticPlacement(window, displays, 0, "next-display")
	require.NoError(t, err)
	{
		want := transferRect(window, a.Visible, c.Visible, 4)
		require.Equalf(t, want, oneShot, "configured one-shot next-display = %+v, want %+v", oneShot, want)
	}

	settings.SubsequentExecutionMode = SubsequentCycleMonitor
	state := fakeState("display-order", window)
	backend := windowBackend(state, 2, displays)
	session := newActionSession(settings)
	session.open, session.displays = backend.open, backend.displays
	defer session.Close()
	mustPerform(t, session, "left-half", "left-half")
	wantFrame(t, state, Rect{X: 150, Y: 0, Width: 40, Height: 80}, "configured cycle-monitor destination")

	settings.SubsequentExecutionMode = SubsequentAcrossMonitor
	state = fakeState("across-order", window)
	backend = windowBackend(state, 2, displays)
	session = newActionSession(settings)
	session.open, session.displays = backend.open, backend.displays
	defer session.Close()
	mustPerform(t, session, "left-half", "left-half")
	wantFrame(t, state, Rect{X: 240, Y: 100, Width: 200, Height: 100}, "configured across-monitor destination")
}

func TestDisabledAppsSkipBeforeListenerHistoryOrPlacement(t *testing.T) {
	state := fakeState("editor", Rect{10, 20, 300, 200})
	state.bundleID, state.bundleAvailable = "com.example.editor", true
	backend := windowBackend(state, 1, singleDisplay)
	session := newActionSession(DefaultSettings())
	session.open, session.displays = backend.open, backend.displays
	session.disabledApps = []string{"com.example.editor"}
	err := session.Perform("left-half")
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "com.example.editor"), "expected exclusion error, got %v", err)
	if len(session.states) != 0 || state.sameCalls != 0 || state.applyCalls != 0 || backend.displayCalls != 0 {
		require.FailNowf(t, "test failure", "excluded action had side effects: states=%d same=%d apply=%d displays=%d", len(session.states), state.sameCalls, state.applyCalls, backend.displayCalls)
	}
	if state.closed != 1 {
		require.FailNowf(t, "test failure", "excluded focused handle closed %d times, want 1", state.closed)
	}
}

func TestDisabledAppsMissingMetadataFailsClosedOnlyWhenConfigured(t *testing.T) {
	state := fakeState("unknown", Rect{10, 20, 300, 200})
	window := &fakeWindow{state: state, snapshot: state.frame}
	{
		err := checkApplicationAllowed(window, nil)
		require.NoErrorf(t, err, "empty exclusions require no metadata: %v", err)
	}
	err := checkApplicationAllowed(window, []string{"com.example.blocked"})
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "bundle identifier is unavailable"), "expected fail-closed metadata error, got %v", err)
}

func TestDisabledAppsAllowsNonmatchingBundleID(t *testing.T) {
	state := fakeState("editor", Rect{10, 20, 300, 200})
	state.bundleID, state.bundleAvailable = "com.example.editor", true
	backend := windowBackend(state, 1, singleDisplay)
	session := newActionSession(DefaultSettings())
	session.open, session.displays = backend.open, backend.displays
	session.disabledApps = []string{"com.example.other"}
	mustPerform(t, session, "left-half")
	if state.applyCalls != 1 || len(session.states) != 1 {
		require.FailNowf(t, "test failure", "nonexcluded action: apply=%d history=%d", state.applyCalls, len(session.states))
	}
}

func TestOneShotDisabledAppsSkipsBeforeDisplayQueryOrApply(t *testing.T) {
	state := fakeState("editor", Rect{10, 20, 300, 200})
	state.bundleID, state.bundleAvailable = "com.example.editor", true
	window := &fakeWindow{state: state, snapshot: state.frame}
	displayCalls := 0
	settings := DefaultSettings()
	settings.DisabledApps = []string{"com.example.editor"}
	err := performOneShotAction("left-half", settings, func() (historyWindow, error) { return window, nil }, func() ([]Display, int, error) {
		displayCalls++
		return singleDisplay, 0, nil
	})
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "com.example.editor"), "expected exclusion error, got %v", err)
	if displayCalls != 0 || state.applyCalls != 0 || state.closed != 1 {
		require.FailNowf(t, "test failure", "excluded one-shot side effects: displays=%d apply=%d closed=%d", displayCalls, state.applyCalls, state.closed)
	}
}

func TestDisabledAppsShortcutLeavesExistingHistoryUnchanged(t *testing.T) {
	original := Rect{10, 20, 300, 200}
	state := fakeState("editor", original)
	state.bundleID, state.bundleAvailable = "com.example.editor", true
	backend := windowBackend(state, 3, singleDisplay)
	session := newActionSession(DefaultSettings())
	session.open, session.displays = backend.open, backend.displays
	defer session.Close()
	mustPerform(t, session, "left-half")
	before := *session.states[0]
	displays, applies, compares := backend.displayCalls, state.applyCalls, state.sameCalls
	session.disabledApps = []string{"com.example.editor"}
	shortcut := Shortcut{Key: "A", Modifiers: []string{"Command"}, Actions: []string{"right-half", "maximize"}}
	{
		err := session.PerformShortcut(shortcut)
		require.Error(t, err, "excluded shortcut succeeded")
	}
	require.False(t, *session.states[0] != before || backend.displayCalls != displays || state.applyCalls != applies || state.sameCalls != compares, "excluded shortcut changed history or queried displays")
	session.disabledApps = nil
	mustPerform(t, session, "restore")
	wantFrame(t, state, original, "restore after re-enabling")
}

func TestUpdateSettingsPreservesSessionHistory(t *testing.T) {
	oldSettings := DefaultSettings()
	session := newActionSession(oldSettings)
	state := &historyState{restoreFrame: Rect{X: 1, Y: 2, Width: 3, Height: 4}, halfCycleIndex: 2}
	session.states = []*historyState{state}
	var routedActions []string
	var routedPolicies [][]string
	session.activeAppArrangement = func(action string, disabledApps []string, _ float64, _ screenEdgeGaps) error {
		routedActions = append(routedActions, action)
		routedPolicies = append(routedPolicies, append([]string(nil), disabledApps...))
		return nil
	}
	open := func() (historyWindow, error) { return nil, nil }
	displays := func() ([]Display, int, error) { return nil, 0, nil }
	session.open, session.displays = open, displays
	newSettings := oldSettings
	newSettings.SpecifiedWidth = 2400
	newSettings.SubsequentExecutionMode = SubsequentAcrossMonitor
	newSettings.DisabledApps = []string{"com.example.editor"}
	session.UpdateSettings(newSettings)
	require.Falsef(t, session.specifiedWidth != 2400 || session.subsequentExecutionMode != SubsequentAcrossMonitor, "settings not updated: %+v", session)
	if len(session.disabledApps) != 1 || session.disabledApps[0] != "com.example.editor" {
		require.FailNowf(t, "test failure", "exclusion policy not updated: %v", session.disabledApps)
	}
	for _, action := range []string{"tile-active-app", "cascade-active-app"} {
		{
			err := session.Perform(action)
			require.NoErrorf(t, err, "%s callback after reload err=%v", action, err)
		}
	}
	require.Falsef(t, !reflect.DeepEqual(routedActions, []string{"tile-active-app", "cascade-active-app"}) || len(routedPolicies) != 2, "batch callback routes=%v policies=%v", routedActions, routedPolicies)
	for _, policy := range routedPolicies {
		require.Equalf(t, []string{"com.example.editor"}, policy, "batch callback policy after reload=%v", policy)
	}
	if len(session.states) != 1 || session.states[0] != state || state.restoreFrame.Width != 3 || state.halfCycleIndex != 2 {
		require.FailNowf(t, "test failure", "history lost during update: %+v", session.states)
	}
	{
		_, err := session.open()
		require.NoErrorf(t, err, "open provider was not preserved: %v", err)
	}
	{
		_, _, err := session.displays()
		require.NoErrorf(t, err, "display provider was not preserved: %v", err)
	}
}
