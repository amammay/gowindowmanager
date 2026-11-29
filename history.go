package main

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

const maxTrackedWindows = 128

type historyWindow interface {
	Frame() Rect
	Apply(Rect) error
	Same(historyWindow) bool
	Close()
}

type historyState struct {
	window               historyWindow
	restoreFrame         Rect
	lastFrame            Rect
	lastAction           string
	lastShortcutGroup    string
	lastShortcutAction   string
	preMaxFrame          Rect
	preMaxValid          bool
	halfCycleIndex       int
	moveCycleIndex       int
	centerHalfCycleIndex int
	cornerCycleIndex     int
	cycleSizes           int
	cornerSubPosition    int
	cornerSubValid       bool
	lastSubPosition      string
	// constrainedFrame is the frame our last failed, app-constrained write left
	// this window at; constrainedValid is false when no such write is pending.
	constrainedFrame Rect
	constrainedValid bool
	// actionCount is how many times lastAction has run in a row on this window,
	// as upstream's RectangleAction.count, which cooperative cleanup reads.
	actionCount int
	// cursorScreenFrame and cursorCommand are upstream 2.0.5 CursorScreenHistory for
	// this window: the frame of the display under the cursor and the command pressed
	// when cursor screen detection last chose the window's display. cursorScreenSet
	// is false until the first such press.
	cursorScreenFrame Rect
	cursorCommand     string
	cursorScreenSet   bool
}

// actionSession owns retained window identities and all history for one listener run.
// Configuration can be replaced without rebuilding its collaborators or runtime state.
type actionSession struct {
	actionSessionConfiguration
	actionSessionDependencies
	actionSessionRuntime
}

type actionSessionConfiguration struct {
	// Values are projected from SettingsSnapshot. Inverted booleans preserve the
	// original zero-value policies for sessions created without settings.
	repeatedMaximizeRestoresPrevious          bool
	subsequentExecutionMode                   SubsequentExecutionMode
	specifiedWidth, specifiedHeight           float64
	almostMaximizeWidth, almostMaximizeHeight float64
	sizeOffset, widthStepSize                 float64
	minimumWindowWidth, minimumWindowHeight   float64
	// Distinguishes an explicit zero minimum from an unconfigured session's 0.25 defaults.
	minimumWindowConfigured bool
	// disableResizeCurtain is the inverse of the curtainChangeSize setting, so a
	// session built without settings keeps the edge curtain enabled.
	disableResizeCurtain          bool
	smallerShrinksMaximizedHeight bool
	// uncenteredDirectionalMove is the inverse of the centeredDirectionalMove
	// setting, so a session built without settings keeps centering move-*.
	uncenteredDirectionalMove bool
	// resizeOnDirectionalMove makes move-* also resize along the move axis,
	// cycling 1/2, 2/3, 1/3 on repeats. It defaults to false.
	resizeOnDirectionalMove bool
	// centerHalfCycles makes a repeated center-half cycle 1/2, 2/3, 1/3 of the
	// visible frame. It defaults to false.
	centerHalfCycles               bool
	selectedCycleSizes             int
	thirdsAndFourthsAcrossDisplays bool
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
	// disableAutoMaximize is the inverse of the autoMaximize setting, so a
	// session built without settings keeps auto-maximize enabled.
	disableAutoMaximize bool
	screensOrderedByX   int
	// moveFixedSizeToEdge selects how a constrained resizing write is realigned
	// inside its zone; see realignConstrained. The zero value is the default.
	moveFixedSizeToEdge edgeAlignment
	disabledApps        []string
	// cascadeDelta is the cascade-active-app offset in points, already mapped
	// from cascadeAllDeltaSize (0 selects 30).
	cascadeDelta float64
	// Fractions drive placement; invalid fractions, including zero, select one half.
	horizontalSplit, verticalSplit float64
	// horizontalSplitPercent and verticalSplitPercent are the configured split
	// ratios in percent, which the learned ratios are compared against.
	horizontalSplitPercent, verticalSplitPercent float64
	// cooperativeCornerResize makes repeated cycles continue from the window's
	// current frame and makes split placements use the ratios learned per
	// display (active_side_split.go); it defaults to false.
	cooperativeCornerResize bool
	// edgeGaps are applied before placement and replaced on settings reload.
	edgeGaps screenEdgeGaps
	// tileRowsMaxWindows and tileColumnsMaxWindows limit the windows per group
	// for tile-rows and tile-columns, from tileRowsMaxWindows and
	// tileColumnsMaxWindows. A session built without settings uses 1.
	tileRowsMaxWindows, tileColumnsMaxWindows int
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
	// ignoreShortcutsInMissionControl makes PerformShortcut skip a keyboard
	// shortcut while missionControlActive reports true. The setting defaults to
	// true; a session built without settings leaves it false.
	ignoreShortcutsInMissionControl bool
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
	// showSizeWarning enables the minimum window size notice.
	showSizeWarning bool
	// experimentalWindowAnimations is the setting of that name, and
	// directAnimationNativeResizeApps lists the applications that resize themselves.
	experimentalWindowAnimations    bool
	directAnimationNativeResizeApps []string
}

