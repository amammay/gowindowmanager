package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Settings window (upstream issue #17: AppDelegate.openPreferences and the
// SettingsWindow views). The status menu's Settings… item opens one native window,
// and opening it again brings the same window forward. Its tabs follow upstream's
// SettingsTabViewController order and names, keeping only the tabs that have a
// ported control: Snap Areas, Behavior and App Settings. Upstream's Shortcuts tab
// and the other controls of these tabs are not ported yet.
//
// Go decides everything the window shows. settingsWindowModelFor maps the settings
// to a model of tabs and controls, which is sent to the native window as JSON, and
// the window renders it generically. A change the user makes is queued by the
// native side as a control ID and a string value, and the menu bar controller's
// Poll applies it with applySettingsWindowChange through the same write-and-reload
// path as the menu items: it edits the --config file and reloads the listener, and
// the model is then sent again, so the window always shows what the file holds.
// Launch on login goes through the menu's Launch at Login path instead, which also
// installs or removes the login item. Without --config every control is disabled
// and the window says why, as the menu disables its saving items.

// settingsWindowNative is the native settings window. Tests substitute a fake.
type settingsWindowNative interface {
	// Show opens the window for the model, or brings the open window forward and
	// shows the model in it.
	Show(model []byte) error
	// Update shows the model in the open window. It does nothing when the window
	// is closed.
	Update(model []byte)
	// Take returns the oldest change the user made, or reports false.
	Take() (settingsWindowChange, bool)
	// Close closes the window if it is open.
	Close()
}

// Control IDs, which are the settings keys they edit.
const (
	settingsIDWindowSnapping            = "windowSnapping"
	settingsIDSubsequentExecutionMode   = "subsequentExecutionMode"
	settingsIDGapSize                   = "gapSize"
	settingsIDShowAdditionalSizesInMenu = "showAdditionalSizesInMenu"
	settingsIDLaunchOnLogin             = "launchOnLogin"
	settingsIDHideMenubarIcon           = "hideMenubarIcon"
	settingsIDShortcutPreset            = "shortcutPreset"
)

// settingsPresetCustom is the shortcut preset choice shown when the shortcut list is
// not one preset's unchanged defaults. It cannot be chosen.
const settingsPresetCustom = "custom"

// settingsGapSizeMax is the top of upstream's gap slider (0...100).
const settingsGapSizeMax = 100

type settingsControlKind string

const (
	settingsControlToggle settingsControlKind = "toggle"
	settingsControlPopup  settingsControlKind = "popup"
	settingsControlSlider settingsControlKind = "slider"
)

// settingsWindowModel is what the window shows. Notice, when set, is shown above
// the controls of every tab.
type settingsWindowModel struct {
	Notice string        `json:"notice,omitempty"`
	Tabs   []settingsTab `json:"tabs"`
}

// settingsTab is one toolbar tab. Symbol is an SF Symbol name for its icon.
type settingsTab struct {
	ID       string            `json:"id"`
	Title    string            `json:"title"`
	Symbol   string            `json:"symbol"`
	Controls []settingsControl `json:"controls"`
}

// settingsControl is one row. A toggle uses On, a popup uses Options and Selected,
// and a slider uses Min, Max, Number and Unit. Note is a caption under the row.
// Confirm, when set, asks before a popup change is sent.
type settingsControl struct {
	ID       string              `json:"id"`
	Kind     settingsControlKind `json:"kind"`
	Title    string              `json:"title"`
	Enabled  bool                `json:"enabled"`
	Note     string              `json:"note,omitempty"`
	On       bool                `json:"on,omitempty"`
	Options  []settingsOption    `json:"options,omitempty"`
	Selected string              `json:"selected,omitempty"`
	Min      float64             `json:"min,omitempty"`
	Max      float64             `json:"max,omitempty"`
	Number   float64             `json:"number,omitempty"`
	Unit     string              `json:"unit,omitempty"`
	Confirm  *settingsConfirm    `json:"confirm,omitempty"`
}

// settingsOption is one popup choice. A disabled choice is shown but not chosen.
type settingsOption struct {
	Value    string `json:"value"`
	Title    string `json:"title"`
	Disabled bool   `json:"disabled,omitempty"`
}

// settingsConfirm is the alert shown before a popup change is sent.
type settingsConfirm struct {
	Message string `json:"message"`
	Info    string `json:"info"`
	OK      string `json:"ok"`
	Cancel  string `json:"cancel"`
}

// settingsWindowChange is one change the user made: the control ID and its new
// value, which is "true" or "false" for a toggle, the option value for a popup,
// and the number for a slider.
type settingsWindowChange struct {
	ID    string
	Value string
}

// settingsWindowEnv is what the model needs besides the settings.
type settingsWindowEnv struct {
	// HasConfig is whether there is a --config file to save changes to.
	HasConfig bool
	// LoginItemAvailable is whether the login item backend exists, and
	// LaunchAtLogin is whether the login item is enabled.
	LoginItemAvailable bool
	LaunchAtLogin      bool
}

type settingsModeChoice struct {
	mode  SubsequentExecutionMode
	title string
}

type settingsPresetChoice struct {
	name  string
	title func() string
}

// settingsSubsequentModes is upstream's SubsequentExecutionMode.ordered with its
// titles.
var settingsSubsequentModes = []settingsModeChoice{
	{SubsequentNone, "do nothing"},
	{SubsequentCycleMonitor, "cycle through displays"},
	{SubsequentResize, "cycle sizes on side actions"},
	{SubsequentAcrossMonitor, "move to adjacent display on side actions"},
	{SubsequentAcrossAndResize, "move to adjacent display on side actions and cycle size at final edge"},
	{SubsequentResizeAndCycleQuadrants, "cycle positions on quadrants, cycle sizes on side"},
	{SubsequentSwitchSides, "Switch to the opposite side on half actions"},
}

// settingsShortcutPresets are the presets the window offers. Upstream's restore
// alert offers its Rectangle and Spectacle defaults; this port also has its own
// standard set.
var settingsShortcutPresets = []settingsPresetChoice{
	{shortcutPresetGo, func() string { return "rectanglego" }},
	{shortcutPresetRectangleRecommended, func() string { return localize("Recommended") }},
	{shortcutPresetSpectacle, func() string { return localize("Spectacle") }},
}

// settingsWindowTitle is the Settings… menu item's title.
func settingsWindowTitle() string { return localize("Settings…") }

// settingsWindowModelFor maps settings to the window's model.
func settingsWindowModelFor(settings SettingsSnapshot, env settingsWindowEnv) settingsWindowModel {
	editable := env.HasConfig
	model := settingsWindowModel{}
	if !env.HasConfig {
		model.Notice = localize("These settings can't be saved without a configuration file. Start listen with --config FILE to change them here.")
	}

	modes := make([]settingsOption, 0, len(settingsSubsequentModes))
	for _, m := range settingsSubsequentModes {
		modes = append(modes, settingsOption{Value: string(m.mode), Title: localize(m.title)})
	}
	selectedMode := string(settings.SubsequentExecutionMode)
	if !slices.ContainsFunc(modes, func(o settingsOption) bool { return o.Value == selectedMode }) {
		// An unknown mode stays shown as itself rather than as another choice.
		modes = append(modes, settingsOption{Value: selectedMode, Title: selectedMode, Disabled: true})
	}

	launch := settingsControl{
		ID: settingsIDLaunchOnLogin, Kind: settingsControlToggle, Title: localize("Launch on login"),
		Enabled: editable && env.LoginItemAvailable, On: env.LaunchAtLogin,
	}
	if env.HasConfig && !env.LoginItemAvailable {
		launch.Note = "Unavailable: the home directory is unknown."
	}
	hide := settingsControl{
		ID: settingsIDHideMenubarIcon, Kind: settingsControlToggle, Title: localize("Hide menu bar icon"),
		Enabled: editable, On: settings.HideMenubarIcon,
	}
	if settings.HideMenubarIcon {
		hide.Note = strings.Replace(localize("When the menu bar icon is hidden, relaunch Rectangle from Finder to open"), "Rectangle", "rectanglego", 1)
	}

	model.Tabs = []settingsTab{
		{
			ID: "snapAreas", Title: localize("Snap Areas"), Symbol: "rectangle.split.2x2",
			Controls: []settingsControl{
				{ID: settingsIDWindowSnapping, Kind: settingsControlToggle, Title: localize("Snap windows by dragging"), Enabled: editable, On: settings.WindowSnapping},
			},
		},
		{
			ID: "behavior", Title: localize("Behavior"), Symbol: "gearshape",
			Controls: []settingsControl{
				{ID: settingsIDSubsequentExecutionMode, Kind: settingsControlPopup, Title: localize("Repeated commands"), Enabled: editable, Options: modes, Selected: selectedMode},
				{ID: settingsIDGapSize, Kind: settingsControlSlider, Title: localize("Gaps between windows"), Enabled: editable, Min: 0, Max: settingsGapSizeMax, Number: settings.GapSize, Unit: localize("px")},
				// Upstream's title marks Extra in Markdown italics; the window shows plain text.
				{ID: settingsIDShowAdditionalSizesInMenu, Kind: settingsControlToggle, Title: strings.ReplaceAll(localize("Show *Extra* shortcuts in menu"), "*", ""), Enabled: editable, On: settings.ShowAdditionalSizesInMenu},
			},
		},
		{
			ID: "appSettings", Title: localize("App Settings"), Symbol: "app.badge",
			Controls: []settingsControl{launch, hide, settingsPresetControl(settings, editable)},
		},
	}
	return model
}

// settingsPresetControl is the Default Shortcuts popup. It selects the settings'
// preset while the shortcut list is that preset's unchanged defaults, and Custom
// otherwise. Choosing a preset replaces the shortcut list with its defaults, so
// with a custom list the window asks first, as upstream's restore alert does.
func settingsPresetControl(settings SettingsSnapshot, editable bool) settingsControl {
	options := make([]settingsOption, 0, len(settingsShortcutPresets)+1)
	for _, p := range settingsShortcutPresets {
		options = append(options, settingsOption{Value: p.name, Title: p.title()})
	}
	control := settingsControl{
		ID: settingsIDShortcutPreset, Kind: settingsControlPopup, Title: localize("Default Shortcuts"),
		Enabled: editable, Note: localize("Choosing a set replaces the shortcut list with its defaults."),
	}
	selected := settings.ShortcutPreset
	if selected == "" {
		selected = shortcutPresetGo
	}
	if !welcomeShortcutsAreDefaults(settings) {
		selected = settingsPresetCustom
		options = append(options, settingsOption{Value: settingsPresetCustom, Title: localize("Custom"), Disabled: true})
		control.Confirm = &settingsConfirm{
			Message: localize("Default Shortcuts"),
			Info:    localize("Your customized shortcuts will be replaced by the defaults of the chosen set."),
			OK:      localize("Replace"),
			Cancel:  localize("Cancel"),
		}
	}
	control.Selected = selected
	control.Options = options
	return control
}

// encodeSettingsWindowModel is the JSON the native window reads.
func encodeSettingsWindowModel(model settingsWindowModel) []byte {
	data, err := json.Marshal(model)
	if err != nil {
		// The model holds only strings, numbers and booleans.
		panic(err)
	}
	return data
}

// applySettingsWindowChange applies one window change to settings and reports
// whether they changed. An unknown control or an invalid value is an error and
// leaves settings as they were. Launch on login is not a file-only change and is
// refused here; the controller runs it through the login item path.
func applySettingsWindowChange(settings *SettingsSnapshot, change settingsWindowChange) (bool, error) {
	setBool := func(field *bool) (bool, error) {
		value, err := strconv.ParseBool(change.Value)
		if err != nil {
			return false, fmt.Errorf("settings window: %s must be true or false, got %q", change.ID, change.Value)
		}
		if *field == value {
			return false, nil
		}
		*field = value
		return true, nil
	}
	switch change.ID {
	case settingsIDWindowSnapping:
		return setBool(&settings.WindowSnapping)
	case settingsIDShowAdditionalSizesInMenu:
		return setBool(&settings.ShowAdditionalSizesInMenu)
	case settingsIDHideMenubarIcon:
		return setBool(&settings.HideMenubarIcon)
	case settingsIDSubsequentExecutionMode:
		mode := SubsequentExecutionMode(change.Value)
		if !slices.ContainsFunc(settingsSubsequentModes, func(m settingsModeChoice) bool { return m.mode == mode }) {
			return false, fmt.Errorf("settings window: unknown subsequentExecutionMode %q", change.Value)
		}
		if settings.SubsequentExecutionMode == mode {
			return false, nil
		}
		settings.SubsequentExecutionMode = mode
		return true, nil
	case settingsIDGapSize:
		value, err := strconv.ParseFloat(change.Value, 64)
		if err != nil || math.IsNaN(value) || value < 0 || value > settingsGapSizeMax {
			return false, fmt.Errorf("settings window: gapSize must be a number from 0 to %d, got %q", settingsGapSizeMax, change.Value)
		}
		// The slider moves continuously and upstream shows whole points, so the
		// value written is the whole number shown.
		value = math.Round(value)
		if settings.GapSize == value {
			return false, nil
		}
		settings.GapSize = value
		return true, nil
	case settingsIDShortcutPreset:
		if !slices.ContainsFunc(settingsShortcutPresets, func(p settingsPresetChoice) bool { return p.name == change.Value }) {
			return false, fmt.Errorf("settings window: unknown shortcut preset %q", change.Value)
		}
		shortcuts, err := shortcutPresetShortcuts(change.Value)
		if err != nil {
			return false, err
		}
		next := *settings
		next.ShortcutPreset = change.Value
		next.Shortcuts = shortcuts
		if next.ShortcutPreset == settings.ShortcutPreset && welcomeShortcutsAreDefaults(*settings) {
			return false, nil
		}
		*settings = next
		return true, nil
	case settingsIDLaunchOnLogin:
		return false, fmt.Errorf("settings window: launchOnLogin is applied through the login item")
	}
	return false, fmt.Errorf("settings window: unknown control %q", change.ID)
}

// settingsEnv is the model environment for the controller's current state.
func (c *menuBarController) settingsEnv() settingsWindowEnv {
	return settingsWindowEnv{
		HasConfig:          c.configPath != "",
		LoginItemAvailable: c.loginItem != nil,
		LaunchAtLogin:      c.launchAtLogin,
	}
}

func (c *menuBarController) settingsModel() []byte {
	return encodeSettingsWindowModel(settingsWindowModelFor(c.settings, c.settingsEnv()))
}

// openSettings opens the settings window, or brings it forward, as upstream's
// openPreferences does.
func (c *menuBarController) openSettings() error {
	if c.settingsWindow == nil {
		return nil
	}
	c.refreshLaunchAtLogin()
	return c.settingsWindow.Show(c.settingsModel())
}

// updateSettings shows the current settings in the open window.
func (c *menuBarController) updateSettings() {
	if c.settingsWindow != nil {
		c.settingsWindow.Update(c.settingsModel())
	}
}

// pollSettings applies the changes the window queued, oldest first. The window is
// updated afterwards whatever the outcome, so a refused or failed change shows the
// setting as it is. A fatal reload error stops at once.
func (c *menuBarController) pollSettings() error {
	if c.settingsWindow == nil {
		return nil
	}
	var errs []error
	handled := false
	for {
		change, ok := c.settingsWindow.Take()
		if !ok {
			break
		}
		handled = true
		if err := c.applySettingsChange(change); err != nil {
			var fatal *fatalShortcutReloadError
			if errors.As(err, &fatal) {
				return err
			}
			errs = append(errs, err)
		}
	}
	if handled {
		c.updateSettings()
	}
	if len(errs) > 0 {
		return errs[0]
	}
	return nil
}

// applySettingsChange writes one change to the --config file and reloads the
// listener, as the menu items do.
func (c *menuBarController) applySettingsChange(change settingsWindowChange) error {
	if c.configPath == "" {
		c.log("menu bar: settings need --config so the change can be saved")
		return nil
	}
	if change.ID == settingsIDLaunchOnLogin {
		enable, err := strconv.ParseBool(change.Value)
		if err != nil {
			return fmt.Errorf("settings window: launchOnLogin must be true or false, got %q", change.Value)
		}
		return c.setLaunchAtLogin(enable)
	}
	var applyErr error
	changed, err := editSettingsFile(c.configPath, WriteSettingsFile, func(s *SettingsSnapshot) bool {
		changed, err := applySettingsWindowChange(s, change)
		applyErr = err
		return changed && err == nil
	})
	if applyErr != nil {
		return applyErr
	}
	if err != nil || !changed {
		return err
	}
	return c.reloadListener()
}
