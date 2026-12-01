package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// missionControlSession builds a fake listener session with one window "w" at
// the top-left of cursorTwoDisplays and three queued presses of it. The
// detector and enabled flag are injected; logs collects suppression notices.
func missionControlSession(enabled bool, detector func() bool, logs *[]string) (*actionSession, *fakeWindowState, *fakeHistoryBackend) {
	w := fakeState("w", Rect{100, 100, 300, 300})
	b := windowBackend(w, 3, cursorTwoDisplays)
	s := newFakeSession(b, false)
	s.ignoreShortcutsInMissionControl = enabled
	s.missionControlActive = detector
	if logs != nil {
		s.logf = func(format string, args ...any) { *logs = append(*logs, fmt.Sprintf(format, args...)) }
	}
	return s, w, b
}

var leftHalfShortcut = Shortcut{Key: "Left", Modifiers: []string{"Control", "Option"}, Action: "left-half"}

func fixedDetector(active bool) func() bool { return func() bool { return active } }

func TestMissionControlSuppressesKeyboardShortcut(t *testing.T) {
	var logs []string
	s, w, b := missionControlSession(true, fixedDetector(true), &logs)
	defer s.Close()
	original := w.frame
	{
		err := s.PerformShortcut(leftHalfShortcut)
		require.NoErrorf(t, err, "suppressed shortcut returned %v; want nil", err)
	}
	wantFrame(t, w, original, "suppressed shortcut moved window to")
	if len(b.next) != 3 {
		require.FailNowf(t, "test failure", "suppressed shortcut opened the focused window (%d presses left)", len(b.next))
	}
	if len(s.states) != 0 {
		require.FailNowf(t, "test failure", "suppressed shortcut recorded history: %d states", len(s.states))
	}
	{
		want := []string{"ignoring left-half while Mission Control is active"}
		require.Equalf(t, strings.Join(want, "|"), strings.Join(logs, "|"), "logs = %q; want %q", logs, want)
	}
}

func TestMissionControlSuppressesWholeActionGroup(t *testing.T) {
	s, w, b := missionControlSession(true, fixedDetector(true), nil)
	defer s.Close()
	group := Shortcut{Key: "Left", Modifiers: []string{"Control", "Option"}, Actions: []string{"left-half", "right-half"}}
	original := w.frame
	mustShortcut(t, s, group)
	if w.frame != original || len(b.next) != 3 {
		require.FailNowf(t, "test failure", "suppressed action group touched the window: frame %+v, presses left %d", w.frame, len(b.next))
	}
}

func TestMissionControlNotSuppressedWhenDisabledOrInactive(t *testing.T) {
	for _, tc := range []struct {
		name    string
		enabled bool
		active  bool
	}{
		{"disabled while active", false, true},
		{"enabled while inactive", true, false},
		{"disabled while inactive", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs []string
			s, w, _ := missionControlSession(tc.enabled, fixedDetector(tc.active), &logs)
			defer s.Close()
			mustShortcut(t, s, leftHalfShortcut)
			wantFrame(t, w, Rect{0, 0, 500, 800}, "left-half")
			require.Emptyf(t, logs, "unexpected suppression log: %q", logs)
		})
	}
}

func TestMissionControlDetectorNotConsultedWhenDisabled(t *testing.T) {
	calls := 0
	s, _, _ := missionControlSession(false, func() bool { calls++; return true }, nil)
	defer s.Close()
	mustShortcut(t, s, leftHalfShortcut)
	require.Equalf(t, 0, calls, "detector consulted %d times with the setting off; want 0", calls)
}

func TestMissionControlNonKeyboardPathNotSuppressed(t *testing.T) {
	// Perform is the non-keyboard entry; it must act even while Mission Control
	// is active and the setting is on.
	var logs []string
	s, w, _ := missionControlSession(true, fixedDetector(true), &logs)
	defer s.Close()
	mustPerform(t, s, "left-half")
	wantFrame(t, w, Rect{0, 0, 500, 800}, "non-keyboard left-half")
	require.Emptyf(t, logs, "non-keyboard path logged suppression: %q", logs)
}

