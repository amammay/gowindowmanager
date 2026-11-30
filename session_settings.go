package main

// actionSessionConfiguration is the behavior projection of SettingsSnapshot that
// the placement and repeat engine reads. It is split into feature-area groups
// that are each embedded anonymously, so call sites read a field as a promoted
// selector (s.specifiedWidth) regardless of its group. The groups hold data only;
// each is built by its own *ConfigFromSettings function below.
type actionSessionConfiguration struct {
	sizeConfig
	splitConfig
	stackingConfig
	cycleConfig
	displayConfig
	gapConfig
	todoConfig
	animationConfig
	exclusionConfig
}

// sizeConfig holds window sizing: fixed and almost-maximize sizes, size steps and
// offsets, minimum window sizes, and the maximize, resize-curtain and constrained
// realignment rules.
type sizeConfig struct {
	specifiedWidth, specifiedHeight           float64
	almostMaximizeWidth, almostMaximizeHeight float64
	sizeOffset, widthStepSize                 float64
	minimumWindowWidth, minimumWindowHeight   float64
	// Distinguishes an explicit zero minimum from an unconfigured session's 0.25 defaults.
	minimumWindowConfigured bool
	// showSizeWarning enables the minimum window size notice.
	showSizeWarning bool
	// disableResizeCurtain is the inverse of the curtainChangeSize setting, so a
	// session built without settings keeps the edge curtain enabled.
	disableResizeCurtain bool
	// disableAutoMaximize is the inverse of the autoMaximize setting, so a
	// session built without settings keeps auto-maximize enabled.
	disableAutoMaximize           bool
	smallerShrinksMaximizedHeight bool
	// moveFixedSizeToEdge selects how a constrained resizing write is realigned
	// inside its zone; see realignConstrained. The zero value is the default.
	moveFixedSizeToEdge edgeAlignment
}

// splitConfig holds the split ratios used by the half and split placements.
type splitConfig struct {
	// Fractions drive placement; invalid fractions, including zero, select one half.
	horizontalSplit, verticalSplit float64
	// horizontalSplitPercent and verticalSplitPercent are the configured split
	// ratios in percent, which the learned ratios are compared against.
	horizontalSplitPercent, verticalSplitPercent float64
}

// stackingConfig holds tiling, stacking, cascading and overlap-offset behavior.
type stackingConfig struct {
	// tileRowsMaxWindows and tileColumnsMaxWindows limit the windows per group
	// for tile-rows and tile-columns, from tileRowsMaxWindows and
	// tileColumnsMaxWindows. A session built without settings uses 1.
	tileRowsMaxWindows, tileColumnsMaxWindows int
	// cascadeDelta is the cascade-active-app offset in points, already mapped
	// from cascadeAllDeltaSize (0 selects 30).
	cascadeDelta float64
	// stackOffsetSize and stackMaxCascade are the cyclingOverlapOffsetSize and
	// cyclingOverlapMaxCascade settings, which the stack planner clamps.
	stackOffsetSize float64
	stackMaxCascade int
	// stackSameSizeOnly is the stackSameSizeOnly setting: stacks hold only
	// windows of the focused window's size.
	stackSameSizeOnly bool
	// cyclingOverlapOffset is the setting that offsets a placement landing exactly
	// on another window (overlap_offset.go). overlapNative lists the on-screen
	// windows it avoids and reads the focused window's identifier; it is nil for
	// sessions without a window list, which keeps the offset off there.
	cyclingOverlapOffset bool
}

