package main

import (
	"fmt"
	"strings"
	"testing"
)

// missionControlSession builds a fake listener session with one window "w" at
// the top-left of cursorTwoDisplays and three queued presses of it. The
// detector and enabled flag are injected; logs collects suppression notices.
func missionControlSession(enabled bool, detector func() bool, logs *[]string) (*actionSession, *fakeWindowState, *fakeHistoryBackend) {
	w := fakeState("w", Rect{100, 100, 300, 300})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": w}, next: []string{"w", "w", "w"}, displayList: cursorTwoDisplays}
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
	if err := s.PerformShortcut(leftHalfShortcut); err != nil {
		t.Fatalf("suppressed shortcut returned %v; want nil", err)
	}
	if w.frame != original {
		t.Fatalf("suppressed shortcut moved window to %+v", w.frame)
	}
	if len(b.next) != 3 {
		t.Fatalf("suppressed shortcut opened the focused window (%d presses left)", len(b.next))
	}
	if len(s.states) != 0 {
		t.Fatalf("suppressed shortcut recorded history: %d states", len(s.states))
	}
	if want := []string{"ignoring left-half while Mission Control is active"}; strings.Join(logs, "|") != strings.Join(want, "|") {
		t.Fatalf("logs = %q; want %q", logs, want)
	}
}

func TestMissionControlSuppressesWholeActionGroup(t *testing.T) {
	s, w, b := missionControlSession(true, fixedDetector(true), nil)
	defer s.Close()
	group := Shortcut{Key: "Left", Modifiers: []string{"Control", "Option"}, Actions: []string{"left-half", "right-half"}}
	original := w.frame
	if err := s.PerformShortcut(group); err != nil {
		t.Fatal(err)
	}
	if w.frame != original || len(b.next) != 3 {
		t.Fatalf("suppressed action group touched the window: frame %+v, presses left %d", w.frame, len(b.next))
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
			if err := s.PerformShortcut(leftHalfShortcut); err != nil {
				t.Fatal(err)
			}
			if want := (Rect{0, 0, 500, 800}); w.frame != want {
				t.Fatalf("left-half frame = %+v; want %+v", w.frame, want)
			}
			if len(logs) != 0 {
				t.Fatalf("unexpected suppression log: %q", logs)
			}
		})
	}
}

func TestMissionControlDetectorNotConsultedWhenDisabled(t *testing.T) {
	calls := 0
	s, _, _ := missionControlSession(false, func() bool { calls++; return true }, nil)
	defer s.Close()
	if err := s.PerformShortcut(leftHalfShortcut); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("detector consulted %d times with the setting off; want 0", calls)
	}
}

func TestMissionControlNonKeyboardPathNotSuppressed(t *testing.T) {
	// Perform is the non-keyboard entry; it must act even while Mission Control
	// is active and the setting is on.
	var logs []string
	s, w, _ := missionControlSession(true, fixedDetector(true), &logs)
	defer s.Close()
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{0, 0, 500, 800}); w.frame != want {
		t.Fatalf("non-keyboard left-half frame = %+v; want %+v", w.frame, want)
	}
	if len(logs) != 0 {
		t.Fatalf("non-keyboard path logged suppression: %q", logs)
	}
}

func TestMissionControlOneShotNotSuppressed(t *testing.T) {
	// One-shot commands build their own session without a detector, so an
	// enabled setting still places the window.
	w := fakeState("w", Rect{100, 100, 300, 300})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": w}, next: []string{"w"}, displayList: cursorTwoDisplays}
	settings := DefaultSettings()
	settings.IgnoreShortcutsInMissionControl = true
	if s := newActionSession(settings); s.missionControlActive != nil {
		t.Fatal("one-shot session has a Mission Control detector")
	}
	getDisplays := func() ([]Display, int, error) { return cursorTwoDisplays, 0, nil }
	if err := performOneShotActionWithWarp("left-half", settings, b.open, getDisplays, nil, nil); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{0, 0, 500, 800}); w.frame != want {
		t.Fatalf("one-shot left-half frame = %+v; want %+v", w.frame, want)
	}
}

