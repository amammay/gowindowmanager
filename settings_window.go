package main

import (
	"encoding/json"

	"github.com/amammay/gowindowmanager/internal/localize"
)

// Settings window (upstream issue #17: AppDelegate.openPreferences and the
// SettingsWindow views). The status menu's Settings… item opens one native window,
// and opening it again brings the same window forward. Its tabs follow upstream's
// SettingsTabViewController order and names: Shortcuts, Snap Areas, Behavior and
// App Settings. The Shortcuts tab, the recorders and the snap area pickers are in
// settings_shortcuts.go and settings_snap_pickers.go, the other tabs' rows in
// settings_window_tabs.go, applying a change in settings_window_apply.go, and the
// menu bar controller's side in settings_window_controller.go.
//
// Go decides everything the window shows. settingsWindowModelFor maps the settings
// to a model of tabs and controls, which is sent to the native window as JSON, and
// the window renders it generically. A change the user makes is queued by the
// native side as a control ID and a string value, and the menu bar controller's
// Poll applies it with applySettingsWindowChange through the same write-and-reload
// path as the menu items: it edits the --config file and reloads the listener, and
// the model is then sent again, so the window always shows what the file holds.
// Launch on login goes through the menu's Launch at Login path instead, which also
// installs or removes the login item, and Import and Export go through the
// Rectangle config conversion. Without --config every control but Export is
// disabled and the window says why, as the menu disables its saving items.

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

// Control IDs. Most are the settings keys they edit; the others name what the
// control does.
const (
	settingsIDWindowSnapping                           = "windowSnapping"
	settingsIDUnsnapRestore                            = "unsnapRestore"
	settingsIDUnsnapRestoreFromSizeChange              = "unsnapRestoreFromSizeChange"
	settingsIDHapticFeedbackOnSnap                     = "hapticFeedbackOnSnap"
	settingsIDAnimateFootprint                         = "animateFootprint"
	settingsIDFootprintBlur                            = "footprintBlur"
	settingsIDBlurAppearance                           = "blurAppearance"
	settingsIDSnapBeforeReachingEdges                  = "snapBeforeReachingEdges"
	settingsIDPreventMissionControlDragging            = "preventMissionControlDragging"
	settingsIDSubsequentExecutionMode                  = "subsequentExecutionMode"
	settingsIDSelectedCycleSizes                       = "selectedCycleSizes"
	settingsIDCornerCycleExpansionAxis                 = "cornerCycleExpansionAxis"
	settingsIDCooperativeCornerResize                  = "cooperativeCornerResize"
	settingsIDGapSize                                  = "gapSize"
	settingsIDSkipGapTopEdge                           = "skipGapTopEdge"
	settingsIDUseCursorScreenDetection                 = "useCursorScreenDetection"
	settingsIDDoubleClickTitleBar                      = "doubleClickTitleBar"
	settingsIDRepeatedMaximizeRestoresPrevious         = "repeatedMaximizeRestoresPrevious"
	settingsIDGreenButtonOverride                      = "greenButtonOverride"
	settingsIDMoveCursorAcrossDisplays                 = "moveCursorAcrossDisplays"
	settingsIDAutoMaximize                             = "autoMaximize"
	settingsIDCenterAcrossDisplays                     = "centerAcrossDisplays"
	settingsIDCyclingOverlapOffset                     = "cyclingOverlapOffset"
	settingsIDStackSameSizeOnly                        = "stackSameSizeOnly"
	settingsIDStackBadge                               = "stackBadge"
	settingsIDHorizontalSplitRatio                     = "horizontalSplitRatio"
	settingsIDVerticalSplitRatio                       = "verticalSplitRatio"
	settingsIDTodo                                     = "todo"
	settingsIDTodoSidebarWidth                         = "todoSidebarWidth"
	settingsIDTodoSidebarWidthUnit                     = "todoSidebarWidthUnit"
	settingsIDTodoSidebarSide                          = "todoSidebarSide"
	settingsIDStageSize                                = "stageSize"
	settingsIDExperimentalWindowAnimations             = "experimentalWindowAnimations"
	settingsIDHalvesPreserveOtherAxisSize              = "halvesPreserveOtherAxisSize"
	settingsIDShowMinimumWindowSizeWarning             = "showMinimumWindowSizeWarning"
	settingsIDShowAdditionalSizesInMenu                = "showAdditionalSizesInMenu"
	settingsIDMouseButtonShortcutsUseWindowUnderCursor = "mouseButtonShortcutsUseWindowUnderCursor"
	settingsIDCombinedDisplayMode                      = "combinedDisplayMode"
	settingsIDLaunchOnLogin                            = "launchOnLogin"
	settingsIDHideMenubarIcon                          = "hideMenubarIcon"
	settingsIDVersion                                  = "version"
	settingsIDAllowAnyShortcut                         = "allowAnyShortcut"
	settingsIDImportRectangleConfig                    = "importRectangleConfig"
	settingsIDExportRectangleConfig                    = "exportRectangleConfig"
	settingsIDShortcutPreset                           = "shortcutPreset"
)