// cycleConfig holds repeated-action cycling and directional move behavior.
type cycleConfig struct {
	// repeatedMaximizeRestoresPrevious and subsequentExecutionMode govern what a
	// repeated action does on its next execution.
	repeatedMaximizeRestoresPrevious bool
	subsequentExecutionMode          SubsequentExecutionMode
	selectedCycleSizes               int
	// centerHalfCycles makes a repeated center-half cycle 1/2, 2/3, 1/3 of the
	// visible frame. It defaults to false.
	centerHalfCycles bool
	// resizeOnDirectionalMove makes move-* also resize along the move axis,
	// cycling 1/2, 2/3, 1/3 on repeats. It defaults to false.
	resizeOnDirectionalMove bool
	// uncenteredDirectionalMove is the inverse of the centeredDirectionalMove
	// setting, so a session built without settings keeps centering move-*.
	uncenteredDirectionalMove bool
	// verticalSixthsCycleTwelfths is the hidden verticalSixthsCycleTwelfths
	// flag: a repeated vertical sixth cycles through the whole sixth and its two
	// halves instead of first and last walking across the screen.
	verticalSixthsCycleTwelfths bool
	// halvesPreserveOtherAxisSize makes the half actions keep a tiled window's
	// other-axis extent; it defaults to false.
	halvesPreserveOtherAxisSize bool
	// cornerCycleExpansionAxis selects which dimension a repeated corner action
	// cycles in the resizing repeat modes: 0 = width (default), 1 = height.
	cornerCycleExpansionAxis int
	// cooperativeCornerResize makes repeated cycles continue from the window's
	// current frame and makes split placements use the ratios learned per
	// display (active_side_split.go); it defaults to false.
	cooperativeCornerResize bool
}

// displayConfig holds multi-display placement and the cursor-warp behavior.
type displayConfig struct {
	// screensOrderedByX is the display ordering used when cycling across screens.
	screensOrderedByX int
	// thirdsAndFourthsAcrossDisplays lets thirds and fourths cycle across displays.
	thirdsAndFourthsAcrossDisplays bool
	// traverseSingleScreen makes a lone display its own adjacent display for
	// the across-monitor and cycle-monitor repeat modes; it defaults to false.
	traverseSingleScreen bool
	// attemptMatchOnNextPrevDisplay makes display-transfer actions replay the
	// last eligible layout action on the destination display; it defaults to false.
	attemptMatchOnNextPrevDisplay bool
	// centerAcrossDisplays makes display-transfer actions center the window on
	// the destination, or relative-match or maximize it, instead of the
	// edge-preserving transfer; it defaults to false.
	centerAcrossDisplays bool
	// useCursorScreenDetection makes placements treat the display under the
	// mouse cursor as the window's current display when the cursor lies on one
	// of several displays; it defaults to false.
	useCursorScreenDetection bool
	// moveCursor warps the cursor to the center of the new frame after a
	// successful keyboard-shortcut action; it defaults to false.
	moveCursor bool
	// moveCursorAcrossDisplays warps the cursor after any successful action that
	// leaves the window on a different display; it defaults to false.
	moveCursorAcrossDisplays bool
}

// gapConfig holds the window gap and screen-edge gap behavior.
type gapConfig struct {
	// edgeGaps are applied before placement and replaced on settings reload.
	edgeGaps screenEdgeGaps
	// gapSize is the window gap in points applied to gap-eligible placements
	// (see gapTarget); zero or negative disables gaps. Settings reloads replace
	// it through UpdateSettings.
	gapSize        float64
	skipGapTopEdge bool
	// disableGapsOnMaximize and disableGapsOnMaximizeHeight are the inverses of
	// the applyGapsToMaximize and applyGapsToMaximizeHeight settings, so a
	// session built without settings keeps gaps on maximize and maximize-height.
	disableGapsOnMaximize       bool
	disableGapsOnMaximizeHeight bool
}

// todoConfig holds the Todo sidebar configuration. The effective, user-toggleable
// mode is runtime state (todoModeOn) and is not stored here.
type todoConfig struct {
	// todoEnabled enables the Todo behavior; the effective mode toggle is runtime
	// state and the sidebar is reserved only when both values are on.
	todoEnabled bool
	// todoFileMode is the settings-file baseline; todoModeOn is the effective,
	// user-toggleable value and therefore belongs to runtime state.
	todoFileMode bool
	// todoApplication is the bundle identifier of the Todo application, and
	// todoSidebarWidth, todoWidthUnit and todoSidebarSide describe its sidebar.
	todoApplication  string
	todoSidebarWidth float64
	todoWidthUnit    todoWidthUnit
	todoSidebarSide  todoSide
}

// animationConfig holds the experimental window animation settings.
type animationConfig struct {
	// experimentalWindowAnimations is the setting of that name, and
	// directAnimationNativeResizeApps lists the applications that resize themselves.
	experimentalWindowAnimations    bool
	directAnimationNativeResizeApps []string
}

