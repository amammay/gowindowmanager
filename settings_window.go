package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Settings window (upstream issue #17: AppDelegate.openPreferences and the
// SettingsWindow views). The status menu's Settings… item opens one native window,
// and opening it again brings the same window forward. Its tabs follow upstream's
// SettingsTabViewController order and names: Shortcuts, Snap Areas, Behavior and
// App Settings. The Shortcuts tab, the recorders and the snap area pickers are in
// settings_shortcuts.go and settings_snap_pickers.go.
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

type settingsModeChoice struct {
	mode  SubsequentExecutionMode
	title string
}

// settingsCycleSize is one cycle size checkbox: its selectedCycleSizes bit and
// upstream's title.
type settingsCycleSize struct {
	bit   int
	title string
}

// settingsCycleSizes are upstream's CycleSize.sortedSizes: one half first, then
// the larger sizes, then the smaller ones.
var settingsCycleSizes = []settingsCycleSize{
	{cycleOneHalf, "½"},
	{cycleTwoThirds, "⅔"},
	{cycleThreeQuarters, "¾"},
	{cycleOneQuarter, "¼"},
	{cycleOneThird, "⅓"},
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

// settingsToggle is a toggle row bound to one boolean setting.
func settingsToggle(id, title string, on, editable bool) settingsControl {
	return settingsControl{ID: id, Kind: settingsControlToggle, Title: localize(title), Enabled: editable, On: on}
}

// settingsSection is a section heading. An empty title is a plain separator.
func settingsSection(id, title, symbol string) settingsControl {
	control := settingsControl{ID: id, Kind: settingsControlSection, Symbol: symbol, Enabled: true}
	if title != "" {
		control.Title = localize(title)
	}
	return control
}

// withNote returns control with a caption.
func withNote(control settingsControl, note string) settingsControl {
	control.Note = localize(note)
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
		model.Notice = localize("These settings can't be saved without a configuration file. Start listen with --config FILE to change them here.")
	}
	model.Tabs = []settingsTab{
		{ID: "shortcuts", Title: localize("Shortcuts"), Symbol: "keyboard", Controls: settingsShortcutControls(settings, env.HasConfig)},
		{ID: "snapAreas", Title: localize("Snap Areas"), Symbol: "rectangle.split.2x2", Controls: append(settingsSnapAreaControls(settings, env.HasConfig), settingsSnapAreaPickerControls(settings, env.PortraitConnected, env.HasConfig)...)},
		{ID: "behavior", Title: localize("Behavior"), Symbol: "gearshape", Controls: settingsBehaviorControls(settings, env)},
		{ID: "appSettings", Title: localize("App Settings"), Symbol: "app.badge", Controls: settingsAppControls(settings, env)},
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

// settingsSnapAreaControls mirrors the toggles of upstream's SnapAreaSettingsView;
// settingsSnapAreaPickerControls follows them with the per-area pickers.
func settingsSnapAreaControls(settings SettingsSnapshot, editable bool) []settingsControl {
	blur := settingsControl{
		ID: settingsIDBlurAppearance, Kind: settingsControlPopup, Title: localize("Blur appearance"), Enabled: editable,
		Options: []settingsOption{
			{Value: strconv.Itoa(blurAppearanceSystem), Title: localize("Follow System")},
			{Value: strconv.Itoa(blurAppearanceLight), Title: localize("Light")},
			{Value: strconv.Itoa(blurAppearanceDark), Title: localize("Dark")},
		},
		Selected: strconv.Itoa(settings.BlurAppearance),
	}
	sizeChange := settingsToggle(settingsIDUnsnapRestoreFromSizeChange, "Also restore windows resized with Larger or Smaller", settings.UnsnapRestoreFromSizeChange, editable && settings.UnsnapRestore)
	return []settingsControl{
		settingsToggle(settingsIDWindowSnapping, "Snap windows by dragging", settings.WindowSnapping, editable),
		settingsToggle(settingsIDUnsnapRestore, "Restore window size when unsnapped", settings.UnsnapRestore, editable),
		sizeChange,
		settingsSection("snapAreas.footprint", "", ""),
		settingsToggle(settingsIDHapticFeedbackOnSnap, "Haptic feedback", settings.HapticFeedbackOnSnap, editable),
		settingsToggle(settingsIDAnimateFootprint, "Animate footprint", settings.FootprintAnimationDurationMultiplier > 0, editable),
		settingsToggle(settingsIDFootprintBlur, "Blur footprint", settings.FootprintBlur, editable),
		hiddenUnless(blur, settings.FootprintBlur),
		settingsToggle(settingsIDSnapBeforeReachingEdges, "Snap before reaching screen edges", settings.SnapBeforeReachingEdges > 0, editable),
		// Upstream shows this toggle only once missionControlDragging has been set;
		// this port cannot tell an unset value from true, so it is always shown.
		settingsToggle(settingsIDPreventMissionControlDragging, "Prevent Mission Control from triggering while dragging", !settings.MissionControlDragging, editable),
	}
}

// settingsBehaviorControls mirrors upstream's BehaviorSettingsView. The disclosure
// groups are section headings here.
func settingsBehaviorControls(settings SettingsSnapshot, env settingsWindowEnv) []settingsControl {
	editable := env.HasConfig
	modes := make([]settingsOption, 0, len(settingsSubsequentModes))
	for _, m := range settingsSubsequentModes {
		modes = append(modes, settingsOption{Value: string(m.mode), Title: localize(m.title)})
	}
	selectedMode := string(settings.SubsequentExecutionMode)
	if !slices.ContainsFunc(modes, func(o settingsOption) bool { return o.Value == selectedMode }) {
		// An unknown mode stays shown as itself rather than as another choice.
		modes = append(modes, settingsOption{Value: selectedMode, Title: selectedMode, Disabled: true})
	}
	resizes := subsequentModeResizes(settings.SubsequentExecutionMode)

	sizes := settingsControl{ID: settingsIDSelectedCycleSizes, Kind: settingsControlChoices, Enabled: editable, Title: localize("Cycle sizes")}
	for _, size := range settingsCycleSizes {
		value := strconv.Itoa(size.bit)
		sizes.Options = append(sizes.Options, settingsOption{Value: value, Title: localize(size.title)})
		if settings.SelectedCycleSizes&size.bit != 0 {
			sizes.Values = append(sizes.Values, value)
		}
	}
	axis := settingsControl{
		ID: settingsIDCornerCycleExpansionAxis, Kind: settingsControlPopup, Title: localize("Cyclic corner shortcuts expand"), Enabled: editable,
		Options: []settingsOption{{Value: "0", Title: localize("horizontally")}, {Value: "1", Title: localize("vertically")},
			{Value: "2", Title: localize("based on display orientation")}},
		Selected: strconv.Itoa(settings.CornerCycleExpansionAxis),
	}
	split := func(id, title string, value float64) settingsControl {
		return settingsControl{ID: id, Kind: settingsControlNumber, Title: localize(title), Enabled: editable, Min: settingsSplitRatioMin, Max: settingsSplitRatioMax, Number: value, Unit: "%"}
	}
	todoWidth := settingsControl{ID: settingsIDTodoSidebarWidth, Kind: settingsControlNumber, Title: localize("Todo app width"), Enabled: editable, Min: 0, Max: settingsTodoWidthMax, Number: settings.TodoSidebarWidth}
	todoUnit := settingsControl{
		ID: settingsIDTodoSidebarWidthUnit, Kind: settingsControlPopup, Title: localize("Todo width unit"), Enabled: editable,
		Options:  []settingsOption{{Value: strconv.Itoa(int(todoWidthPixels)), Title: localize("px")}, {Value: strconv.Itoa(int(todoWidthPercent)), Title: localize("%")}},
		Selected: strconv.Itoa(int(settings.TodoSidebarWidthUnit)),
	}
	todoSideControl := settingsControl{
		ID: settingsIDTodoSidebarSide, Kind: settingsControlPopup, Title: localize("Todo side"), Enabled: editable,
		Options:  []settingsOption{{Value: strconv.Itoa(int(todoSideLeft)), Title: localize("Todo Side Left")}, {Value: strconv.Itoa(int(todoSideRight)), Title: localize("Todo Side Right")}},
		Selected: strconv.Itoa(int(settings.TodoSidebarSide)),
	}

	return []settingsControl{
		{ID: settingsIDSubsequentExecutionMode, Kind: settingsControlPopup, Title: localize("Repeated commands"), Enabled: editable, Options: modes, Selected: selectedMode},
		hiddenUnless(sizes, resizes),
		hiddenUnless(axis, resizes),
		// Upstream shows this toggle only while it is on.
		hiddenUnless(settingsToggle(settingsIDCooperativeCornerResize, "Resize adjacent windows when cycling side or corner shortcuts", settings.CooperativeCornerResize, editable), resizes && settings.CooperativeCornerResize),
		{ID: settingsIDGapSize, Kind: settingsControlSlider, Title: localize("Gaps between windows"), Enabled: editable, Min: 0, Max: settingsGapSizeMax, Number: settings.GapSize, Unit: localize("px")},
		hiddenUnless(settingsToggle(settingsIDSkipGapTopEdge, "Remove top gap when snapping to top edge", settings.SkipGapTopEdge, editable), settings.GapSize > 0),

		settingsSection("behavior.maximize", "Maximize Settings", "arrow.up.left.and.arrow.down.right"),
		settingsToggle(settingsIDDoubleClickTitleBar, "Double-click window title bar to maximize/restore", settings.DoubleClickTitleBar != "", editable),
		settingsToggle(settingsIDRepeatedMaximizeRestoresPrevious, "Repeated maximize restores the previous size and position", settings.RepeatedMaximizeRestoresPrevious, editable),
		withNote(settingsToggle(settingsIDGreenButtonOverride, "Green stoplight button maximizes instead of Full Screen", settings.GreenButtonOverride, editable), "Hold any modifier key or use the window menu for default macOS behavior"),

		settingsSection("behavior.acrossDisplays", "Across Display Settings", "display.2"),
		// Upstream 2.0.5 (1e13c27, 5729395) shows cursor screen detection here, always.
		withNote(settingsToggle(settingsIDUseCursorScreenDetection, "Move window to display where cursor is", settings.UseCursorScreenDetection, editable), "Commands use the display containing the cursor instead of the window."),
		settingsToggle(settingsIDMoveCursorAcrossDisplays, "Move cursor along with window across displays", settings.MoveCursorAcrossDisplays, editable),
		settingsToggle(settingsIDAutoMaximize, "Preserve maximize state when moving across displays", settings.AutoMaximize, editable),
		withNote(settingsToggle(settingsIDCenterAcrossDisplays, "Center windows when moving across displays", settings.CenterAcrossDisplays, editable), "When off, window-to-screen edges are preserved where applicable."),

		settingsSection("behavior.stacked", "Stacked Windows", "square.on.square"),
		withNote(settingsToggle(settingsIDCyclingOverlapOffset, "Offset window position on overlap", settings.CyclingOverlapOffset, editable), "This leaves a little space showing the window below and is best with gaps between windows"),
		withNote(settingsToggle(settingsIDStackSameSizeOnly, "Only stack windows of the same size", settings.StackSameSizeOnly, editable), "For the window list and the cycle shortcuts. When off, windows stacked at the same top-left position count whatever their size"),
		withNote(settingsToggle(settingsIDStackBadge, "Show stacked window list on hover", settings.StackBadge, editable), "Hover cursor near the top left corner of a window to show the list"),
		settingsAppShortcutRow(settings, settingsAppShortcutToggleStackBadge, "Toggle window list", editable),
		settingsShortcutRow(settings, "cycle-stacked-windows", localize("Cycle stacked windows"), editable),
		withNote(settingsShortcutRow(settings, "cycle-stacked-windows-backward", localize("Cycle stacked windows backward"), editable), "Bring forward the windows snapped to the same area as the focused window, one at a time"),

		settingsSection("behavior.splitRatio", "Side Split Ratio", "rectangle.split.2x1"),
		split(settingsIDHorizontalSplitRatio, "Horizontal (L/R, %)", settings.HorizontalSplitRatio),
		split(settingsIDVerticalSplitRatio, "Vertical (T/B, %)", settings.VerticalSplitRatio),

		settingsSection("behavior.todo", "Todo Mode", "list.bullet.rectangle.portrait"),
		settingsToggle(settingsIDTodo, "Show Todo Mode in menu", settings.Todo, editable),
		hiddenUnless(todoWidth, settings.Todo),
		hiddenUnless(todoUnit, settings.Todo),
		hiddenUnless(todoSideControl, settings.Todo),
		hiddenUnless(settingsAppShortcutRow(settings, settingsAppShortcutToggleTodo, "Toggle Todo", editable), settings.Todo),
		hiddenUnless(settingsAppShortcutRow(settings, settingsAppShortcutReflowTodo, "Reflow Todo", editable), settings.Todo),

		settingsSection("behavior.stage", "Stage Manager", "squares.leading.rectangle"),
		withNote(settingsControl{ID: settingsIDStageSize, Kind: settingsControlSlider, Title: localize("Recent apps area"), Enabled: editable, Min: 0, Max: settingsStageSizeMax, Number: settings.StageSize, Unit: localize("px")}, "If the area is too small, recent apps will be hidden"),

		settingsSection("behavior.extras", "Extras", "ellipsis.viewfinder"),
		settingsToggle(settingsIDExperimentalWindowAnimations, "Animate windows", settings.ExperimentalWindowAnimations, editable),
		settingsToggle(settingsIDHalvesPreserveOtherAxisSize, "Preserve side axis size for half actions, similar to Windows", settings.HalvesPreserveOtherAxisSize, editable),
		settingsToggle(settingsIDShowMinimumWindowSizeWarning, "Show warning when windows cannot be resized small enough", settings.ShowMinimumWindowSizeWarning, editable),
		// Upstream's title marks Extra in Markdown italics; the window shows plain text.
		{ID: settingsIDShowAdditionalSizesInMenu, Kind: settingsControlToggle, Title: strings.ReplaceAll(localize("Show *Extra* shortcuts in menu"), "*", ""), Enabled: editable, On: settings.ShowAdditionalSizesInMenu},
		withNote(settingsToggle(settingsIDMouseButtonShortcutsUseWindowUnderCursor, "Mouse button shortcuts act on the window under the pointer", settings.MouseButtonShortcutsUseWindowUnderCursor, editable), "Keyboard shortcuts always act on the focused window"),
		// Upstream shows this toggle only when displays share one Space.
		hiddenUnless(withNote(settingsToggle(settingsIDCombinedDisplayMode, "Treat multiple displays as one", settings.CombinedDisplayMode, editable), "When using multiple displays, treats them as a single display. Requires System Settings > Desktop & Dock > Displays have separate Spaces to be OFF."), !env.SeparateSpaces),
	}
}

// settingsAppControls mirrors upstream's AppSettingsView. Upstream's update
// controls have no counterpart, so the version is shown on its own line.
func settingsAppControls(settings SettingsSnapshot, env settingsWindowEnv) []settingsControl {
	editable := env.HasConfig
	launch := settingsToggle(settingsIDLaunchOnLogin, "Launch on login", env.LaunchAtLogin, editable && env.LoginItemAvailable)
	if env.HasConfig && !env.LoginItemAvailable {
		launch.Note = localize("Unavailable: the home directory is unknown.")
	}
	hide := settingsToggle(settingsIDHideMenubarIcon, "Hide menu bar icon", settings.HideMenubarIcon, editable)
	if settings.HideMenubarIcon {
		hide.Note = strings.Replace(localize("When the menu bar icon is hidden, relaunch Rectangle from Finder to open"), "Rectangle", "rectanglego", 1)
	}
	version := env.Version
	if version == "" {
		version = "dev"
	}
	importButton := settingsControl{
		ID: settingsIDImportRectangleConfig, Kind: settingsControlButton, Title: localize("Import"), Symbol: "square.and.arrow.down", Enabled: editable, Panel: settingsPanelOpen, Dir: env.ConfigDir,
		Confirm: &settingsConfirm{
			Message: localize("Import"),
			Info:    localize("Importing a Rectangle configuration replaces every setting in the configuration file."),
			OK:      localize("Import"),
			Cancel:  localize("Cancel"),
		},
	}
	// Export reads only the settings in use, so it works without a --config file.
	// Both panels start next to the --config file.
	exportButton := settingsControl{ID: settingsIDExportRectangleConfig, Kind: settingsControlButton, Title: localize("Export"), Symbol: "square.and.arrow.up", Enabled: true, Panel: settingsPanelSave, FileName: "RectangleConfig.json", Dir: env.ConfigDir}
	return []settingsControl{
		launch,
		hide,
		settingsSection("appSettings.version", "", ""),
		{ID: settingsIDVersion, Kind: settingsControlLabel, Title: "rectanglego", Text: "v" + strings.TrimPrefix(version, "v"), Enabled: true},
		settingsSection("appSettings.shortcuts", "", ""),
		settingsToggle(settingsIDAllowAnyShortcut, "Remove keyboard shortcut restrictions", settings.AllowAnyShortcut, editable),
		settingsSection("appSettings.config", "", ""),
		importButton,
		exportButton,
		settingsPresetControl(settings, editable),
		{
			ID: settingsIDRestoreDefaults, Kind: settingsControlButton, Title: localize("Restore Default Shortcuts & Snap Areas"), Enabled: editable,
			Confirm: &settingsConfirm{
				Message: localize("Default Shortcuts"),
				Info:    localize("Every shortcut is replaced by the defaults of the selected set, and the snap areas by their defaults."),
				OK:      localize("Restore"),
				Cancel:  localize("Cancel"),
			},
		},
	}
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

// settingsBoolFields maps each toggle bound directly to one boolean setting to
// that setting.
var settingsBoolFields = map[string]func(*SettingsSnapshot) *bool{
	settingsIDWindowSnapping:                           func(s *SettingsSnapshot) *bool { return &s.WindowSnapping },
	settingsIDUnsnapRestore:                            func(s *SettingsSnapshot) *bool { return &s.UnsnapRestore },
	settingsIDUnsnapRestoreFromSizeChange:              func(s *SettingsSnapshot) *bool { return &s.UnsnapRestoreFromSizeChange },
	settingsIDHapticFeedbackOnSnap:                     func(s *SettingsSnapshot) *bool { return &s.HapticFeedbackOnSnap },
	settingsIDFootprintBlur:                            func(s *SettingsSnapshot) *bool { return &s.FootprintBlur },
	settingsIDCooperativeCornerResize:                  func(s *SettingsSnapshot) *bool { return &s.CooperativeCornerResize },
	settingsIDSkipGapTopEdge:                           func(s *SettingsSnapshot) *bool { return &s.SkipGapTopEdge },
	settingsIDUseCursorScreenDetection:                 func(s *SettingsSnapshot) *bool { return &s.UseCursorScreenDetection },
	settingsIDRepeatedMaximizeRestoresPrevious:         func(s *SettingsSnapshot) *bool { return &s.RepeatedMaximizeRestoresPrevious },
	settingsIDGreenButtonOverride:                      func(s *SettingsSnapshot) *bool { return &s.GreenButtonOverride },
	settingsIDMoveCursorAcrossDisplays:                 func(s *SettingsSnapshot) *bool { return &s.MoveCursorAcrossDisplays },
	settingsIDAutoMaximize:                             func(s *SettingsSnapshot) *bool { return &s.AutoMaximize },
	settingsIDCenterAcrossDisplays:                     func(s *SettingsSnapshot) *bool { return &s.CenterAcrossDisplays },
	settingsIDCyclingOverlapOffset:                     func(s *SettingsSnapshot) *bool { return &s.CyclingOverlapOffset },
	settingsIDStackSameSizeOnly:                        func(s *SettingsSnapshot) *bool { return &s.StackSameSizeOnly },
	settingsIDStackBadge:                               func(s *SettingsSnapshot) *bool { return &s.StackBadge },
	settingsIDTodo:                                     func(s *SettingsSnapshot) *bool { return &s.Todo },
	settingsIDExperimentalWindowAnimations:             func(s *SettingsSnapshot) *bool { return &s.ExperimentalWindowAnimations },
	settingsIDHalvesPreserveOtherAxisSize:              func(s *SettingsSnapshot) *bool { return &s.HalvesPreserveOtherAxisSize },
	settingsIDShowMinimumWindowSizeWarning:             func(s *SettingsSnapshot) *bool { return &s.ShowMinimumWindowSizeWarning },
	settingsIDShowAdditionalSizesInMenu:                func(s *SettingsSnapshot) *bool { return &s.ShowAdditionalSizesInMenu },
	settingsIDMouseButtonShortcutsUseWindowUnderCursor: func(s *SettingsSnapshot) *bool { return &s.MouseButtonShortcutsUseWindowUnderCursor },
	settingsIDCombinedDisplayMode:                      func(s *SettingsSnapshot) *bool { return &s.CombinedDisplayMode },
	settingsIDHideMenubarIcon:                          func(s *SettingsSnapshot) *bool { return &s.HideMenubarIcon },
	settingsIDAllowAnyShortcut:                         func(s *SettingsSnapshot) *bool { return &s.AllowAnyShortcut },
}

// settingsChanged sets *field to value and reports whether it changed.
func settingsChanged[T comparable](field *T, value T) bool {
	if *field == value {
		return false
	}
	*field = value
	return true
}

// applySettingsWindowChange applies one window change to settings and reports
// whether they changed. An unknown control or an invalid value is an error and
// leaves settings as they were. Launch on login, import and export are not
// file-only changes and are refused here; the controller runs them itself.
func applySettingsWindowChange(settings *SettingsSnapshot, change settingsWindowChange) (bool, error) {
	return applySettingsWindowChangeOn(settings, change, 0)
}

// applySettingsWindowChangeOn is applySettingsWindowChange with the visible width
// of the Todo display, which converts the Todo width when its unit changes, as
// upstream's TodoManager.changeSidebarWidthUnit does. Zero keeps the number.
func applySettingsWindowChangeOn(settings *SettingsSnapshot, change settingsWindowChange, todoVisibleWidth float64) (bool, error) {
	parseBool := func() (bool, error) {
		value, err := strconv.ParseBool(change.Value)
		if err != nil {
			return false, fmt.Errorf("settings window: %s must be true or false, got %q", change.ID, change.Value)
		}
		return value, nil
	}
	parseNumber := func(lo, hi float64) (float64, error) {
		value, err := strconv.ParseFloat(strings.TrimSpace(change.Value), 64)
		if err != nil || math.IsNaN(value) || value < lo || value > hi {
			return 0, fmt.Errorf("settings window: %s must be a number from %g to %g, got %q", change.ID, lo, hi, change.Value)
		}
		// Sliders move continuously and upstream's fields take whole numbers, so
		// the value written is the whole number shown.
		return math.Round(value), nil
	}
	parseChoice := func(choices ...int) (int, error) {
		value, err := strconv.Atoi(change.Value)
		if err != nil || !slices.Contains(choices, value) {
			return 0, fmt.Errorf("settings window: unknown %s %q", change.ID, change.Value)
		}
		return value, nil
	}
	if action, ok := strings.CutPrefix(change.ID, settingsShortcutPrefix); ok {
		return applySettingsShortcutChange(settings, action, change.Value)
	}
	if key, ok := strings.CutPrefix(change.ID, settingsAppShortcutPrefix); ok {
		return applySettingsAppShortcutChange(settings, key, change.Value)
	}
	if rest, ok := strings.CutPrefix(change.ID, settingsSnapAreaPrefix); ok {
		return applySettingsSnapAreaChange(settings, rest, change.Value)
	}
	if field, ok := settingsBoolFields[change.ID]; ok {
		value, err := parseBool()
		if err != nil {
			return false, err
		}
		return settingsChanged(field(settings), value), nil
	}
	switch change.ID {
	case settingsIDAnimateFootprint:
		on, err := parseBool()
		if err != nil {
			return false, err
		}
		// Upstream keeps a custom multiplier when turning the animation on, and
		// sets 0.75 (the standard duration) only when it was off.
		if on == (settings.FootprintAnimationDurationMultiplier > 0) {
			return false, nil
		}
		settings.FootprintAnimationDurationMultiplier = 0
		if on {
			settings.FootprintAnimationDurationMultiplier = settingsFootprintAnimationOn
		}
		return true, nil
	case settingsIDSnapBeforeReachingEdges:
		on, err := parseBool()
		if err != nil {
			return false, err
		}
		// As upstream, a distance that is already on stays as it is.
		if on == (settings.SnapBeforeReachingEdges > 0) {
			return false, nil
		}
		settings.SnapBeforeReachingEdges = 0
		if on {
			settings.SnapBeforeReachingEdges = settingsSnapBeforeReachingEdgesOn
		}
		return true, nil
	case settingsIDPreventMissionControlDragging:
		prevent, err := parseBool()
		if err != nil {
			return false, err
		}
		return settingsChanged(&settings.MissionControlDragging, !prevent), nil
	case settingsIDDoubleClickTitleBar:
		on, err := parseBool()
		if err != nil {
			return false, err
		}
		// Upstream's toggle stores maximize when on; another action that was set
		// counts as on and is kept.
		if on == (settings.DoubleClickTitleBar != "") {
			return false, nil
		}
		settings.DoubleClickTitleBar = ""
		if on {
			settings.DoubleClickTitleBar = "maximize"
		}
		return true, nil
	case settingsIDBlurAppearance:
		value, err := parseChoice(blurAppearanceSystem, blurAppearanceLight, blurAppearanceDark)
		if err != nil {
			return false, err
		}
		return settingsChanged(&settings.BlurAppearance, value), nil
	case settingsIDCornerCycleExpansionAxis:
		value, err := parseChoice(cornerCycleExpansionHorizontal, cornerCycleExpansionVertical, cornerCycleExpansionDisplayOrientation)
		if err != nil {
			return false, err
		}
		return settingsChanged(&settings.CornerCycleExpansionAxis, value), nil
	case settingsIDSelectedCycleSizes:
		bits := 0
		if change.Value != "" {
			for _, part := range strings.Split(change.Value, ",") {
				bit, err := strconv.Atoi(part)
				if err != nil || !slices.ContainsFunc(settingsCycleSizes, func(c settingsCycleSize) bool { return c.bit == bit }) {
					return false, fmt.Errorf("settings window: unknown cycle size %q", part)
				}
				bits |= bit
			}
		}
		return settingsChanged(&settings.SelectedCycleSizes, bits), nil
	case settingsIDSubsequentExecutionMode:
		mode := SubsequentExecutionMode(change.Value)
		if !slices.ContainsFunc(settingsSubsequentModes, func(m settingsModeChoice) bool { return m.mode == mode }) {
			return false, fmt.Errorf("settings window: unknown subsequentExecutionMode %q", change.Value)
		}
		return settingsChanged(&settings.SubsequentExecutionMode, mode), nil
	case settingsIDGapSize:
		value, err := parseNumber(0, settingsGapSizeMax)
		if err != nil {
			return false, err
		}
		return settingsChanged(&settings.GapSize, value), nil
	case settingsIDStageSize:
		value, err := parseNumber(0, settingsStageSizeMax)
		if err != nil {
			return false, err
		}
		return settingsChanged(&settings.StageSize, value), nil
	case settingsIDHorizontalSplitRatio, settingsIDVerticalSplitRatio:
		value, err := parseNumber(settingsSplitRatioMin, settingsSplitRatioMax)
		if err != nil {
			return false, err
		}
		if change.ID == settingsIDHorizontalSplitRatio {
			return settingsChanged(&settings.HorizontalSplitRatio, value), nil
		}
		return settingsChanged(&settings.VerticalSplitRatio, value), nil
	case settingsIDTodoSidebarWidth:
		value, err := parseNumber(0, settingsTodoWidthMax)
		if err != nil {
			return false, err
		}
		return settingsChanged(&settings.TodoSidebarWidth, value), nil
	case settingsIDTodoSidebarWidthUnit:
		value, err := parseChoice(int(todoWidthPixels), int(todoWidthPercent))
		if err != nil {
			return false, err
		}
		unit := todoWidthUnit(value)
		if settings.TodoSidebarWidthUnit == unit {
			return false, nil
		}
		if todoVisibleWidth > 0 {
			settings.TodoSidebarWidth = todoConvertWidth(settings.TodoSidebarWidth, unit, todoVisibleWidth)
		}
		settings.TodoSidebarWidthUnit = unit
		return true, nil
	case settingsIDTodoSidebarSide:
		value, err := parseChoice(int(todoSideLeft), int(todoSideRight))
		if err != nil {
			return false, err
		}
		return settingsChanged(&settings.TodoSidebarSide, todoSide(value)), nil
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
	case settingsIDRestoreShortcuts, settingsIDRestoreDefaults:
		return restoreDefaultShortcuts(settings, change.ID == settingsIDRestoreDefaults)
	case settingsIDTileRowsMax, settingsIDTileColumnsMax:
		value, err := parseNumber(1, settingsTileMaxWindowsMax)
		if err != nil {
			return false, err
		}
		if change.ID == settingsIDTileRowsMax {
			return settingsChanged(&settings.TileRowsMaxWindows, int(value)), nil
		}
		return settingsChanged(&settings.TileColumnsMaxWindows, int(value)), nil
	case settingsIDWidthStepSize:
		value, err := parseNumber(1, settingsWidthStepMax)
		if err != nil {
			return false, err
		}
		return settingsChanged(&settings.WidthStepSize, value), nil
	case settingsIDLaunchOnLogin:
		return false, fmt.Errorf("settings window: launchOnLogin is applied through the login item")
	case settingsIDImportRectangleConfig, settingsIDExportRectangleConfig:
		return false, fmt.Errorf("settings window: %s is applied by the controller", change.ID)
	}
	return false, fmt.Errorf("settings window: unknown control %q", change.ID)
}

// settingsEnv is the model environment for the controller's current state.
func (c *menuBarController) settingsEnv() settingsWindowEnv {
	portrait := false
	if c.displays != nil {
		if ds, _, err := c.displays(); err == nil {
			portrait = portraitDisplayConnected(ds)
		}
	}
	return settingsWindowEnv{
		PortraitConnected:  portrait,
		RowErrors:          c.settingsErrors,
		HasConfig:          c.configPath != "",
		ConfigDir:          settingsConfigDir(c.configPath),
		LoginItemAvailable: c.loginItem != nil,
		LaunchAtLogin:      c.launchAtLogin,
		Version:            installedVersion(),
		SeparateSpaces:     screensHaveSeparateSpacesFunc(),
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
		err := c.applySettingsChange(change)
		// A refusal the window words itself is shown on the row until the row's
		// next change.
		delete(c.settingsErrors, change.ID)
		if msg := settingsRowError(err); msg != "" {
			if c.settingsErrors == nil {
				c.settingsErrors = map[string]string{}
			}
			c.settingsErrors[change.ID] = msg
		}
		if err != nil {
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
	if change.ID == settingsIDExportRectangleConfig {
		return c.exportRectangleConfig(change.Value)
	}
	if c.configPath == "" {
		c.log("menu bar: settings need --config so the change can be saved")
		return nil
	}
	switch change.ID {
	case settingsIDImportRectangleConfig:
		return c.importRectangleConfig(change.Value)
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
		changed, err := applySettingsWindowChangeOn(s, change, c.todoVisibleWidth())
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

// todoVisibleWidth is the visible width of the display the Todo sidebar uses,
// the primary display, or 0 when it is unknown.
func (c *menuBarController) todoVisibleWidth() float64 {
	if c.displays == nil {
		return 0
	}
	ds, primary, err := c.displays()
	if err != nil || primary < 0 || primary >= len(ds) {
		return 0
	}
	return ds[primary].Visible.Width
}

// exportRectangleConfig writes the settings in use to path as a Rectangle
// RectangleConfig.json document, as upstream's Export button does. It needs no
// --config file. Settings Rectangle has no key for are logged and left out.
func (c *menuBarController) exportRectangleConfig(path string) error {
	if path == "" {
		return fmt.Errorf("settings window: export needs a file")
	}
	data, notes, err := ExportRectangleConfig(c.settings)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("settings window: export: %w", err)
	}
	for _, note := range notes {
		c.log("menu bar: export: %s: %s: %s", note.Kind, note.Key, note.Message)
	}
	c.log("menu bar: exported settings to %s", path)
	return nil
}

// importRectangleConfig replaces the --config file with the settings converted
// from the Rectangle RectangleConfig.json document at path and reloads, as
// upstream's Import button loads the file into its defaults. The window asks
// before the panel opens. A document that does not convert leaves the file as it
// was.
func (c *menuBarController) importRectangleConfig(path string) error {
	if path == "" {
		return fmt.Errorf("settings window: import needs a file")
	}
	settings, notes, err := importRectangleConfigFile(path)
	if err != nil {
		return err
	}
	for _, note := range notes {
		c.log("menu bar: import: %s: %s: %s", note.Kind, note.Key, note.Message)
	}
	if err := WriteSettingsFile(c.configPath, settings); err != nil {
		return err
	}
	c.log("menu bar: imported %s into %s", path, c.configPath)
	return c.reloadListener()
}

// importRectangleConfigFile converts the Rectangle export at path.
func importRectangleConfigFile(path string) (SettingsSnapshot, []ImportNote, error) {
	f, err := os.Open(path)
	if err != nil {
		return SettingsSnapshot{}, nil, fmt.Errorf("open Rectangle config: %w", err)
	}
	defer f.Close()
	return ImportRectangleConfig(f)
}

// settingsConfigDir is the absolute folder of the --config file, or "" without one.
func settingsConfigDir(path string) string {
	if path == "" {
		return ""
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return filepath.Dir(path)
}
