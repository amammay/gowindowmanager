package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWelcomeChoiceSettingsRecommendedAndSpectacle(t *testing.T) {
	base := DefaultSettings()
	base.SubsequentExecutionMode = SubsequentNone

	rec, err := welcomeChoiceSettings(base, true)
	require.NoError(t, err)
	require.Equalf(t, string(shortcutPresetRectangleRecommended), rec.ShortcutPreset, "recommended preset = %q; want %q", rec.ShortcutPreset, shortcutPresetRectangleRecommended)
	wantRec, _ := shortcutPresetShortcuts(shortcutPresetRectangleRecommended)
	require.Equal(t, wantRec, rec.Shortcuts, "recommended shortcuts are not the rectangle-recommended preset's shortcuts")
	require.Equalf(t, SubsequentExecutionMode(SubsequentAcrossMonitor), rec.SubsequentExecutionMode, "recommended mode = %q; want across-monitor", rec.SubsequentExecutionMode)

	spec, err := welcomeChoiceSettings(base, false)
	require.NoError(t, err)
	require.Equalf(t, string(shortcutPresetSpectacle), spec.ShortcutPreset, "spectacle preset = %q; want %q", spec.ShortcutPreset, shortcutPresetSpectacle)
	wantSpec, _ := shortcutPresetShortcuts(shortcutPresetSpectacle)
	require.Equal(t, wantSpec, spec.Shortcuts, "spectacle shortcuts are not the spectacle preset's shortcuts")
	require.Equalf(t, SubsequentExecutionMode(SubsequentResize), spec.SubsequentExecutionMode, "spectacle mode = %q; want resize", spec.SubsequentExecutionMode)

	// Other settings are kept, and the input is not changed.
	base.ShowAllActionsInMenu = true
	kept, _ := welcomeChoiceSettings(base, true)
	require.False(t, !kept.ShowAllActionsInMenu || base.ShortcutPreset != shortcutPresetGo, "welcomeChoiceSettings must keep other settings and leave its input unchanged")
}

func TestWelcomeChoiceMapping(t *testing.T) {
	cases := []struct {
		name   string
		choice welcomeChoice
		want   bool
	}{
		{"recommended", welcomeRecommended, true},
		{"closed", welcomeClosed, true},
		{"spectacle", welcomeSpectacle, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.choice.recommended()
			assert.Equalf(t, tc.want, got, "choice %d recommended = %v; want %v", tc.choice, got, tc.want)
		})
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
		{
			got := shouldShowWelcome(s, waited, menuBar, hasConfig)
			assert.Equalf(t, want, got, "shouldShowWelcome(displayed=%v waited=%v menuBar=%v config=%v) = %v; want %v", displayed, waited, menuBar, hasConfig, got, want)
		}
	}
}

func TestWasWelcomeDisplayedSettingRoundTrip(t *testing.T) {
	def := DefaultSettings()
	require.False(t, def.WasWelcomeDisplayed, "wasWelcomeDisplayed defaults to true; want false")
	got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
	require.Falsef(t, err != nil || got.WasWelcomeDisplayed, "omitted wasWelcomeDisplayed = %v, err %v; want false", got.WasWelcomeDisplayed, err)
	got, err = DecodeSettings(strings.NewReader(`{"version":1,"wasWelcomeDisplayed":true}`))
	require.Falsef(t, err != nil || !got.WasWelcomeDisplayed, "true decoded as %v, err %v", got.WasWelcomeDisplayed, err)
	for _, input := range []string{`{"version":1,"wasWelcomeDisplayed":null}`, `{"version":1,"wasWelcomeDisplayed":"yes"}`, `{"version":1,"wasWelcomeDisplayed":1}`} {
		{
			_, err := DecodeSettings(strings.NewReader(input))
			require.Falsef(t, err == nil || !strings.Contains(err.Error(), "wasWelcomeDisplayed"), "DecodeSettings(%s) error = %v; want error naming wasWelcomeDisplayed", input, err)
		}
	}
	on := DefaultSettings()
	on.WasWelcomeDisplayed = true
	data, err := EncodeSettings(on)
	require.NoError(t, err)
	require.Containsf(t, string(data), `"wasWelcomeDisplayed": true`, "encoded settings lack wasWelcomeDisplayed: %s", data)
	back, err := DecodeSettings(strings.NewReader(string(data)))
	require.Falsef(t, err != nil || !back.WasWelcomeDisplayed, "round trip = %v, err %v; want true", back.WasWelcomeDisplayed, err)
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
	noErr(t, WriteSettingsFile(path, DefaultSettings()))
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
	require.NoError(t, err)
	return s
}