// exclusionConfig holds the applications and keyboard shortcuts the engine leaves
// alone.
type exclusionConfig struct {
	// disabledApps lists the applications that window actions skip.
	disabledApps []string
	// ignoreShortcutsInMissionControl makes PerformShortcut skip a keyboard
	// shortcut while missionControlActive reports true. The setting defaults to
	// true; a session built without settings leaves it false.
	ignoreShortcutsInMissionControl bool
}

// newActionSession projects the validated shared settings snapshot into the
// placement and repeat engine used by the listener and one-shot commands.
func newActionSession(settings SettingsSnapshot) *actionSession {
	// The native window writes read the enhancedUI mode from the process, not from
	// the session, so the session publishes its mode here, for the listener and the
	// one-shot commands alike.
	setEnhancedUIMode(settings.EnhancedUI)
	session := &actionSession{actionSessionConfiguration: actionSessionConfigurationFromSettings(settings)}
	session.todoModeOn = settings.TodoMode
	return session
}

// actionSessionConfigurationFromSettings builds every feature group from the
// settings snapshot. Each group is produced by its own function below.
func actionSessionConfigurationFromSettings(settings SettingsSnapshot) actionSessionConfiguration {
	return actionSessionConfiguration{
		sizeConfig:      sizeConfigFromSettings(settings),
		splitConfig:     splitConfigFromSettings(settings),
		stackingConfig:  stackingConfigFromSettings(settings),
		cycleConfig:     cycleConfigFromSettings(settings),
		displayConfig:   displayConfigFromSettings(settings),
		gapConfig:       gapConfigFromSettings(settings),
		todoConfig:      todoConfigFromSettings(settings),
		animationConfig: animationConfigFromSettings(settings),
		exclusionConfig: exclusionConfigFromSettings(settings),
	}
}

func sizeConfigFromSettings(settings SettingsSnapshot) sizeConfig {
	return sizeConfig{
		specifiedWidth:                settings.SpecifiedWidth,
		specifiedHeight:               settings.SpecifiedHeight,
		almostMaximizeWidth:           settings.AlmostMaximizeWidth,
		almostMaximizeHeight:          settings.AlmostMaximizeHeight,
		sizeOffset:                    settings.SizeOffset,
		widthStepSize:                 settings.WidthStepSize,
		minimumWindowWidth:            settings.MinimumWindowWidth,
		minimumWindowHeight:           settings.MinimumWindowHeight,
		minimumWindowConfigured:       true,
		showSizeWarning:               settings.ShowMinimumWindowSizeWarning,
		disableResizeCurtain:          !settings.CurtainChangeSize,
		disableAutoMaximize:           !settings.AutoMaximize,
		smallerShrinksMaximizedHeight: settings.SmallerShrinksMaximizedHeight,
		moveFixedSizeToEdge:           edgeAlignmentFromSetting(settings.MoveFixedSizeToEdge),
	}
}

func splitConfigFromSettings(settings SettingsSnapshot) splitConfig {
	return splitConfig{
		horizontalSplit:        splitFractionFromPercent(settings.HorizontalSplitRatio),
		verticalSplit:          splitFractionFromPercent(settings.VerticalSplitRatio),
		horizontalSplitPercent: settings.HorizontalSplitRatio,
		verticalSplitPercent:   settings.VerticalSplitRatio,
	}
}

func stackingConfigFromSettings(settings SettingsSnapshot) stackingConfig {
	return stackingConfig{
		tileRowsMaxWindows:    settings.TileRowsMaxWindows,
		tileColumnsMaxWindows: settings.TileColumnsMaxWindows,
		cascadeDelta:          cascadeDelta(settings.CascadeAllDeltaSize),
		stackOffsetSize:       settings.CyclingOverlapOffsetSize,
		stackMaxCascade:       settings.CyclingOverlapMaxCascade,
		stackSameSizeOnly:     settings.StackSameSizeOnly,
		cyclingOverlapOffset:  settings.CyclingOverlapOffset,
	}
}