// settingsPresetCustom is the shortcut preset choice shown when the shortcut list is
// not one preset's unchanged defaults. It cannot be chosen.
const settingsPresetCustom = "custom"

// The ranges of upstream's sliders and fields: the gap slider (0...100), the
// Stage Manager slider (0...400) and the split ratio fields (1...99). Upstream's
// Todo width field has no limit; this one stops at a width no display has.
const (
	settingsGapSizeMax    = 100
	settingsStageSizeMax  = 400
	settingsSplitRatioMin = 1
	settingsSplitRatioMax = 99
	settingsTodoWidthMax  = 10000
)

// The values upstream's toggles write when they turn on a numeric setting: the
// standard footprint animation duration and a 20 point snap distance.
const (
	settingsFootprintAnimationOn      = 0.75
	settingsSnapBeforeReachingEdgesOn = 20
)

// settingsPanelOpen and settingsPanelSave are the file panels a button runs
// before its change is sent: an open panel for a JSON file, or a save panel.
const (
	settingsPanelOpen = "open"
	settingsPanelSave = "save"
)

type settingsControlKind string

const (
	settingsControlToggle settingsControlKind = "toggle"
	settingsControlPopup  settingsControlKind = "popup"
	settingsControlSlider settingsControlKind = "slider"
	// A number is a whole-number field, sent when editing ends.
	settingsControlNumber settingsControlKind = "number"
	// Choices are a row of checkboxes; the value is the checked option values,
	// comma-separated, in option order.
	settingsControlChoices settingsControlKind = "choices"
	// A button sends an empty value, or the path its panel chose.
	settingsControlButton settingsControlKind = "button"
	// A label shows Title with Text at the trailing edge, and a section is a
	// heading (or a separator line without a title). Neither sends changes.
	settingsControlLabel   settingsControlKind = "label"
	settingsControlSection settingsControlKind = "section"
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
// a slider and a number use Min, Max, Number and Unit, choices use Options and
// Values, a button uses Panel, FileName and Dir (the folder its panel starts in),
// and a label uses Text. Symbol is an SF
// Symbol for a section or a button. Note is a caption under the row. Confirm, when
// set, asks before a popup or button change is sent. A hidden row keeps its place
// in the window's structure, so showing it does not rebuild the tab.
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
	Values   []string            `json:"values,omitempty"`
	Text     string              `json:"text,omitempty"`
	Symbol   string              `json:"symbol,omitempty"`
	Panel    string              `json:"panel,omitempty"`
	FileName string              `json:"fileName,omitempty"`
	Dir      string              `json:"dir,omitempty"`
	Hidden   bool                `json:"hidden,omitempty"`
	// Placeholder and Prompt are what a shortcut recorder shows while unbound and
	// while it records.
	Placeholder string           `json:"placeholder,omitempty"`
	Prompt      string           `json:"prompt,omitempty"`
	Confirm     *settingsConfirm `json:"confirm,omitempty"`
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
	// HasConfig is whether there is a --config file to save changes to, and
	// ConfigDir is the folder that holds it.
	HasConfig bool
	ConfigDir string
	// LoginItemAvailable is whether the login item backend exists, and
	// LaunchAtLogin is whether the login item is enabled.
	LoginItemAvailable bool
	LaunchAtLogin      bool
	// Version is this build's version, shown on App Settings.
	Version string
	// SeparateSpaces is whether each display has its own Space, which hides
	// combined display mode as upstream does.
	SeparateSpaces bool
	// PortraitConnected is whether a portrait display is connected, which shows
	// the portrait snap area pickers as upstream does.
	PortraitConnected bool
	// RowErrors maps a control ID to why its last change was refused, shown as
	// the row's caption.
	RowErrors map[string]string
}