func TestMissionControlSurvivesSettingsReload(t *testing.T) {
	var logs []string
	s, w, _ := missionControlSession(false, fixedDetector(true), &logs)
	defer s.Close()
	if err := s.PerformShortcut(leftHalfShortcut); err != nil {
		t.Fatal(err)
	}
	if len(logs) != 0 {
		t.Fatalf("setting off suppressed: %q", logs)
	}

	on := DefaultSettings()
	on.IgnoreShortcutsInMissionControl = true
	s.UpdateSettings(on)
	if s.missionControlActive == nil || s.logf == nil {
		t.Fatal("UpdateSettings dropped the detector or log sink")
	}
	before := w.frame
	if err := s.PerformShortcut(Shortcut{Key: "Right", Modifiers: []string{"Control", "Option"}, Action: "right-half"}); err != nil {
		t.Fatal(err)
	}
	if w.frame != before || len(logs) != 1 {
		t.Fatalf("after enabling: frame %+v (was %+v), logs %q", w.frame, before, logs)
	}

	off := DefaultSettings()
	off.IgnoreShortcutsInMissionControl = false
	s.UpdateSettings(off)
	if err := s.PerformShortcut(Shortcut{Key: "Right", Modifiers: []string{"Control", "Option"}, Action: "right-half"}); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{500, 0, 500, 800}); w.frame != want {
		t.Fatalf("after disabling right-half frame = %+v; want %+v", w.frame, want)
	}
}

func TestMissionControlSettingDecoding(t *testing.T) {
	const key = "ignoreShortcutsInMissionControl"
	if got, err := DecodeSettings(strings.NewReader(`{"version":1}`)); err != nil || !got.IgnoreShortcutsInMissionControl {
		t.Fatalf("omitted %s = %v, err %v; want true", key, got.IgnoreShortcutsInMissionControl, err)
	}
	if !DefaultSettings().IgnoreShortcutsInMissionControl {
		t.Fatalf("DefaultSettings %s = false; want true", key)
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{`{"version":1,"` + key + `":true}`, true},
		{`{"version":1,"` + key + `":false}`, false},
	} {
		got, err := DecodeSettings(strings.NewReader(tc.input))
		if err != nil || got.IgnoreShortcutsInMissionControl != tc.want {
			t.Fatalf("DecodeSettings(%s) = %v, err %v; want %v", tc.input, got.IgnoreShortcutsInMissionControl, err, tc.want)
		}
	}
	for _, input := range []string{
		`{"version":1,"` + key + `":null}`,
		`{"version":1,"` + key + `":"yes"}`,
		`{"version":1,"` + key + `":1}`,
	} {
		_, err := DecodeSettings(strings.NewReader(input))
		if err == nil || !strings.Contains(err.Error(), key) {
			t.Fatalf("DecodeSettings(%s) error = %v; want error mentioning %s", input, err, key)
		}
	}
	if _, err := DecodeSettings(strings.NewReader(`{"` + key + `":true}`)); err == nil {
		t.Fatal("legacy document with " + key + " succeeded; want legacy rejection")
	}
}

func TestMissionControlSettingEncodeRoundTrip(t *testing.T) {
	const key = "ignoreShortcutsInMissionControl"
	if data := string(mustEncode(t, DefaultSettings())); !strings.Contains(data, `"`+key+`": true`) {
		t.Fatalf("default encoding lacks %s = true: %s", key, data)
	}
	for _, want := range []bool{false, true} {
		s := DefaultSettings()
		s.IgnoreShortcutsInMissionControl = want
		got, err := DecodeSettings(strings.NewReader(string(mustEncode(t, s))))
		if err != nil || got.IgnoreShortcutsInMissionControl != want {
			t.Fatalf("round trip of %v = %v, err %v", want, got.IgnoreShortcutsInMissionControl, err)
		}
	}
}
