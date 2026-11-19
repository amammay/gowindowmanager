package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestWelcomeChoiceSettingsRecommendedAndSpectacle(t *testing.T) {
	base := DefaultSettings()
	base.SubsequentExecutionMode = SubsequentNone

	rec, err := welcomeChoiceSettings(base, true)
	if err != nil {
		t.Fatal(err)
	}
	if rec.ShortcutPreset != shortcutPresetRectangleRecommended {
		t.Fatalf("recommended preset = %q; want %q", rec.ShortcutPreset, shortcutPresetRectangleRecommended)
	}
	wantRec, _ := shortcutPresetShortcuts(shortcutPresetRectangleRecommended)
	if !reflect.DeepEqual(rec.Shortcuts, wantRec) {
		t.Fatal("recommended shortcuts are not the rectangle-recommended preset's shortcuts")
	}
	if rec.SubsequentExecutionMode != SubsequentAcrossMonitor {
		t.Fatalf("recommended mode = %q; want across-monitor", rec.SubsequentExecutionMode)
	}

	spec, err := welcomeChoiceSettings(base, false)
	if err != nil {
		t.Fatal(err)
	}
	if spec.ShortcutPreset != shortcutPresetSpectacle {
		t.Fatalf("spectacle preset = %q; want %q", spec.ShortcutPreset, shortcutPresetSpectacle)
	}
	wantSpec, _ := shortcutPresetShortcuts(shortcutPresetSpectacle)
	if !reflect.DeepEqual(spec.Shortcuts, wantSpec) {
		t.Fatal("spectacle shortcuts are not the spectacle preset's shortcuts")
	}
	if spec.SubsequentExecutionMode != SubsequentResize {
		t.Fatalf("spectacle mode = %q; want resize", spec.SubsequentExecutionMode)
	}

	// Other settings are kept, and the input is not changed.
	base.ShowAllActionsInMenu = true
	kept, _ := welcomeChoiceSettings(base, true)
	if !kept.ShowAllActionsInMenu || base.ShortcutPreset != shortcutPresetGo {
		t.Fatal("welcomeChoiceSettings must keep other settings and leave its input unchanged")
	}
}

func TestWelcomeChoiceMapping(t *testing.T) {
	cases := []struct {
		choice welcomeChoice
		want   bool
	}{
		{welcomeRecommended, true},
		{welcomeClosed, true},
		{welcomeSpectacle, false},
	}
	for _, tc := range cases {
		if got := tc.choice.recommended(); got != tc.want {
			t.Errorf("choice %d recommended = %v; want %v", tc.choice, got, tc.want)
		}
	}
}

func TestShouldShowWelcomeTruthTable(t *testing.T) {
	for mask := 0; mask < 16; mask++ {
		displayed := mask&1 != 0
		waited := mask&2 != 0
		menuBar := mask&4 != 0
		hasConfig := mask&8 != 0
		s := DefaultSettings()
		s.WasWelcomeDisplayed = displayed
		want := !displayed && waited && menuBar && hasConfig
		if got := shouldShowWelcome(s, waited, menuBar, hasConfig); got != want {
			t.Errorf("shouldShowWelcome(displayed=%v waited=%v menuBar=%v config=%v) = %v; want %v", displayed, waited, menuBar, hasConfig, got, want)
		}
	}
}

