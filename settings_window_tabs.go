package main

import (
	"slices"
	"strconv"
	"strings"

	"github.com/amammay/gowindowmanager/internal/localize"
)

// The Snap Areas, Behavior and App Settings tabs' rows, mirroring upstream's
// SnapAreaSettingsView, BehaviorSettingsView and AppSettingsView. The Shortcuts
// tab is in settings_shortcuts.go and the snap area pickers in
// settings_snap_pickers.go.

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
	{shortcutPresetGo, func() string { return "gowindowmanager" }},
	{shortcutPresetRectangleRecommended, func() string { return localize.Text("Recommended") }},
	{shortcutPresetSpectacle, func() string { return localize.Text("Spectacle") }},
}

// settingsSnapAreaControls mirrors the toggles of upstream's SnapAreaSettingsView;
// settingsSnapAreaPickerControls follows them with the per-area pickers.
func settingsSnapAreaControls(settings SettingsSnapshot, editable bool) []settingsControl {
	blur := settingsControl{
		ID: settingsIDBlurAppearance, Kind: settingsControlPopup, Title: localize.Text("Blur appearance"), Enabled: editable,
		Options: []settingsOption{
			{Value: strconv.Itoa(blurAppearanceSystem), Title: localize.Text("Follow System")},
			{Value: strconv.Itoa(blurAppearanceLight), Title: localize.Text("Light")},
			{Value: strconv.Itoa(blurAppearanceDark), Title: localize.Text("Dark")},
		},
		Selected: strconv.Itoa(settings.BlurAppearance),
	}
	sizeChange := settingsToggle(settingsIDUnsnapRestoreFromSizeChange, "Also restore windows resized with Larger or Smaller", settings.UnsnapRestoreFromSizeChange, editable && settings.UnsnapRestore)
	return []settingsControl{
		settingsBoolToggle(settings, settingsIDWindowSnapping, "Snap windows by dragging", editable),
		settingsBoolToggle(settings, settingsIDUnsnapRestore, "Restore window size when unsnapped", editable),
		sizeChange,
		settingsSection("snapAreas.footprint", "", ""),
		settingsBoolToggle(settings, settingsIDHapticFeedbackOnSnap, "Haptic feedback", editable),
		settingsToggle(settingsIDAnimateFootprint, "Animate footprint", settings.FootprintAnimationDurationMultiplier > 0, editable),
		settingsBoolToggle(settings, settingsIDFootprintBlur, "Blur footprint", editable),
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
	controls := settingsRepeatedCommandControls(settings, env)
	controls = append(controls, settingsGapControls(settings, env)...)
	controls = append(controls, settingsMaximizeControls(settings, env)...)
	controls = append(controls, settingsAcrossDisplaysControls(settings, env)...)
	controls = append(controls, settingsStackedControls(settings, env)...)
	controls = append(controls, settingsSplitRatioControls(settings, env)...)
	controls = append(controls, settingsTodoModeControls(settings, env)...)
	controls = append(controls, settingsStageManagerControls(settings, env)...)
	return append(controls, settingsExtrasControls(settings, env)...)
}

// settingsRepeatedCommandControls are the repeated-command controls. The cycle
// sizes and corner axis appear only when the chosen mode resizes windows.
func settingsRepeatedCommandControls(settings SettingsSnapshot, env settingsWindowEnv) []settingsControl {
	editable := env.HasConfig
	resizes := subsequentModeResizes(settings.SubsequentExecutionMode)
	return []settingsControl{
		settingsSubsequentModeControl(settings, editable),
		hiddenUnless(settingsCycleSizesControl(settings, editable), resizes),
		hiddenUnless(settingsCornerAxisControl(settings, editable), resizes),
		// Upstream shows this toggle only while it is on.
		hiddenUnless(settingsBoolToggle(settings, settingsIDCooperativeCornerResize, "Resize adjacent windows when cycling side or corner shortcuts", editable), resizes && settings.CooperativeCornerResize),
	}
}

// settingsSubsequentModeControl is the Repeated commands popup. A mode the
// settings hold but this window does not know stays shown as itself, disabled.
func settingsSubsequentModeControl(settings SettingsSnapshot, editable bool) settingsControl {
	modes := make([]settingsOption, 0, len(settingsSubsequentModes))
	for _, m := range settingsSubsequentModes {
		modes = append(modes, settingsOption{Value: string(m.mode), Title: localize.Text(m.title)})
	}
	selectedMode := string(settings.SubsequentExecutionMode)
	if !slices.ContainsFunc(modes, func(o settingsOption) bool { return o.Value == selectedMode }) {
		// An unknown mode stays shown as itself rather than as another choice.
		modes = append(modes, settingsOption{Value: selectedMode, Title: selectedMode, Disabled: true})
	}
	return settingsControl{ID: settingsIDSubsequentExecutionMode, Kind: settingsControlPopup, Title: localize.Text("Repeated commands"), Enabled: editable, Options: modes, Selected: selectedMode}
}

// settingsCycleSizesControl is the checkbox list of cycle sizes, with a value for
// each size that is selected.
func settingsCycleSizesControl(settings SettingsSnapshot, editable bool) settingsControl {
	sizes := settingsControl{ID: settingsIDSelectedCycleSizes, Kind: settingsControlChoices, Enabled: editable, Title: localize.Text("Cycle sizes")}
	for _, size := range settingsCycleSizes {
		value := strconv.Itoa(size.bit)
		sizes.Options = append(sizes.Options, settingsOption{Value: value, Title: localize.Text(size.title)})
		if settings.SelectedCycleSizes&size.bit != 0 {
			sizes.Values = append(sizes.Values, value)
		}
	}
	return sizes
}

// settingsCornerAxisControl is the popup for the axis a repeated corner shortcut
// expands along.
func settingsCornerAxisControl(settings SettingsSnapshot, editable bool) settingsControl {
	return settingsControl{
		ID: settingsIDCornerCycleExpansionAxis, Kind: settingsControlPopup, Title: localize.Text("Cyclic corner shortcuts expand"), Enabled: editable,
		Options: []settingsOption{
			{Value: strconv.Itoa(cornerCycleExpansionHorizontal), Title: localize.Text("horizontally")},
			{Value: strconv.Itoa(cornerCycleExpansionVertical), Title: localize.Text("vertically")},
			{Value: strconv.Itoa(cornerCycleExpansionDisplayOrientation), Title: localize.Text("based on display orientation")},
		},
		Selected: strconv.Itoa(settings.CornerCycleExpansionAxis),
	}
}

// settingsGapControls are the gap slider and, while there is a gap, its top
// edge toggle.
func settingsGapControls(settings SettingsSnapshot, env settingsWindowEnv) []settingsControl {
	editable := env.HasConfig
	return []settingsControl{
		{ID: settingsIDGapSize, Kind: settingsControlSlider, Title: localize.Text("Gaps between windows"), Enabled: editable, Min: 0, Max: settingsGapSizeMax, Number: settings.GapSize, Unit: localize.Text("px")},
		hiddenUnless(settingsBoolToggle(settings, settingsIDSkipGapTopEdge, "Remove top gap when snapping to top edge", editable), settings.GapSize > 0),
	}
}

// settingsMaximizeControls are the double-click and repeated-maximize settings.
func settingsMaximizeControls(settings SettingsSnapshot, env settingsWindowEnv) []settingsControl {
	editable := env.HasConfig
	return []settingsControl{
		settingsSection("behavior.maximize", "Maximize Settings", "arrow.up.left.and.arrow.down.right"),
		settingsToggle(settingsIDDoubleClickTitleBar, "Double-click window title bar to maximize/restore", settings.DoubleClickTitleBar != "", editable),
		settingsBoolToggle(settings, settingsIDRepeatedMaximizeRestoresPrevious, "Repeated maximize restores the previous size and position", editable),
		withNote(settingsBoolToggle(settings, settingsIDGreenButtonOverride, "Green stoplight button maximizes instead of Full Screen", editable), "Hold any modifier key or use the window menu for default macOS behavior"),
	}
}

// settingsAcrossDisplaysControls are the settings for moving windows between
// displays.
func settingsAcrossDisplaysControls(settings SettingsSnapshot, env settingsWindowEnv) []settingsControl {
	editable := env.HasConfig
	return []settingsControl{
		settingsSection("behavior.acrossDisplays", "Across Display Settings", "display.2"),
		// Upstream 2.0.5 (1e13c27, 5729395) shows cursor screen detection here, always.
		withNote(settingsBoolToggle(settings, settingsIDUseCursorScreenDetection, "Move window to display where cursor is", editable), "Commands use the display containing the cursor instead of the window."),
		settingsBoolToggle(settings, settingsIDMoveCursorAcrossDisplays, "Move cursor along with window across displays", editable),
		settingsBoolToggle(settings, settingsIDAutoMaximize, "Preserve maximize state when moving across displays", editable),
		withNote(settingsBoolToggle(settings, settingsIDCenterAcrossDisplays, "Center windows when moving across displays", editable), "When off, window-to-screen edges are preserved where applicable."),
	}
}

// settingsStackedControls are the stacked-window settings, the window list
// shortcut and the cycle shortcuts for stacked windows.
func settingsStackedControls(settings SettingsSnapshot, env settingsWindowEnv) []settingsControl {
	editable := env.HasConfig
	return []settingsControl{
		settingsSection("behavior.stacked", "Stacked Windows", "square.on.square"),
		withNote(settingsBoolToggle(settings, settingsIDCyclingOverlapOffset, "Offset window position on overlap", editable), "This leaves a little space showing the window below and is best with gaps between windows"),
		withNote(settingsBoolToggle(settings, settingsIDStackSameSizeOnly, "Only stack windows of the same size", editable), "For the window list and the cycle shortcuts. When off, windows stacked at the same top-left position count whatever their size"),
		withNote(settingsBoolToggle(settings, settingsIDStackBadge, "Show stacked window list on hover", editable), "Hover cursor near the top left corner of a window to show the list"),
		settingsAppShortcutRow(settings, settingsAppShortcutToggleStackBadge, "Toggle window list", editable),
		settingsShortcutRow(settings, "cycle-stacked-windows", localize.Text("Cycle stacked windows"), editable),
		withNote(settingsShortcutRow(settings, "cycle-stacked-windows-backward", localize.Text("Cycle stacked windows backward"), editable), "Bring forward the windows snapped to the same area as the focused window, one at a time"),
	}
}

// settingsSplitRatioControls are the horizontal and vertical side split ratios.
func settingsSplitRatioControls(settings SettingsSnapshot, env settingsWindowEnv) []settingsControl {
	return []settingsControl{
		settingsSection("behavior.splitRatio", "Side Split Ratio", "rectangle.split.2x1"),
		settingsSplitRatioControl(settingsIDHorizontalSplitRatio, "Horizontal (L/R, %)", settings.HorizontalSplitRatio, env.HasConfig),
		settingsSplitRatioControl(settingsIDVerticalSplitRatio, "Vertical (T/B, %)", settings.VerticalSplitRatio, env.HasConfig),
	}
}

// settingsSplitRatioControl is one split ratio, a percentage in the range
// settingsSplitRatioMin to settingsSplitRatioMax.
func settingsSplitRatioControl(id, title string, value float64, editable bool) settingsControl {
	return settingsControl{ID: id, Kind: settingsControlNumber, Title: localize.Text(title), Enabled: editable, Min: settingsSplitRatioMin, Max: settingsSplitRatioMax, Number: value, Unit: "%"}
}

// settingsTodoModeControls are the Todo Mode toggle and, while Todo is on, its
// width, unit, side and shortcuts.
func settingsTodoModeControls(settings SettingsSnapshot, env settingsWindowEnv) []settingsControl {
	editable := env.HasConfig
	todoWidth := settingsControl{ID: settingsIDTodoSidebarWidth, Kind: settingsControlNumber, Title: localize.Text("Todo app width"), Enabled: editable, Min: 0, Max: settingsTodoWidthMax, Number: settings.TodoSidebarWidth}
	todoUnit := settingsControl{
		ID: settingsIDTodoSidebarWidthUnit, Kind: settingsControlPopup, Title: localize.Text("Todo width unit"), Enabled: editable,
		Options:  []settingsOption{{Value: strconv.Itoa(int(todoWidthPixels)), Title: localize.Text("px")}, {Value: strconv.Itoa(int(todoWidthPercent)), Title: localize.Text("%")}},
		Selected: strconv.Itoa(int(settings.TodoSidebarWidthUnit)),
	}
	todoSide := settingsControl{
		ID: settingsIDTodoSidebarSide, Kind: settingsControlPopup, Title: localize.Text("Todo side"), Enabled: editable,
		Options:  []settingsOption{{Value: strconv.Itoa(int(todoSideLeft)), Title: localize.Text("Todo Side Left")}, {Value: strconv.Itoa(int(todoSideRight)), Title: localize.Text("Todo Side Right")}},
		Selected: strconv.Itoa(int(settings.TodoSidebarSide)),
	}
	return []settingsControl{
		settingsSection("behavior.todo", "Todo Mode", "list.bullet.rectangle.portrait"),
		settingsBoolToggle(settings, settingsIDTodo, "Show Todo Mode in menu", editable),
		hiddenUnless(todoWidth, settings.Todo),
		hiddenUnless(todoUnit, settings.Todo),
		hiddenUnless(todoSide, settings.Todo),
		hiddenUnless(settingsAppShortcutRow(settings, settingsAppShortcutToggleTodo, "Toggle Todo", editable), settings.Todo),
		hiddenUnless(settingsAppShortcutRow(settings, settingsAppShortcutReflowTodo, "Reflow Todo", editable), settings.Todo),
	}
}

// settingsStageManagerControls is the recent apps area size.
func settingsStageManagerControls(settings SettingsSnapshot, env settingsWindowEnv) []settingsControl {
	return []settingsControl{
		settingsSection("behavior.stage", "Stage Manager", "squares.leading.rectangle"),
		withNote(settingsControl{ID: settingsIDStageSize, Kind: settingsControlSlider, Title: localize.Text("Recent apps area"), Enabled: env.HasConfig, Min: 0, Max: settingsStageSizeMax, Number: settings.StageSize, Unit: localize.Text("px")}, "If the area is too small, recent apps will be hidden"),
	}
}

// settingsExtrasControls are the remaining toggles. The multiple-displays toggle
// appears only when displays do not have separate Spaces.
func settingsExtrasControls(settings SettingsSnapshot, env settingsWindowEnv) []settingsControl {
	editable := env.HasConfig
	return []settingsControl{
		settingsSection("behavior.extras", "Extras", "ellipsis.viewfinder"),
		settingsBoolToggle(settings, settingsIDExperimentalWindowAnimations, "Animate windows", editable),
		settingsBoolToggle(settings, settingsIDHalvesPreserveOtherAxisSize, "Preserve side axis size for half actions, similar to Windows", editable),
		settingsBoolToggle(settings, settingsIDShowMinimumWindowSizeWarning, "Show warning when windows cannot be resized small enough", editable),
		// Upstream's title marks Extra in Markdown italics; the window shows plain text.
		{ID: settingsIDShowAdditionalSizesInMenu, Kind: settingsControlToggle, Title: strings.ReplaceAll(localize.Text("Show *Extra* shortcuts in menu"), "*", ""), Enabled: editable, On: settings.ShowAdditionalSizesInMenu},
		withNote(settingsBoolToggle(settings, settingsIDMouseButtonShortcutsUseWindowUnderCursor, "Mouse button shortcuts act on the window under the pointer", editable), "Keyboard shortcuts always act on the focused window"),
		// Upstream shows this toggle only when displays share one Space.
		hiddenUnless(withNote(settingsBoolToggle(settings, settingsIDCombinedDisplayMode, "Treat multiple displays as one", editable), "When using multiple displays, treats them as a single display. Requires System Settings > Desktop & Dock > Displays have separate Spaces to be OFF."), !env.SeparateSpaces),
	}
}

// settingsAppControls mirrors upstream's AppSettingsView. Upstream's update
// controls have no counterpart, so the version is shown on its own line.
func settingsAppControls(settings SettingsSnapshot, env settingsWindowEnv) []settingsControl {
	editable := env.HasConfig
	launch := settingsToggle(settingsIDLaunchOnLogin, "Launch on login", env.LaunchAtLogin, editable && env.LoginItemAvailable)
	if env.HasConfig && !env.LoginItemAvailable {
		launch.Note = localize.Text("Unavailable: the home directory is unknown.")
	}
	hide := settingsBoolToggle(settings, settingsIDHideMenubarIcon, "Hide menu bar icon", editable)
	if settings.HideMenubarIcon {
		hide.Note = strings.Replace(localize.Text("When the menu bar icon is hidden, relaunch Rectangle from Finder to open"), "Rectangle", "gowindowmanager", 1)
	}
	version := env.Version
	if version == "" {
		version = "dev"
	}
	importButton := settingsControl{
		ID: settingsIDImportRectangleConfig, Kind: settingsControlButton, Title: localize.Text("Import"), Symbol: "square.and.arrow.down", Enabled: editable, Panel: settingsPanelOpen, Dir: env.ConfigDir,
		Confirm: &settingsConfirm{
			Message: localize.Text("Import"),
			Info:    localize.Text("Importing a Rectangle configuration replaces every setting in the configuration file."),
			OK:      localize.Text("Import"),
			Cancel:  localize.Text("Cancel"),
		},
	}
	// Export reads only the settings in use, so it works without a --config file.
	// Both panels start next to the --config file.
	exportButton := settingsControl{ID: settingsIDExportRectangleConfig, Kind: settingsControlButton, Title: localize.Text("Export"), Symbol: "square.and.arrow.up", Enabled: true, Panel: settingsPanelSave, FileName: "RectangleConfig.json", Dir: env.ConfigDir}
	return []settingsControl{
		launch,
		hide,
		settingsSection("appSettings.version", "", ""),
		{ID: settingsIDVersion, Kind: settingsControlLabel, Title: "gowindowmanager", Text: "v" + strings.TrimPrefix(version, "v"), Enabled: true},
		settingsSection("appSettings.shortcuts", "", ""),
		settingsBoolToggle(settings, settingsIDAllowAnyShortcut, "Remove keyboard shortcut restrictions", editable),
		settingsSection("appSettings.config", "", ""),
		importButton,
		exportButton,
		settingsPresetControl(settings, editable),
		{
			ID: settingsIDRestoreDefaults, Kind: settingsControlButton, Title: localize.Text("Restore Default Shortcuts & Snap Areas"), Enabled: editable,
			Confirm: &settingsConfirm{
				Message: localize.Text("Default Shortcuts"),
				Info:    localize.Text("Every shortcut is replaced by the defaults of the selected set, and the snap areas by their defaults."),
				OK:      localize.Text("Restore"),
				Cancel:  localize.Text("Cancel"),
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
		ID: settingsIDShortcutPreset, Kind: settingsControlPopup, Title: localize.Text("Default Shortcuts"),
		Enabled: editable, Note: localize.Text("Choosing a set replaces the shortcut list with its defaults."),
	}
	selected := settings.ShortcutPreset
	if selected == "" {
		selected = shortcutPresetGo
	}
	if !welcomeShortcutsAreDefaults(settings) {
		selected = settingsPresetCustom
		options = append(options, settingsOption{Value: settingsPresetCustom, Title: localize.Text("Custom"), Disabled: true})
		control.Confirm = &settingsConfirm{
			Message: localize.Text("Default Shortcuts"),
			Info:    localize.Text("Your customized shortcuts will be replaced by the defaults of the chosen set."),
			OK:      localize.Text("Replace"),
			Cancel:  localize.Text("Cancel"),
		}
	}
	control.Selected = selected
	control.Options = options
	return control
}