// settingsWindowTitle is the Settings… menu item's title.
func settingsWindowTitle() string { return localize.Text("Settings…") }

// settingsToggle is a toggle row bound to one boolean setting.
func settingsToggle(id, title string, on, editable bool) settingsControl {
	return settingsControl{ID: id, Kind: settingsControlToggle, Title: localize.Text(title), Enabled: editable, On: on}
}

// settingsBoolToggle is a toggle row for the boolean setting whose JSON key is
// id, showing that setting's value.
func settingsBoolToggle(settings SettingsSnapshot, id, title string, editable bool) settingsControl {
	return settingsToggle(id, title, *settingsField(&settings, id).(*bool), editable)
}

// settingsSection is a section heading. An empty title is a plain separator.
func settingsSection(id, title, symbol string) settingsControl {
	control := settingsControl{ID: id, Kind: settingsControlSection, Symbol: symbol, Enabled: true}
	if title != "" {
		control.Title = localize.Text(title)
	}
	return control
}

// withNote returns control with a caption.
func withNote(control settingsControl, note string) settingsControl {
	control.Note = localize.Text(note)
	return control
}

// hiddenUnless returns control hidden when visible is false. Upstream shows some
// rows only while another setting makes them matter; the window keeps them in its
// structure and hides them, so the layout does not rebuild.
func hiddenUnless(control settingsControl, visible bool) settingsControl {
	control.Hidden = !visible
	return control
}

// settingsWindowModelFor maps settings to the window's model.
func settingsWindowModelFor(settings SettingsSnapshot, env settingsWindowEnv) settingsWindowModel {
	model := settingsWindowModel{}
	if !env.HasConfig {
		model.Notice = localize.Text("These settings can't be saved without a configuration file. Start listen with --config FILE to change them here.")
	}
	model.Tabs = []settingsTab{
		{ID: "shortcuts", Title: localize.Text("Shortcuts"), Symbol: "keyboard", Controls: settingsShortcutControls(settings, env.HasConfig)},
		{ID: "snapAreas", Title: localize.Text("Snap Areas"), Symbol: "rectangle.split.2x2", Controls: append(settingsSnapAreaControls(settings, env.HasConfig), settingsSnapAreaPickerControls(settings, env.PortraitConnected, env.HasConfig)...)},
		{ID: "behavior", Title: localize.Text("Behavior"), Symbol: "gearshape", Controls: settingsBehaviorControls(settings, env)},
		{ID: "appSettings", Title: localize.Text("App Settings"), Symbol: "app.badge", Controls: settingsAppControls(settings, env)},
	}
	for i := range model.Tabs {
		for j := range model.Tabs[i].Controls {
			if msg := env.RowErrors[model.Tabs[i].Controls[j].ID]; msg != "" {
				model.Tabs[i].Controls[j].Note = msg
			}
		}
	}
	return model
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