func TestRunWelcomeOnboardingShowsOnceAndWritesChoice(t *testing.T) {
	f := newWelcomeFixture(t)
	current, err := loadListenerConfig(f.path)
	require.NoError(t, err)
	got := runWelcomeOnboarding(f.path, current, true, true, f.native())
	if f.shows != 1 || f.writes != 1 {
		require.FailNowf(t, "test failure", "shows=%d writes=%d; want 1 and 1", f.shows, f.writes)
	}
	file := f.fileSettings(t)
	require.Falsef(t, !file.WasWelcomeDisplayed || file.ShortcutPreset != shortcutPresetRectangleRecommended || file.SubsequentExecutionMode != SubsequentAcrossMonitor, "file after Recommended = preset %q mode %q displayed %v", file.ShortcutPreset, file.SubsequentExecutionMode, file.WasWelcomeDisplayed)
	require.Equal(t, file, got, "the listener's settings differ from the saved file")

	// A second launch with the flag saved does not show the window again.
	again := runWelcomeOnboarding(f.path, file, true, true, f.native())
	if f.shows != 1 || f.writes != 1 {
		require.FailNowf(t, "test failure", "second launch shows=%d writes=%d; want no further window or write", f.shows, f.writes)
	}
	require.Equal(t, file, again, "second launch changed the settings")
}

func TestRunWelcomeOnboardingSpectacleAndClosedChoices(t *testing.T) {
	f := newWelcomeFixture(t)
	f.choice = welcomeSpectacle
	current, _ := loadListenerConfig(f.path)
	runWelcomeOnboarding(f.path, current, true, true, f.native())
	file := f.fileSettings(t)
	require.Falsef(t, file.ShortcutPreset != shortcutPresetSpectacle || file.SubsequentExecutionMode != SubsequentResize || !file.WasWelcomeDisplayed, "file after Spectacle = preset %q mode %q displayed %v", file.ShortcutPreset, file.SubsequentExecutionMode, file.WasWelcomeDisplayed)

	closed := newWelcomeFixture(t)
	closed.choice = welcomeClosed
	current, _ = loadListenerConfig(closed.path)
	runWelcomeOnboarding(closed.path, current, true, true, closed.native())
	file = closed.fileSettings(t)
	require.Falsef(t, file.ShortcutPreset != shortcutPresetRectangleRecommended || file.SubsequentExecutionMode != SubsequentAcrossMonitor, "closed window must apply Recommended, got preset %q mode %q", file.ShortcutPreset, file.SubsequentExecutionMode)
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
				require.FailNowf(t, "test failure", "shows=%d writes=%d; want none", f.shows, f.writes)
			}
			require.Equal(t, current, got, "skipped welcome changed the settings")
			after, _ := os.ReadFile(f.path)
			require.Equal(t, string(after), string(before), "skipped welcome changed the file")
			if tc.wantLogEntry != (len(f.logs) == 1) {
				require.FailNowf(t, "test failure", "logs = %q; want a log entry %v", f.logs, tc.wantLogEntry)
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
		require.FailNowf(t, "test failure", "unavailable window: shows=%d writes=%d; want one show and no change", f.shows, f.writes)
	}
}

func TestRunWelcomeOnboardingWriteFailureAppliesChoiceForSession(t *testing.T) {
	f := newWelcomeFixture(t)
	f.writeErr = errors.New("disk full")
	current, _ := loadListenerConfig(f.path)
	got := runWelcomeOnboarding(f.path, current, true, true, f.native())
	if f.shows != 1 || f.writes != 1 {
		require.FailNowf(t, "test failure", "shows=%d writes=%d; want 1 and 1", f.shows, f.writes)
	}
	require.Falsef(t, got.ShortcutPreset != shortcutPresetRectangleRecommended || !got.WasWelcomeDisplayed, "session settings after a failed write = preset %q displayed %v", got.ShortcutPreset, got.WasWelcomeDisplayed)
	{
		file := f.fileSettings(t)
		require.False(t, file.WasWelcomeDisplayed, "the failed write changed the file")
	}
	if len(f.logs) != 1 || !strings.Contains(f.logs[0], "disk full") {
		require.FailNowf(t, "test failure", "logs = %q; want the write error", f.logs)
	}
}

func TestWelcomeChoiceKeepsCustomizedShortcuts(t *testing.T) {
	settings := DefaultSettings()
	custom := []Shortcut{{Key: "K", Modifiers: []string{"Control", "Option"}, Action: "left-half"}}
	settings.Shortcuts = custom
	next, err := welcomeChoiceSettings(settings, false)
	require.NoError(t, err)
	require.Equalf(t, custom, next.Shortcuts, "customized shortcuts replaced: %+v", next.Shortcuts)
	require.Falsef(t, next.ShortcutPreset != shortcutPresetSpectacle || next.SubsequentExecutionMode != SubsequentResize, "choice not applied: preset %q mode %q", next.ShortcutPreset, next.SubsequentExecutionMode)
}

func TestWelcomeChoiceReplacesDefaultShortcuts(t *testing.T) {
	next, err := welcomeChoiceSettings(DefaultSettings(), false)
	require.NoError(t, err)
	want, _ := shortcutPresetShortcuts(shortcutPresetSpectacle)
	require.Equalf(t, want, next.Shortcuts, "default shortcuts not replaced by the spectacle preset")
}