// actionSessionDependencies holds injected collaborators, which survive reloads.
type actionSessionDependencies struct {
	reportPlacement func(*placementOutcome, error)
	frontmostBundle func() (string, bool)
	open            func() (historyWindow, error)
	displays        func() ([]Display, int, error)
	// cooperativeWindows is available only in listener sessions.
	cooperativeWindows   coopWindowSource
	activeAppArrangement func(string, []string, float64, screenEdgeGaps) error
	// cursorLocation uses display-frame coordinates. Nil disables cursor selection.
	cursorLocation func() (float64, float64, bool)
	// Nil cursor, Mission Control and log sinks disable their respective effects.
	warpCursor           func(x, y float64) bool
	missionControlActive func() bool
	logf                 func(format string, args ...any)
	// Nil window sources disable their respective stack, overlap and Todo features.
	stackNative   stackCycleNative
	overlapNative overlapWindowNative
	todoNative    todoNative
	// sizeWarning is nil for one-shot commands and sessions without a native panel.
	sizeWarning sizeWarningNative
	// animationAccessibility reports Reduce Motion, VoiceOver or Switch Control.
	// Nil reports none, so animation remains eligible.
	animationAccessibility func() bool
	// Nil means displays share Spaces.
	separateSpaces func() bool
}

// actionSessionRuntime holds history and operations that outlive a single action.
type actionSessionRuntime struct {
	states []*historyState
	// Learned split fractions intentionally survive settings reloads.
	sideRatios *activeSideSplitRatios
	// Bounds equality validates reused display indices. No window handles are kept.
	gridStates map[int]gridState
	// cursorIndex is meaningful only while cursorResolved is true.
	cursorIndex    int
	cursorResolved bool
	// A settings reload drops the planned stack walk.
	stackSession             *stackCycleSession
	stackSessionSameSizeOnly bool
	// The cached Todo window is retained only while its application identity holds.
	todoWindowID    stackWindowID
	todoWindowKnown bool
	// forcedDisplay overrides cursor and window display selection during performSnap.
	forcedDisplay    int
	forcedDisplaySet bool
	// The animator survives reloads; nil keeps placements immediate.
	animator *windowAnimator
	// Effective Todo mode can differ from the settings-file baseline above.
	todoModeOn bool
	// Invalidates a pending notice when a newer action starts.
	sizeWarningGeneration uint64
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

func actionSessionConfigurationFromSettings(settings SettingsSnapshot) actionSessionConfiguration {
	return actionSessionConfiguration{
		repeatedMaximizeRestoresPrevious: settings.RepeatedMaximizeRestoresPrevious,
		subsequentExecutionMode:          settings.SubsequentExecutionMode,
		specifiedWidth:                   settings.SpecifiedWidth, specifiedHeight: settings.SpecifiedHeight,
		almostMaximizeWidth: settings.AlmostMaximizeWidth, almostMaximizeHeight: settings.AlmostMaximizeHeight,
		sizeOffset: settings.SizeOffset, widthStepSize: settings.WidthStepSize,
		minimumWindowWidth: settings.MinimumWindowWidth, minimumWindowHeight: settings.MinimumWindowHeight,
		minimumWindowConfigured: true, disableResizeCurtain: !settings.CurtainChangeSize,
		smallerShrinksMaximizedHeight:   settings.SmallerShrinksMaximizedHeight,
		uncenteredDirectionalMove:       !settings.CenteredDirectionalMove,
		resizeOnDirectionalMove:         settings.ResizeOnDirectionalMove,
		centerHalfCycles:                settings.CenterHalfCycles,
		selectedCycleSizes:              settings.SelectedCycleSizes,
		thirdsAndFourthsAcrossDisplays:  settings.ThirdsAndFourthsAcrossDisplays,
		verticalSixthsCycleTwelfths:     settings.VerticalSixthsCycleTwelfths,
		halvesPreserveOtherAxisSize:     settings.HalvesPreserveOtherAxisSize,
		cornerCycleExpansionAxis:        settings.CornerCycleExpansionAxis,
		traverseSingleScreen:            settings.TraverseSingleScreen,
		attemptMatchOnNextPrevDisplay:   settings.AttemptMatchOnNextPrevDisplay,
		centerAcrossDisplays:            settings.CenterAcrossDisplays,
		disableAutoMaximize:             !settings.AutoMaximize,
		disabledApps:                    append([]string{}, settings.DisabledApps...),
		cascadeDelta:                    cascadeDelta(settings.CascadeAllDeltaSize),
		tileRowsMaxWindows:              settings.TileRowsMaxWindows,
		tileColumnsMaxWindows:           settings.TileColumnsMaxWindows,
		horizontalSplit:                 splitFractionFromPercent(settings.HorizontalSplitRatio),
		verticalSplit:                   splitFractionFromPercent(settings.VerticalSplitRatio),
		horizontalSplitPercent:          settings.HorizontalSplitRatio,
		verticalSplitPercent:            settings.VerticalSplitRatio,
		cooperativeCornerResize:         settings.CooperativeCornerResize,
		experimentalWindowAnimations:    settings.ExperimentalWindowAnimations,
		directAnimationNativeResizeApps: settings.DirectAnimationNativeResizeApps,
		edgeGaps:                        screenEdgeGapsFromSettings(settings),
		gapSize:                         settings.GapSize,
		skipGapTopEdge:                  settings.SkipGapTopEdge,
		disableGapsOnMaximize:           !settings.ApplyGapsToMaximize,
		disableGapsOnMaximizeHeight:     !settings.ApplyGapsToMaximizeHeight,
		screensOrderedByX:               settings.ScreensOrderedByX,
		moveFixedSizeToEdge:             edgeAlignmentFromSetting(settings.MoveFixedSizeToEdge),
		useCursorScreenDetection:        settings.UseCursorScreenDetection,
		moveCursor:                      settings.MoveCursor,
		moveCursorAcrossDisplays:        settings.MoveCursorAcrossDisplays,
		ignoreShortcutsInMissionControl: settings.IgnoreShortcutsInMissionControl,
		stackOffsetSize:                 settings.CyclingOverlapOffsetSize,
		stackMaxCascade:                 settings.CyclingOverlapMaxCascade,
		stackSameSizeOnly:               settings.StackSameSizeOnly,
		cyclingOverlapOffset:            settings.CyclingOverlapOffset,
		todoEnabled:                     settings.Todo,
		todoFileMode:                    settings.TodoMode,
		todoApplication:                 settings.TodoApplication,
		todoSidebarWidth:                settings.TodoSidebarWidth,
		todoWidthUnit:                   settings.TodoSidebarWidthUnit,
		todoSidebarSide:                 settings.TodoSidebarSide,
		showSizeWarning:                 settings.ShowMinimumWindowSizeWarning,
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

// arrangeMultiWindow runs a multi-window action for the listener. Successful
// placements clear repeat state as batch placements do, and tile-rows and
// tile-columns advance the retained stage of the focused display.
//
// The Todo sidebar, when reserved, is filled into the gaps here, since the
// reservation depends on the loaded displays. A multi-window action acts on many
// windows, so no window is exempt from the reservation (actedOn is nil). The
// Todo window is excluded from the candidates whenever the todo setting is on.
func (s *actionSession) arrangeMultiWindow(action string, disabledApps []string, cascadeDelta float64, gaps screenEdgeGaps) error {
	// Batch placements are synchronous and can overwrite the animated window.
	if s.animator != nil {
		s.animator.Cancel()
	}
	getDisplays := s.displays
	var exclude windowExclusion
	gaps.Todo = todoReservation{}
	if s.displays != nil {
		ds, primary, err := s.displays()
		getDisplays = func() ([]Display, int, error) { return ds, primary, err }
		if err == nil {
			if info, ok := s.todoWindowInfoFor(); ok {
				gaps.Todo = s.todoReservationOn(info, ds, primary, false)
				exclude = excludeTodoWindow(s.todoNative, info.id)
			}
		}
	}
	return performMultiWindowActionExcluding(action, disabledApps, cascadeDelta, gaps, s.open, getDisplays, s.recordBatchPlacement, s.gridOptions(), exclude)
}

// gridOptions returns the grid limits and the session's retained stage map,
// creating the map on first use.
func (s *actionSession) gridOptions() gridTilingOptions {
	if s.gridStates == nil {
		s.gridStates = map[int]gridState{}
	}
	return gridTilingOptions{rowsLimit: s.tileRowsMaxWindows, columnsLimit: s.tileColumnsMaxWindows, states: s.gridStates}
}

// minimumWindowFractions returns the shrink minimum fractions for the
// listener's shrinking actions. Sessions built without settings use 0.25.
func (s *actionSession) minimumWindowFractions() (float64, float64) {
	if !s.minimumWindowConfigured {
		return defaultMinimumWindowFraction, defaultMinimumWindowFraction
	}
	return minimumWindowFraction(s.minimumWindowWidth), minimumWindowFraction(s.minimumWindowHeight)
}

// placeOnDisplay places any single-window action on one display's usable frame.
// It is placeOn with this session's configured almost-maximize fractions (zero
// fields select the 0.9 defaults), its configured shrink minimums for halve-*
// actions, its configured split ratios, its resize steps with the curtain and
// minimum rules, its centered-directional-move policy and its configured specified
// size. A display-transfer replay uses it so the replayed action places exactly as
// a fresh press on that display would.
func (s *actionSession) placeOnDisplay(frame, visible Rect, d ActionDefinition) Rect {
	switch d.kind {
	case kindDisplayNext, kindDisplayPrev, kindDisplayIndex:
		// Only a replay gets here: upstream runs a remembered transfer's rect
		// calculation with no last action, which centers the window.
		return centerOn(frame, visible)
	case kindAlmostMax:
		return almostMaximizeRect(visible, s.almostMaximizeWidth, s.almostMaximizeHeight)
	case kindResize:
		sizeStep, widthStep := s.sizeOffset, s.widthStepSize
		if sizeStep <= 0 {
			sizeStep = resizeStep
		}
		if widthStep <= 0 {
			widthStep = resizeWidthStep
		}
		minW, minH := s.minimumWindowFractions()
		return resizePlacementWithCurtain(frame, visible, d.Name, sizeStep, widthStep, minW, minH, s.gapSize, !s.disableResizeCurtain, s.smallerShrinksMaximizedHeight)
	case kindHalfDouble:
		minW, minH := s.minimumWindowFractions()
		return halfDoublePlacementWithMinimums(frame, visible, d.Name, minW, minH)
	case kindMove:
		if s.resizeOnDirectionalMove {
			return moveWindowResized(frame, visible, d.direction, .5, !s.uncenteredDirectionalMove)
		}
		return moveWindowWithCentering(frame, visible, d.direction, !s.uncenteredDirectionalMove)
	case kindSpecified:
		defaults := DefaultSettings()
		width, height := s.specifiedWidth, s.specifiedHeight
		if width <= 0 {
			width = defaults.SpecifiedWidth
		}
		if height <= 0 {
			height = defaults.SpecifiedHeight
		}
		return specifiedRect(visible, width, height)
	}
	return placeOnSplit(frame, visible, d, s.splitFor(visible))
}

// staticPlacement computes the target for an ordinary placement. Destination-
// independent actions (almost-maximize, resize, halve/double, move-* and
// specified) go through placeOnDisplay on the window's current display, so a
// display-transfer replay of the same action computes the same frame. The
// specified action uses this session's configured size, almost-maximize uses its
// configured fractions, and the larger/smaller resize actions use the configured
// resize steps; zero or non-positive fields (sessions built without settings) fall
// back to the defaults. The shrinking resize and halve-* actions reject results
// below the configured minimum fractions. double-* actions are unaffected by the
// minimums, and halve/double actions are unaffected by the resize steps. The
// curtainChangeSize and smallerShrinksMaximizedHeight settings control edge
// pinning for the resize actions in the same way. The move-* actions use the
// centeredDirectionalMove setting.
func (s *actionSession) staticPlacement(frame Rect, ds []Display, primary int, action string) (Rect, error) {
	d, ok := LookupAction(action)
	if ok && (d.kind == kindDisplayNext || d.kind == kindDisplayPrev || d.kind == kindDisplayIndex) {
		if target, _, moved := s.displayMoveTarget(d, frame, ds, primary, false); moved {
			return target, nil
		}
	}
	if ok && (d.kind == kindAlmostMax || d.kind == kindResize || d.kind == kindHalfDouble || d.kind == kindMove || d.kind == kindSpecified) {
		return s.placeOnDisplay(frame, s.selectedVisibleFrame(frame, ds, primary), d), nil
	}
	if ok && s.halvesPreserveOtherAxisSize && isHalf(d.Name) {
		visible := s.selectedVisibleFrame(frame, ds, primary)
		if target, _, preserved := halvesPreserveOtherAxisRectSplit(frame, visible, d.Name, s.halvesPreserveSettings(visible)); preserved {
			return target, nil
		}
	}
	return placementWithCurrentDisplaySplit(frame, ds, s.currentDisplay(frame, ds, primary), action, s.screensOrderedByX, s.displayTolerance(), s.splitFor)
}

// placementDisplays returns the displays a placement acts on: ds with the
// session's screen edge gaps applied, todo reserved and, unless the placement is a
// center one that ignores the Stage Manager strip, the strip reserved. It also records the
// display under the cursor for the placement, which a drag-to-snap placement
// overrides. It returns errNoDisplays when there are no displays. performWindow
// and the drag-snap preview both use it, so the preview computes the same
// usable frames as the commit.
func (s *actionSession) placementDisplays(ds []Display, primary int, todo todoReservation, center bool) ([]Display, error) {
	gaps := s.edgeGaps.forPlacement(center)
	gaps.Todo = todo
	ds = applyScreenEdgeGaps(ds, primary, gaps)
	s.resolveCursorDisplay(ds)
	if len(ds) == 0 {
		return nil, errNoDisplays
	}
	return ds, nil
}

func (s *actionSession) selectedVisibleFrame(frame Rect, ds []Display, primary int) Rect {
	return ds[s.currentDisplay(frame, ds, primary)].Visible
}

func (s *actionSession) Close() {
	for _, state := range s.states {
		state.window.Close()
	}
	s.states = nil
	if s.animator != nil {
		s.animator.Close()
	}
}

func sameFrame(a, b Rect) bool {
	return math.Abs(a.X-b.X) <= 2 && math.Abs(a.Y-b.Y) <= 2 && math.Abs(a.Width-b.Width) <= 2 && math.Abs(a.Height-b.Height) <= 2
}

func (s *actionSession) find(w historyWindow) int {
	for i, state := range s.states {
		if state.window.Same(w) {
			return i
		}
	}
	return -1
}

// A successful batch placement invalidates repeat state but preserves the
// original restore frame of any window already tracked by this session.
func (s *actionSession) recordBatchPlacement(w historyWindow, frame Rect) {
	idx := s.find(w)
	if idx < 0 {
		return
	}
	old := s.states[idx]
	s.states[idx] = &historyState{window: old.window, restoreFrame: old.restoreFrame, lastFrame: frame}
}

// track retains the history of a newly seen window, evicting the oldest one past
// maxTrackedWindows.
func (s *actionSession) track(state *historyState) {
	s.states = append(s.states, state)
	if len(s.states) > maxTrackedWindows {
		s.states[0].window.Close()
		s.states = s.states[1:]
	}
}

func (s *actionSession) Perform(action string) error {
	return s.perform(action, nil, "", coopSourceKeyboardShortcut)
}

// PerformMenu runs one action chosen from the status menu. It is a non-keyboard
// source, as upstream's menu item is: it skips the keyboard-only cursor move and
// the Mission Control suppression, which applies to shortcuts alone. It still
// checks disabledApps through performWindow.
func (s *actionSession) PerformMenu(action string) error {
	return s.perform(action, nil, "", coopSourceMenuItem)
}

// PerformURL runs one action named by a rectangle:// URL that the listener
// received (upstream issue #18). It is a non-keyboard source, as upstream's URL
// action is: it skips the keyboard-only cursor move and the Mission Control
// suppression, and it does not resize cooperating neighbours. It keeps the
// session's placement history, which a one-shot URL action does not have.
func (s *actionSession) PerformURL(action string) error {
	return s.perform(action, nil, "", coopSourceURL)
}

// PerformShortcut executes one configured shortcut. A shortcut may contain a
// single action or an ordered action group that cycles per focused window.
func (s *actionSession) PerformShortcut(shortcut Shortcut) error {
	validated, err := validateShortcuts([]Shortcut{shortcut})
	if err != nil {
		return err
	}
	shortcut = validated[0]
	actions := shortcutActionList(shortcut)
	// Checked before any window access, so a suppressed shortcut leaves the
	// window and its placement history untouched. Only this keyboard path
	// consults the detector; the non-keyboard Perform entry never does.
	if s.suppressForMissionControl(actions) {
		return nil
	}
	if len(actions) == 1 {
		return s.perform(actions[0], nil, "", coopSourceKeyboardShortcut)
	}
	identity := strings.Join(shortcut.Modifiers, "+") + "+" + shortcut.Key
	return s.perform(actions[0], actions, identity, coopSourceKeyboardShortcut)
}

// perform runs an action on the focused window from source, which performWindow
// takes as the origin of the action.
func (s *actionSession) perform(action string, actionGroup []string, shortcutGroup string, source coopSource) error {
	s.hideSizeWarning()
	d, ok := LookupAction(action)
	if !ok && action != "restore" {
		return fmt.Errorf("invalid action: %s", action)
	}
	if ok {
		action = d.Name
		if d.kind == kindMultiWindow {
			if s.activeAppArrangement == nil {
				return s.recordNonWindowAction(action, source, nil, func() error { return fmt.Errorf("%s is unavailable in this session", action) })
			}
			return s.recordNonWindowAction(action, source, nil, func() error {
				return s.activeAppArrangement(action, s.disabledApps, s.cascadeDelta, s.edgeGaps)
			})
		}
		if d.kind == kindStackCycle {
			return s.recordNonWindowAction(action, source, nil, func() error { return s.cycleStackedWindows(d.direction == "forward") })
		}
		if d.kind == kindTodo {
			return s.reflowTodo(true)
		}
	}
	w, err := s.open()
	if err != nil {
		if s.reportPlacement != nil {
			s.reportPlacement(listenerPlacementOutcome(action, source), err)
			return &reportedPlacementError{err}
		}
		return err
	}
	return s.performWindow(w, action, actionGroup, shortcutGroup, source)
}

// performWindow runs one placement action on w, which the session takes
// ownership of: it is closed on every path that does not keep it in the
// session's history. source is where the action came from. Only a keyboard
// shortcut applies moveCursor, and cooperative corner resize resizes neighbours
// only for the sources upstream allows.
//
// The stages, each in placement_pipeline.go, run on one placementPlan:
// loadPlacementState, resolveShortcutGroup and forgetUserMove settle the action
// and the window's history; resolvePlacementDisplays and planTarget compute the
// target; finishPlacementTarget, the cooperative move and fixedSizeTarget adjust
// it; applyPlacement writes it; and recordFailedPlacement or
// recordPlacementHistory keep the result.
func (s *actionSession) performWindow(w historyWindow, action string, actionGroup []string, shortcutGroup string, source coopSource) (result error) {
	p := &placementPlan{w: w, action: action, source: source, shortcutGroup: shortcutGroup}
	animated := false
	retainedIncoming := false
	defer func() {
		if !retainedIncoming {
			w.Close()
		}
	}()
	if s.reportPlacement != nil {
		p.outcome = listenerPlacementOutcome(action, source)
		p.outcome.setApp(w)
		defer func() {
			if p.outcome != nil && !animated {
				s.reportPlacement(p.outcome, result)
				if result != nil {
					result = &reportedPlacementError{result}
				}
			}
		}()
	}
	s.hideSizeWarning()
	keyboard := source == coopSourceKeyboardShortcut
	p.d, p.ok = LookupAction(action)
	if err := s.checkPlacementApplication(w, source); err != nil {
		return err
	}
	if s.animator != nil && source != coopSourceDragToSnap {
		s.animator.dismissHeldPreview()
	}

	// Settle the action and the window's history.
	s.loadPlacementState(p)
	if err := p.resolveShortcutGroup(actionGroup); err != nil {
		return err
	}
	p.forgetUserMove()
	p.unchanged = *p.state
	p.repeated = p.sameAsLastFrame() && p.state.lastAction == p.action
	p.resultingAction, p.resultingPositionAction = p.action, p.action
	p.restoreByRepeat = s.repeatedMaximizeRestoresPrevious && (p.action == "maximize" || p.action == "almost-maximize") && p.repeated && p.state.preMaxValid

	// Compute the target.
	if err := s.resolvePlacementDisplays(p); err != nil {
		return err
	}
	p.stayedPut = s.targetsCurrentDisplay(p.d, p.frame, p.ds, p.primary)
	if err := s.planTarget(p); err != nil {
		return err
	}

	// Gaps apply to the final target of the resulting action; restores keep their recorded frame.
	initial := p.target
	layout := !p.isRestore() && !p.repeatedRestore
	if layout {
		p.target = s.finishPlacementTarget(w, p.action, p.resultingAction, p.target, p.ds, p.primary)
	}
	// Cooperative corner resize moves the window's neighbours with it. Its move is
	// released on every path, after the history it may hand over is stored.
	var coop *coopMove
	if s.cooperativeCornerResize && layout && len(p.ds) > 0 {
		coop = s.beginCooperativeMove(w, p.action, source, p.frame, p.target, p.ds, p.primary, p.coopLast)
	}
	defer coop.release(s)
	// requested is the gapped target before any cooperative move, the rect the size
	// warning compares the achieved frame with, as upstream's calcResult.rect is.
	requested := p.target
	if coop.planned() {
		p.outcome = nil
	}
	if p.outcome != nil {
		p.outcome.RequestedFrame = placementFrameFrom(requested)
	}
	onSettlement, onCancelled := s.settlementHandlers(p, requested)
	// A window that cannot resize, or a system dialog, takes upstream's fixed-size
	// mover: it keeps its size, is aligned inside the requested zone, and is never
	// animated. A cooperative move plans its own frames, so it is left alone.
	fixedSize := false
	if !coop.planned() && layout {
		p.target, fixedSize = s.fixedSizeTarget(w, p.action, initial, p.target, p.frame, p.ds, p.primary)
	}

	// Apply it.
	achieved, applyErr, animatedMove := s.applyPlacement(p, coop, fixedSize, initial, onSettlement, onCancelled)
	animated = animatedMove
	if fixedSize {
		p.outcome.recordFixedSize(applyErr)
	}
	var constrainedWrite *constrainedPlacementError
	if errors.As(applyErr, &constrainedWrite) {
		achieved = constrainedWrite.Actual
	}
	if !animated && (applyErr == nil || constrainedWrite != nil) {
		s.postProcessSizeWarning(sizeWarningActionResizes(p.action, s.resizeOnDirectionalMove), requested, achieved, p.ds, p.primary, sizeWarningBundleID(w))
	}

	// Keep the result.
	if applyErr != nil {
		retainedIncoming = s.recordFailedPlacement(p, applyErr)
		return applyErr
	}
	s.learnPlacementSplit(p, coop, initial, requested)
	s.recordPlacementHistory(p)
	if p.idx < 0 {
		s.track(p.state)
		retainedIncoming = true
	} else {
		s.states[p.idx] = p.state
	}
	s.applyCooperativeRecords(coop)
	if !p.stayedPut {
		s.warpCursorAfterFor(p.state, p.frame, p.target, p.ds, p.primary, keyboard)
	}
	return nil
}

type bundleIdentifierWindow interface {
	AppBundleID() (string, bool)
}

// Drag snapping evaluates exclusions in its event controller, including
// ignoreDragSnapToo and fullIgnoreBundleIds.
func (s *actionSession) checkPlacementApplication(w historyWindow, source coopSource) error {
	if source == coopSourceDragToSnap {
		return nil
	}
	return checkApplicationAllowed(w, s.disabledApps)
}

// checkApplicationAllowed uses metadata captured from the same focused-app
// lookup as the AX window. Missing metadata preserves behavior when exclusions
// are unused and fails closed when a policy must be enforced.
func checkApplicationAllowed(w historyWindow, disabledApps []string) error {
	if len(disabledApps) == 0 {
		return nil
	}
	identified, ok := w.(bundleIdentifierWindow)
	if !ok {
		return fmt.Errorf("application exclusion could not be enforced: focused application bundle identifier is unavailable")
	}
	bundleID, available := identified.AppBundleID()
	if !available || bundleID == "" {
		return fmt.Errorf("application exclusion could not be enforced: focused application bundle identifier is unavailable")
	}
	for _, excluded := range disabledApps {
		if bundleID == excluded {
			return skipped(skipDisabledApp, fmt.Errorf("action skipped: disabledApps excludes application bundle ID %q", bundleID))
		}
	}
	return nil
}

// overlapOffsetTarget applies the cyclingOverlapOffset setting to target, the
// gapped placement on the display it lands on. It returns target unchanged when
// the setting is off, the session has no window list, or the focused window's
// identifier or the window list cannot be read; upstream likewise does nothing
// without the focused window's identifier.
func (s *actionSession) overlapOffsetTarget(w historyWindow, target Rect, ds []Display, primary int) Rect {
	if !s.cyclingOverlapOffset || s.overlapNative == nil || len(ds) == 0 {
		return target
	}
	id, err := s.overlapNative.WindowID(w)
	if err != nil {
		return target
	}
	listed, err := s.overlapNative.Windows()
	if err != nil {
		if s.logf != nil {
			s.logf("overlap offset skipped: %v", err)
		}
		return target
	}
	windows := make([]overlapWindow, len(listed))
	for i, window := range listed {
		windows[i] = overlapWindow{ID: window.ID, Frame: window.Frame}
	}
	screen := ds[BestDisplay(target, ds, primary)].Visible
	return applyOverlapOffset(target, id, true, screen, windows, ds[primary].Frame.maxY(), s.stackOffsetSize, s.stackMaxCascade)
}

// tracksVerticalBand reports whether a repeat of action records the vertical
// band it reached: the first and last sixth and eighth always do, and with
// verticalSixthsCycleTwelfths every vertical sixth does.
func (s *actionSession) tracksVerticalBand(action string) bool {
	return isTrackedVerticalBandAction(action) || (s.verticalSixthsCycleTwelfths && isVerticalSixthAction(action))
}