func TestWasWelcomeDisplayedSettingRoundTrip(t *testing.T) {
	def := DefaultSettings()
	if def.WasWelcomeDisplayed {
		t.Fatal("wasWelcomeDisplayed defaults to true; want false")
	}
	got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
	if err != nil || got.WasWelcomeDisplayed {
		t.Fatalf("omitted wasWelcomeDisplayed = %v, err %v; want false", got.WasWelcomeDisplayed, err)
	}
	got, err = DecodeSettings(strings.NewReader(`{"version":1,"wasWelcomeDisplayed":true}`))
	if err != nil || !got.WasWelcomeDisplayed {
		t.Fatalf("true decoded as %v, err %v", got.WasWelcomeDisplayed, err)
	}
	for _, input := range []string{`{"version":1,"wasWelcomeDisplayed":null}`, `{"version":1,"wasWelcomeDisplayed":"yes"}`, `{"version":1,"wasWelcomeDisplayed":1}`} {
		if _, err := DecodeSettings(strings.NewReader(input)); err == nil || !strings.Contains(err.Error(), "wasWelcomeDisplayed") {
			t.Fatalf("DecodeSettings(%s) error = %v; want error naming wasWelcomeDisplayed", input, err)
		}
	}
	on := DefaultSettings()
	on.WasWelcomeDisplayed = true
	data, err := EncodeSettings(on)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"wasWelcomeDisplayed": true`) {
		t.Fatalf("encoded settings lack wasWelcomeDisplayed: %s", data)
	}
	back, err := DecodeSettings(strings.NewReader(string(data)))
	if err != nil || !back.WasWelcomeDisplayed {
		t.Fatalf("round trip = %v, err %v; want true", back.WasWelcomeDisplayed, err)
	}
}

// welcomeFixture is a --config file holding the defaults, with fake native
// operations that count the window shows and the file writes.
type welcomeFixture struct {
	path   string
	shows  int
	writes int
	logs   []string
	choice welcomeChoice
	// writeErr, when set, makes the write fail without touching the file.
	writeErr error
}

func newWelcomeFixture(t *testing.T) *welcomeFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := WriteSettingsFile(path, DefaultSettings()); err != nil {
		t.Fatal(err)
	}
	return &welcomeFixture{path: path, choice: welcomeRecommended}
}

func (f *welcomeFixture) native() welcomeNative {
	return welcomeNative{
		run: func() welcomeChoice {
			f.shows++
			return f.choice
		},
		write: func(path string, s SettingsSnapshot) error {
			f.writes++
			if f.writeErr != nil {
				return f.writeErr
			}
			return WriteSettingsFile(path, s)
		},
		logf: func(format string, args ...any) {
			f.logs = append(f.logs, fmt.Sprintf(format, args...))
		},
	}
}

func (f *welcomeFixture) fileSettings(t *testing.T) SettingsSnapshot {
	t.Helper()
	s, err := loadListenerConfig(f.path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRunWelcomeOnboardingShowsOnceAndWritesChoice(t *testing.T) {
	f := newWelcomeFixture(t)
	current, err := loadListenerConfig(f.path)
	if err != nil {
		t.Fatal(err)
	}
	got := runWelcomeOnboarding(f.path, current, true, true, f.native())
	if f.shows != 1 || f.writes != 1 {
		t.Fatalf("shows=%d writes=%d; want 1 and 1", f.shows, f.writes)
	}
	file := f.fileSettings(t)
	if !file.WasWelcomeDisplayed || file.ShortcutPreset != shortcutPresetRectangleRecommended || file.SubsequentExecutionMode != SubsequentAcrossMonitor {
		t.Fatalf("file after Recommended = preset %q mode %q displayed %v", file.ShortcutPreset, file.SubsequentExecutionMode, file.WasWelcomeDisplayed)
	}
	if !reflect.DeepEqual(got, file) {
		t.Fatal("the listener's settings differ from the saved file")
	}

	// A second launch with the flag saved does not show the window again.
	again := runWelcomeOnboarding(f.path, file, true, true, f.native())
	if f.shows != 1 || f.writes != 1 {
		t.Fatalf("second launch shows=%d writes=%d; want no further window or write", f.shows, f.writes)
	}
	if !reflect.DeepEqual(again, file) {
		t.Fatal("second launch changed the settings")
	}
}

func TestRunWelcomeOnboardingSpectacleAndClosedChoices(t *testing.T) {
	f := newWelcomeFixture(t)
	f.choice = welcomeSpectacle
	current, _ := loadListenerConfig(f.path)
	runWelcomeOnboarding(f.path, current, true, true, f.native())
	file := f.fileSettings(t)
	if file.ShortcutPreset != shortcutPresetSpectacle || file.SubsequentExecutionMode != SubsequentResize || !file.WasWelcomeDisplayed {
		t.Fatalf("file after Spectacle = preset %q mode %q displayed %v", file.ShortcutPreset, file.SubsequentExecutionMode, file.WasWelcomeDisplayed)
	}

	closed := newWelcomeFixture(t)
	closed.choice = welcomeClosed
	current, _ = loadListenerConfig(closed.path)
	runWelcomeOnboarding(closed.path, current, true, true, closed.native())
	file = closed.fileSettings(t)
	if file.ShortcutPreset != shortcutPresetRectangleRecommended || file.SubsequentExecutionMode != SubsequentAcrossMonitor {
		t.Fatalf("closed window must apply Recommended, got preset %q mode %q", file.ShortcutPreset, file.SubsequentExecutionMode)
	}
}

func TestRunWelcomeOnboardingSkipsWhenNotTriggered(t *testing.T) {
	cases := []struct {
		name         string
		displayed    bool
		waited       bool
		menuBar      bool
		withConfig   bool
		wantLogEntry bool
	}{
		{name: "trusted at launch", waited: false, menuBar: true, withConfig: true},
		{name: "already displayed", displayed: true, waited: true, menuBar: true, withConfig: true},
		{name: "no menu bar", waited: true, menuBar: false, withConfig: true},
		{name: "no config", waited: true, menuBar: true, withConfig: false, wantLogEntry: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newWelcomeFixture(t)
			before, _ := os.ReadFile(f.path)
			current, _ := loadListenerConfig(f.path)
			current.WasWelcomeDisplayed = tc.displayed
			path := f.path
			if !tc.withConfig {
				path = ""
			}
			got := runWelcomeOnboarding(path, current, tc.waited, tc.menuBar, f.native())
			if f.shows != 0 || f.writes != 0 {
				t.Fatalf("shows=%d writes=%d; want none", f.shows, f.writes)
			}
			if !reflect.DeepEqual(got, current) {
				t.Fatal("skipped welcome changed the settings")
			}
			after, _ := os.ReadFile(f.path)
			if string(before) != string(after) {
				t.Fatal("skipped welcome changed the file")
			}
			if tc.wantLogEntry != (len(f.logs) == 1) {
				t.Fatalf("logs = %q; want a log entry %v", f.logs, tc.wantLogEntry)
			}
		})
	}
}

func TestRunWelcomeOnboardingUnavailableChangesNothing(t *testing.T) {
	f := newWelcomeFixture(t)
	f.choice = welcomeUnavailable
	current, _ := loadListenerConfig(f.path)
	got := runWelcomeOnboarding(f.path, current, true, true, f.native())
	if f.shows != 1 || f.writes != 0 || !reflect.DeepEqual(got, current) {
		t.Fatalf("unavailable window: shows=%d writes=%d; want one show and no change", f.shows, f.writes)
	}
}

func TestRunWelcomeOnboardingWriteFailureAppliesChoiceForSession(t *testing.T) {
	f := newWelcomeFixture(t)
	f.writeErr = errors.New("disk full")
	current, _ := loadListenerConfig(f.path)
	got := runWelcomeOnboarding(f.path, current, true, true, f.native())
	if f.shows != 1 || f.writes != 1 {
		t.Fatalf("shows=%d writes=%d; want 1 and 1", f.shows, f.writes)
	}
	if got.ShortcutPreset != shortcutPresetRectangleRecommended || !got.WasWelcomeDisplayed {
		t.Fatalf("session settings after a failed write = preset %q displayed %v", got.ShortcutPreset, got.WasWelcomeDisplayed)
	}
	if file := f.fileSettings(t); file.WasWelcomeDisplayed {
		t.Fatal("the failed write changed the file")
	}
	if len(f.logs) != 1 || !strings.Contains(f.logs[0], "disk full") {
		t.Fatalf("logs = %q; want the write error", f.logs)
	}
}

func TestWelcomeChoiceKeepsCustomizedShortcuts(t *testing.T) {
	settings := DefaultSettings()
	custom := []Shortcut{{Key: "K", Modifiers: []string{"Control", "Option"}, Action: "left-half"}}
	settings.Shortcuts = custom
	next, err := welcomeChoiceSettings(settings, false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(next.Shortcuts, custom) {
		t.Fatalf("customized shortcuts replaced: %+v", next.Shortcuts)
	}
	if next.ShortcutPreset != shortcutPresetSpectacle || next.SubsequentExecutionMode != SubsequentResize {
		t.Fatalf("choice not applied: preset %q mode %q", next.ShortcutPreset, next.SubsequentExecutionMode)
	}
}

func TestWelcomeChoiceReplacesDefaultShortcuts(t *testing.T) {
	next, err := welcomeChoiceSettings(DefaultSettings(), false)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := shortcutPresetShortcuts(shortcutPresetSpectacle)
	if !reflect.DeepEqual(next.Shortcuts, want) {
		t.Fatalf("default shortcuts not replaced by the spectacle preset")
	}
}