func TestMissionControlOneShotNotSuppressed(t *testing.T) {
	// One-shot commands build their own session without a detector, so an
	// enabled setting still places the window.
	w := fakeState("w", Rect{100, 100, 300, 300})
	b := windowBackend(w, 1, cursorTwoDisplays)
	settings := DefaultSettings()
	settings.IgnoreShortcutsInMissionControl = true
	{
		s := newActionSession(settings)
		require.Nil(t, s.missionControlActive, "one-shot session has a Mission Control detector")
	}
	getDisplays := func() ([]Display, int, error) { return cursorTwoDisplays, 0, nil }
	noErr(t, performOneShotPlacement("left-half", settings, oneShotPlacementDeps{
		open:     b.open,
		displays: getDisplays,
	}, nil))
	wantFrame(t, w, Rect{0, 0, 500, 800}, "one-shot left-half")
}

func TestMissionControlSurvivesSettingsReload(t *testing.T) {
	var logs []string
	s, w, _ := missionControlSession(false, fixedDetector(true), &logs)
	defer s.Close()
	mustShortcut(t, s, leftHalfShortcut)
	require.Emptyf(t, logs, "setting off suppressed: %q", logs)

	on := DefaultSettings()
	on.IgnoreShortcutsInMissionControl = true
	s.UpdateSettings(on)
	require.False(t, s.missionControlActive == nil || s.logf == nil, "UpdateSettings dropped the detector or log sink")
	before := w.frame
	mustShortcut(t, s, Shortcut{Key: "Right", Modifiers: []string{"Control", "Option"}, Action: "right-half"})
	if w.frame != before || len(logs) != 1 {
		require.FailNowf(t, "test failure", "after enabling: frame %+v (was %+v), logs %q", w.frame, before, logs)
	}

	off := DefaultSettings()
	off.IgnoreShortcutsInMissionControl = false
	s.UpdateSettings(off)
	mustShortcut(t, s, Shortcut{Key: "Right", Modifiers: []string{"Control", "Option"}, Action: "right-half"})
	wantFrame(t, w, Rect{500, 0, 500, 800}, "after disabling right-half")
}

func TestMissionControlSettingDecoding(t *testing.T) {
	const key = "ignoreShortcutsInMissionControl"
	{
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		require.Falsef(t, err != nil || !got.IgnoreShortcutsInMissionControl, "omitted %s = %v, err %v; want true", key, got.IgnoreShortcutsInMissionControl, err)
	}
	require.Truef(t, DefaultSettings().IgnoreShortcutsInMissionControl, "DefaultSettings %s = false; want true", key)
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{`{"version":1,"` + key + `":true}`, true},
		{`{"version":1,"` + key + `":false}`, false},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, err := DecodeSettings(strings.NewReader(tc.input))
			require.Falsef(t, err != nil || got.IgnoreShortcutsInMissionControl != tc.want, "DecodeSettings(%s) = %v, err %v; want %v", tc.input, got.IgnoreShortcutsInMissionControl, err, tc.want)
		})
	}
	for _, input := range []string{
		`{"version":1,"` + key + `":null}`,
		`{"version":1,"` + key + `":"yes"}`,
		`{"version":1,"` + key + `":1}`,
	} {
		_, err := DecodeSettings(strings.NewReader(input))
		require.Falsef(t, err == nil || !strings.Contains(err.Error(), key), "DecodeSettings(%s) error = %v; want error mentioning %s", input, err, key)
	}
	{
		_, err := DecodeSettings(strings.NewReader(`{"` + key + `":true}`))
		require.Error(t, err, "legacy document with "+key+" succeeded; want legacy rejection")
	}
}

func TestMissionControlSettingEncodeRoundTrip(t *testing.T) {
	const key = "ignoreShortcutsInMissionControl"
	{
		data := string(mustEncode(t, DefaultSettings()))
		require.Containsf(t, data, `"`+key+`": true`, "default encoding lacks %s = true: %s", key, data)
	}
	for _, want := range []bool{false, true} {
		s := DefaultSettings()
		s.IgnoreShortcutsInMissionControl = want
		got, err := DecodeSettings(strings.NewReader(string(mustEncode(t, s))))
		require.Falsef(t, err != nil || got.IgnoreShortcutsInMissionControl != want, "round trip of %v = %v, err %v", want, got.IgnoreShortcutsInMissionControl, err)
	}
}
