package main

import (
	"reflect"

	"github.com/amammay/gowindowmanager/internal/localize"
)

// First-launch welcome (upstream WelcomeView). Upstream shows it once, from the
// Accessibility authorization completion, so it appears only when access had to be
// granted at this launch. Its Recommended button applies the Rectangle recommended
// shortcuts with the across-monitor subsequent mode, and its Spectacle button applies
// the Spectacle shortcuts with the resize mode. Closing the window counts as
// Recommended. Here the listener shows it from awaitAccessibility's success, and the
// choice is written to the --config file in one edit, so the listener starts with it.

// welcomeChoice is the answer of the welcome window.
type welcomeChoice int

const (
	// welcomeClosed is the window closed by its close button, which upstream treats
	// as Recommended.
	welcomeClosed welcomeChoice = 0
	// welcomeRecommended is the Recommended button.
	welcomeRecommended welcomeChoice = 1
	// welcomeSpectacle is the Spectacle button.
	welcomeSpectacle welcomeChoice = 2
	// welcomeUnavailable is returned where the native window cannot be shown. Nothing
	// is changed then.
	welcomeUnavailable welcomeChoice = -1
)

// recommended reports whether the choice applies upstream's recommended defaults.
// Only the Spectacle button does not.
func (c welcomeChoice) recommended() bool { return c != welcomeSpectacle }

// welcomeTexts are the texts of the welcome window in the display language.
type welcomeTexts struct {
	heading, subtitle, recommended, spectacle, conflict, cycles string
}

// localizedWelcomeTexts returns the welcome window's texts in the display language.
func localizedWelcomeTexts() welcomeTexts {
	return welcomeTexts{
		heading:     localize.Text("Welcome to Rectangle!"),
		subtitle:    localize.Text("Please select your default shortcuts and behavior"),
		recommended: localize.Text("Recommended"),
		spectacle:   localize.Text("Spectacle"),
		conflict:    localize.Text("Spectacle shortcuts are more likely to conflict with other shortcuts"),
		cycles:      localize.Text("Choosing Spectacle will also cycle 1/2, 2/3, and 1/3 window widths on repeated shortcuts"),
	}
}

// welcomeChoiceSettings applies upstream's applyDefaults to settings. Upstream sets
// alternateDefaultShortcuts to the Recommended choice and subsequentExecutionMode to
// across-monitor for it, or resize otherwise. Upstream's alternateDefaultShortcuts
// false selects the Spectacle defaults (ShortcutManager's spectacleDefault), so the
// Spectacle choice selects the spectacle preset, and Recommended selects the
// rectangle-recommended preset, which is upstream's alternateDefault set. As
// upstream's choice only changes the default bindings, the preset's shortcuts
// replace the shortcut list only while it still equals the current preset's
// defaults; customized shortcuts are kept.
func welcomeChoiceSettings(settings SettingsSnapshot, recommended bool) (SettingsSnapshot, error) {
	preset, mode := shortcutPresetSpectacle, SubsequentResize
	if recommended {
		preset, mode = shortcutPresetRectangleRecommended, SubsequentAcrossMonitor
	}
	shortcuts, err := shortcutPresetShortcuts(preset)
	if err != nil {
		return SettingsSnapshot{}, err
	}
	next := settings
	next.ShortcutPreset = preset
	if welcomeShortcutsAreDefaults(settings) {
		next.Shortcuts = shortcuts
	}
	next.SubsequentExecutionMode = mode
	return next, nil
}

// welcomeShortcutsAreDefaults reports whether the shortcut list is the unchanged
// default list of the settings' preset (the standard Go set when none is named).
func welcomeShortcutsAreDefaults(settings SettingsSnapshot) bool {
	name := settings.ShortcutPreset
	if name == "" {
		name = shortcutPresetGo
	}
	defaults, err := shortcutPresetShortcuts(name)
	if err != nil {
		return false
	}
	return reflect.DeepEqual(normalizeWelcomeShortcuts(settings.Shortcuts), normalizeWelcomeShortcuts(defaults))
}

// normalizeWelcomeShortcuts treats nil and empty modifier and action lists alike, so
// a list read back from a file compares equal to the built-in one.
func normalizeWelcomeShortcuts(in []Shortcut) []Shortcut {
	out := make([]Shortcut, len(in))
	for i, s := range in {
		if len(s.Modifiers) == 0 {
			s.Modifiers = nil
		}
		if len(s.Actions) == 0 {
			s.Actions = nil
		}
		out[i] = s
	}
	return out
}

// shouldShowWelcome reports whether the welcome window opens at this launch. It opens
// only once: when the menu bar listener waited for Accessibility access at launch,
// the window was not shown before, and there is a --config file for the choice.
func shouldShowWelcome(settings SettingsSnapshot, onboardingWaited, menuBar, hasConfig bool) bool {
	return menuBar && onboardingWaited && !settings.WasWelcomeDisplayed && hasConfig
}

// welcomeNative holds the operations of the welcome window. Tests replace them.
type welcomeNative struct {
	// run shows the window, modally, and returns the choice.
	run func() welcomeChoice
	// write saves settings to the --config file, as WriteSettingsFile does.
	write func(path string, settings SettingsSnapshot) error
	logf  func(format string, args ...any)
}

// runWelcomeOnboarding shows the welcome window when shouldShowWelcome allows it, and
// returns the settings the listener should start with. The choice and
// wasWelcomeDisplayed are written in one edit of the --config file. A failed write is
// logged, and the choice then applies to this session only, and the window may show
// again at the next launch. Without the window the settings are returned unchanged.
func runWelcomeOnboarding(configPath string, current SettingsSnapshot, onboardingWaited, menuBar bool, native welcomeNative) SettingsSnapshot {
	hasConfig := configPath != ""
	if !shouldShowWelcome(current, onboardingWaited, menuBar, hasConfig) {
		if menuBar && onboardingWaited && !current.WasWelcomeDisplayed && !hasConfig && native.logf != nil {
			native.logf("welcome window skipped: --config is needed to save the default shortcuts and behavior")
		}
		return current
	}
	choice := native.run()
	if choice == welcomeUnavailable {
		return current
	}
	recommended := choice.recommended()
	var applied SettingsSnapshot
	var editErr error
	_, err := editSettingsFile(configPath, native.write, func(s *SettingsSnapshot) bool {
		next, err := welcomeChoiceSettings(*s, recommended)
		if err != nil {
			editErr = err
			return false
		}
		next.WasWelcomeDisplayed = true
		*s = next
		applied = next
		return true
	})
	if err == nil {
		err = editErr
	}
	if err != nil {
		if native.logf != nil {
			native.logf("welcome choice not saved to %s, it applies to this session only: %v", configPath, err)
		}
		next, chooseErr := welcomeChoiceSettings(current, recommended)
		if chooseErr != nil {
			return current
		}
		next.WasWelcomeDisplayed = true
		return next
	}
	return applied
}