func cycleConfigFromSettings(settings SettingsSnapshot) cycleConfig {
	return cycleConfig{
		repeatedMaximizeRestoresPrevious: settings.RepeatedMaximizeRestoresPrevious,
		subsequentExecutionMode:          settings.SubsequentExecutionMode,
		selectedCycleSizes:               settings.SelectedCycleSizes,
		centerHalfCycles:                 settings.CenterHalfCycles,
		resizeOnDirectionalMove:          settings.ResizeOnDirectionalMove,
		uncenteredDirectionalMove:        !settings.CenteredDirectionalMove,
		verticalSixthsCycleTwelfths:      settings.VerticalSixthsCycleTwelfths,
		halvesPreserveOtherAxisSize:      settings.HalvesPreserveOtherAxisSize,
		cornerCycleExpansionAxis:         settings.CornerCycleExpansionAxis,
		cooperativeCornerResize:          settings.CooperativeCornerResize,
	}
}

func displayConfigFromSettings(settings SettingsSnapshot) displayConfig {
	return displayConfig{
		screensOrderedByX:              settings.ScreensOrderedByX,
		thirdsAndFourthsAcrossDisplays: settings.ThirdsAndFourthsAcrossDisplays,
		traverseSingleScreen:           settings.TraverseSingleScreen,
		attemptMatchOnNextPrevDisplay:  settings.AttemptMatchOnNextPrevDisplay,
		centerAcrossDisplays:           settings.CenterAcrossDisplays,
		useCursorScreenDetection:       settings.UseCursorScreenDetection,
		moveCursor:                     settings.MoveCursor,
		moveCursorAcrossDisplays:       settings.MoveCursorAcrossDisplays,
	}
}

func gapConfigFromSettings(settings SettingsSnapshot) gapConfig {
	return gapConfig{
		edgeGaps:                    screenEdgeGapsFromSettings(settings),
		gapSize:                     settings.GapSize,
		skipGapTopEdge:              settings.SkipGapTopEdge,
		disableGapsOnMaximize:       !settings.ApplyGapsToMaximize,
		disableGapsOnMaximizeHeight: !settings.ApplyGapsToMaximizeHeight,
	}
}

func todoConfigFromSettings(settings SettingsSnapshot) todoConfig {
	return todoConfig{
		todoEnabled:      settings.Todo,
		todoFileMode:     settings.TodoMode,
		todoApplication:  settings.TodoApplication,
		todoSidebarWidth: settings.TodoSidebarWidth,
		todoWidthUnit:    settings.TodoSidebarWidthUnit,
		todoSidebarSide:  settings.TodoSidebarSide,
	}
}

func animationConfigFromSettings(settings SettingsSnapshot) animationConfig {
	return animationConfig{
		experimentalWindowAnimations:    settings.ExperimentalWindowAnimations,
		directAnimationNativeResizeApps: settings.DirectAnimationNativeResizeApps,
	}
}

func exclusionConfigFromSettings(settings SettingsSnapshot) exclusionConfig {
	return exclusionConfig{
		disabledApps:                    append([]string{}, settings.DisabledApps...),
		ignoreShortcutsInMissionControl: settings.IgnoreShortcutsInMissionControl,
	}
}

// UpdateSettings replaces the session's behavior settings while keeping its
// focused-window handles and successful placement history intact. A stacked-window
// walk is dropped, since the settings it was planned with may have changed. The
// remembered Todo window is kept too, unless the Todo application itself changed.
func (s *actionSession) UpdateSettings(settings SettingsSnapshot) {
	updated := actionSessionConfigurationFromSettings(settings)
	previousTodoApplication := s.todoApplication
	effectiveTodoMode := reloadedTodoMode(s.todoModeOn, s.todoFileMode, settings.TodoMode)
	s.actionSessionConfiguration = updated
	s.todoModeOn = effectiveTodoMode
	setEnhancedUIMode(settings.EnhancedUI)
	// The cached Todo window belongs to its configured application identity.
	s.todoWindowKnown = s.todoWindowKnown && previousTodoApplication == s.todoApplication
	// These in-flight operations were planned against the prior configuration.
	s.stackSession = nil
	s.stackSessionSameSizeOnly = false
	s.cursorIndex, s.cursorResolved = 0, false
	s.forcedDisplay, s.forcedDisplaySet = 0, false
}
