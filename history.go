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
type actionSession struct {
	reportPlacement                           func(*placementOutcome, error)
	frontmostBundle                           func() (string, bool)
	open                                      func() (historyWindow, error)
	displays                                  func() ([]Display, int, error)
	states                                    []*historyState
	repeatedMaximizeRestoresPrevious          bool
	subsequentExecutionMode                   SubsequentExecutionMode
	specifiedWidth, specifiedHeight           float64
	almostMaximizeWidth, almostMaximizeHeight float64
	sizeOffset, widthStepSize                 float64
	minimumWindowWidth, minimumWindowHeight   float64
	// minimumWindowConfigured is true when the two fields above come from
	// settings; a session built without settings uses 0.25 for both, because 0
	// is itself a valid configured value (minimum of 1 point).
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
	// horizontalSplit and verticalSplit are the leading-side fractions of the
	// half and basic-corner splits, mapped from horizontalSplitRatio and
	// verticalSplitRatio. An invalid fraction, including the zero value of a
	// session built without settings, selects one half.
	horizontalSplit, verticalSplit float64
	// horizontalSplitPercent and verticalSplitPercent are the configured split
	// ratios in percent, which the learned ratios are compared against.
	horizontalSplitPercent, verticalSplitPercent float64
	// cooperativeCornerResize makes repeated cycles continue from the window's
	// current frame and makes split placements use the ratios learned per
	// display (active_side_split.go); it defaults to false.
	cooperativeCornerResize bool
	// cooperativeWindows enumerates the windows that cooperative corner resize
	// may move. It is set only by the listener, so a session without it, such as
	// a one-shot command or a test, keeps the placement it had before.
	cooperativeWindows coopWindowSource
	// sideRatios holds the learned split ratios. It is nil until the session
	// first needs them and is carried across UpdateSettings.
	sideRatios *activeSideSplitRatios
	// edgeGaps insets each display's usable frame before any placement; see
	// screenEdgeGaps. Settings reloads replace it through UpdateSettings.
	edgeGaps             screenEdgeGaps
	activeAppArrangement func(string, []string, float64, screenEdgeGaps) error
	// tileRowsMaxWindows and tileColumnsMaxWindows limit the windows per group
	// for tile-rows and tile-columns, from tileRowsMaxWindows and
	// tileColumnsMaxWindows. A session built without settings uses 1.
	tileRowsMaxWindows, tileColumnsMaxWindows int
	// gridStates keeps each display's last tile-rows or tile-columns stage,
	// keyed by display index. It holds no window handles; bounds equality guards
	// a display whose index now names another display.
	gridStates map[int]gridState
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
	// cursorLocation reports the mouse position in display-frame coordinates.
	// It is nil for sessions without a cursor source, which keeps detection off.
	cursorLocation func() (float64, float64, bool)
	// cursorIndex is the display under the cursor for the placement call in
	// progress; it is meaningful only while cursorResolved is true.
	cursorIndex    int
	cursorResolved bool
	// moveCursor warps the cursor to the center of the new frame after a
	// successful keyboard-shortcut action; it defaults to false.
	moveCursor bool
	// moveCursorAcrossDisplays warps the cursor after any successful action that
	// leaves the window on a different display; it defaults to false.
	moveCursorAcrossDisplays bool
	// warpCursor moves the mouse cursor and reports success. It is nil for
	// sessions without a cursor sink, which keeps warping off.
	warpCursor func(x, y float64) bool
	// ignoreShortcutsInMissionControl makes PerformShortcut skip a keyboard
	// shortcut while missionControlActive reports true. The setting defaults to
	// true; a session built without settings leaves it false.
	ignoreShortcutsInMissionControl bool
	// missionControlActive reports whether Mission Control is showing. It is
	// nil for sessions without a detector, which keeps suppression off.
	missionControlActive func() bool
	// logf reports a suppressed shortcut. It is nil for sessions without a log
	// sink, which keeps the suppression silent.
	logf func(format string, args ...any)
	// stackNative lists the windows and raises them for cycle-stacked-windows.
	// It is nil for sessions without a stack source, which keeps the action
	// unavailable there.
	stackNative stackCycleNative
	// stackOffsetSize and stackMaxCascade are the cyclingOverlapOffsetSize and
	// cyclingOverlapMaxCascade settings, which the stack planner clamps.
	stackOffsetSize float64
	stackMaxCascade int
	// stackSameSizeOnly is the stackSameSizeOnly setting: stacks hold only
	// windows of the focused window's size.
	stackSameSizeOnly bool
	// stackSession is the stacked-window walk that the next cycle press
	// continues, or nil when no walk is in progress. stackSessionSameSizeOnly is
	// the stackSameSizeOnly value stackSession was planned with; a changed
	// setting starts a new walk, as upstream's sessionSameSizeOnly does.
	stackSession             *stackCycleSession
	stackSessionSameSizeOnly bool
	// cyclingOverlapOffset is the setting that offsets a placement landing exactly
	// on another window (overlap_offset.go). overlapNative lists the on-screen
	// windows it avoids and reads the focused window's identifier; it is nil for
	// sessions without a window list, which keeps the offset off there.
	cyclingOverlapOffset bool
	overlapNative        overlapWindowNative
	// todoNative finds the Todo application's windows for left-todo and
	// right-todo. It is nil for sessions without a Todo source, which keeps the
	// reflow unavailable there.
	todoNative todoNative
	// todoEnabled and todoModeOn are the todo and todoMode settings. The sidebar
	// is reserved, and other windows shifted off it, only when both are on.
	todoEnabled, todoModeOn bool
	// todoModeOn is the effective Todo mode: the todoMode setting, or the value
	// a session toggle left, which a reload keeps unless the file changed.
	// todoFileMode is the todoMode value of the settings file at the last load.
	todoFileMode bool
	// todoApplication is the bundle identifier of the Todo application, and
	// todoSidebarWidth, todoWidthUnit and todoSidebarSide describe its sidebar.
	todoApplication  string
	todoSidebarWidth float64
	todoWidthUnit    todoWidthUnit
	todoSidebarSide  todoSide
	// todoWindowID is the CGWindowID of the Todo window this session last used,
	// kept while it still exists; todoWindowKnown is false when none is kept.
	todoWindowID    stackWindowID
	todoWindowKnown bool
	// forcedDisplay is the display index a drag-to-snap placement acts on, which
	// is set only for the duration of performSnap. It overrides the cursor and
	// the window's own display, as upstream's postSnap passes the zone's screen.
	forcedDisplay    int
	forcedDisplaySet bool
	// sizeWarning shows the minimum window size notice. It is nil for one-shot
	// commands, which exit right after a placement, and for sessions without a
	// native panel. showSizeWarning is the showMinimumWindowSizeWarning setting.
	sizeWarning     sizeWarningNative
	showSizeWarning bool
	// sizeWarningGeneration invalidates a pending notice when a newer action starts.
	sizeWarningGeneration uint64
	// experimentalWindowAnimations is the setting of that name, and
	// directAnimationNativeResizeApps lists the applications that resize themselves.
	// animator glides placements to their target; it is nil for one-shot commands and
	// for sessions without a window animator, which keeps every placement immediate.
	experimentalWindowAnimations    bool
	directAnimationNativeResizeApps []string
	animator                        *windowAnimator
	// animationAccessibility reports Reduce Motion, VoiceOver or Switch Control, which
	// turn animation off as upstream's WindowAnimator.enabled does. Nil reports none.
	animationAccessibility func() bool
	// separateSpaces reports whether displays have separate Spaces, which decides
	// whether an animated placement stays on its screen. Nil reports combined Spaces.
	separateSpaces func() bool
}

// newActionSession projects the validated shared settings snapshot into the
// placement and repeat engine used by the listener and one-shot commands.
func newActionSession(settings SettingsSnapshot) *actionSession {
	// The native window writes read the enhancedUI mode from the process, not from
	// the session, so the session publishes its mode here, for the listener and the
	// one-shot commands alike.
	setEnhancedUIMode(settings.EnhancedUI)
	return &actionSession{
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
		todoModeOn:                      settings.TodoMode,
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
	updated := newActionSession(settings)
	updated.todoModeOn = reloadedTodoMode(s.todoModeOn, s.todoFileMode, settings.TodoMode)
	updated.open = s.open
	updated.displays = s.displays
	updated.activeAppArrangement = s.activeAppArrangement
	updated.cursorLocation = s.cursorLocation
	updated.warpCursor = s.warpCursor
	updated.missionControlActive = s.missionControlActive
	updated.logf = s.logf
	updated.reportPlacement = s.reportPlacement
	updated.frontmostBundle = s.frontmostBundle
	updated.stackNative = s.stackNative
	updated.overlapNative = s.overlapNative
	updated.todoNative = s.todoNative
	updated.todoWindowID = s.todoWindowID
	updated.todoWindowKnown = s.todoWindowKnown && s.todoApplication == updated.todoApplication
	updated.states = s.states
	updated.gridStates = s.gridStates
	updated.sideRatios = s.sideRatios
	updated.cooperativeWindows = s.cooperativeWindows
	updated.sizeWarning = s.sizeWarning
	updated.sizeWarningGeneration = s.sizeWarningGeneration
	updated.animator = s.animator
	updated.animationAccessibility = s.animationAccessibility
	updated.separateSpaces = s.separateSpaces
	*s = *updated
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
func (s *actionSession) performWindow(w historyWindow, action string, actionGroup []string, shortcutGroup string, source coopSource) (result error) {
	var outcome *placementOutcome
	animated := false
	if s.reportPlacement != nil {
		outcome = listenerPlacementOutcome(action, source)
		outcome.setApp(w)
		defer func() {
			if outcome != nil && !animated {
				s.reportPlacement(outcome, result)
				if result != nil {
					result = &reportedPlacementError{result}
				}
			}
		}()
	}
	s.hideSizeWarning()
	keyboard := source == coopSourceKeyboardShortcut
	d, ok := LookupAction(action)
	if err := s.checkPlacementApplication(w, source); err != nil {
		w.Close()
		return err
	}
	if s.animator != nil && source != coopSourceDragToSnap {
		s.animator.dismissHeldPreview()
	}
	var err error
	idx := s.find(w)
	var state *historyState
	if idx >= 0 {
		state = s.states[idx]
		defer w.Close()
	} else {
		state = &historyState{window: w, restoreFrame: s.frameOf(w), cycleSizes: s.selectedCycleSizes}
	}
	working := *state
	state = &working
	frame := s.frameOf(w)
	// The last action is read before a move the window made on its own clears it.
	coopLast := s.cooperativeLastAction(state, idx, frame)
	fractions := cycleSizeFractions(s.selectedCycleSizes)
	baseCycleIndex := firstCycleSizeIndex(fractions)
	cycleSizesChanged := idx >= 0 && state.cycleSizes != s.selectedCycleSizes
	if cycleSizesChanged {
		state.halfCycleIndex = baseCycleIndex
		state.moveCycleIndex = baseCycleIndex
		state.centerHalfCycleIndex = baseCycleIndex
		state.cornerCycleIndex = baseCycleIndex
	}
	if len(actionGroup) > 0 {
		action = actionGroup[0]
		if idx >= 0 && sameFrame(frame, state.lastFrame) && state.lastShortcutGroup == shortcutGroup {
			for i, previous := range actionGroup {
				if previous == state.lastShortcutAction {
					action = actionGroup[(i+1)%len(actionGroup)]
					break
				}
			}
		}
		outcome.setAction(action)
		d, ok = LookupAction(action)
		if action == "restore" {
			ok = true
			d.Name = "restore"
		}
		if !ok {
			if idx < 0 {
				state.window.Close()
			}
			return fmt.Errorf("invalid action: %s", action)
		}
	}
	if idx >= 0 && action != "restore" && !sameFrame(frame, state.lastFrame) {
		// A displacement to the frame our own constrained write left is ours, not the user's.
		if !(state.constrainedValid && sameFrame(frame, state.constrainedFrame)) {
			state.restoreFrame = frame
		}
		state.preMaxValid = false
		state.lastAction = ""
		state.lastShortcutGroup = ""
		state.lastShortcutAction = ""
		state.cornerSubValid = false
		state.lastSubPosition = ""
		state.halfCycleIndex = baseCycleIndex
		state.moveCycleIndex = baseCycleIndex
		state.centerHalfCycleIndex = baseCycleIndex
		state.cornerCycleIndex = baseCycleIndex
	}
	groupAction := ""
	if len(actionGroup) > 0 {
		groupAction = action
	}
	unchanged := *state
	stayedPut := false
	var target Rect
	repeatedRestore := false
	repeated := idx >= 0 && state.lastAction == action && sameFrame(frame, state.lastFrame)
	resultingAction := action
	resultingPositionAction := action
	gridRepeatApplied := false
	verticalRepeatApplied := false
	cornerThirdRepeatApplied := false
	sixthRepeatApplied := false
	displayReplayApplied := false
	displayReplaySub := ""
	restoreByRepeat := s.repeatedMaximizeRestoresPrevious && (action == "maximize" || action == "almost-maximize") && repeated && state.preMaxValid
	var ds []Display
	primary := 0
	if action != "restore" && (!restoreByRepeat || s.cursorScreenSelectionApplies(d, ok)) {
		ds, primary, err = s.displays()
		if err != nil {
			if idx < 0 {
				state.window.Close()
			}
			return err
		}
		// The Todo sidebar is reserved on its display unless w is the Todo window.
		ds, err = s.placementDisplays(ds, primary, s.todoReservationFor(ds, primary, w), ok && centerKind(d.kind))
		if err != nil {
			if idx < 0 {
				state.window.Close()
			}
			return err
		}
		forget := s.selectCursorScreen(d, ok, action, idx, state, frame, ds, primary)
		unchanged.cursorScreenFrame, unchanged.cursorCommand, unchanged.cursorScreenSet = state.cursorScreenFrame, state.cursorCommand, state.cursorScreenSet
		if forget {
			// A first press on the cursor's display is not a repeat of the window's last action.
			forgetLastAction(state, baseCycleIndex)
			forgetLastAction(&unchanged, baseCycleIndex)
			coopLast = nil
			repeated, restoreByRepeat = false, false
		}
		if restoreByRepeat {
			// The displays were read only to choose the cursor's display.
			ds, primary = nil, 0
		}
	}
	stayedPut = s.targetsCurrentDisplay(d, frame, ds, primary)
	var preserveTarget Rect
	preserveAction, preserveOK := "", false
	if s.halvesPreserveOtherAxisSize && isHalf(action) && len(ds) > 0 {
		preserveTarget, preserveAction, preserveOK = halvesPreserveOtherAxisRectSplit(frame, s.selectedVisibleFrame(frame, ds, primary), action, s.halvesPreserveSettings(s.selectedVisibleFrame(frame, ds, primary)))
	}
	if action == "restore" {
		if idx < 0 {
			w.Close()
			return fmt.Errorf("restore unavailable: this window has no successful placement in the current listener session")
		}
		if rectIsEmpty(state.restoreFrame) {
			return fmt.Errorf("restore unavailable: this window has no saved frame")
		}
		target = state.restoreFrame
	} else {
		if restoreByRepeat {
			target = state.preMaxFrame
			repeatedRestore = true
		} else if replay, ok := s.displayMatchReplay(d, frame, ds, primary, idx, state); ok {
			// Replays the last layout action on the destination display; the sub-position is recorded after apply.
			target = replay.target
			resultingAction = replay.action
			displayReplaySub = replay.subPosition
			displayReplayApplied = true
			state.centerHalfCycleIndex = baseCycleIndex
			state.halfCycleIndex = baseCycleIndex
			state.cornerCycleIndex = baseCycleIndex
			state.moveCycleIndex = baseCycleIndex
			// The pre-maximize frame belongs to the source display.
			state.preMaxValid = false
		} else if moveTarget, moveMaximized, moved := s.displayMoveTarget(d, frame, ds, primary, idx >= 0 && sameFrame(frame, state.lastFrame) && state.lastAction == "maximize"); moved {
			// Centers, relative-matches or maximizes on the destination; the ordinary transfer applies otherwise.
			target = moveTarget
			if moveMaximized {
				resultingAction = "maximize"
			}
			state.centerHalfCycleIndex = baseCycleIndex
			state.halfCycleIndex = baseCycleIndex
			state.cornerCycleIndex = baseCycleIndex
			state.moveCycleIndex = baseCycleIndex
			state.preMaxValid = false
		} else if preserveOK {
			// As upstream, the preserved-axis result takes precedence over every repeat mode.
			target = preserveTarget
			resultingAction = preserveAction
			state.preMaxValid = false
			state.halfCycleIndex = baseCycleIndex
		} else if s.subsequentExecutionMode == SubsequentSwitchSides && repeated && oppositeHalf(action) != "" {
			resultingAction = oppositeHalf(action)
			target, err = placementWithCurrentDisplaySplit(frame, ds, s.currentDisplay(frame, ds, primary), resultingAction, s.screensOrderedByX, displayMoveTolerance, s.splitFor)
			if err != nil {
				if idx < 0 {
					state.window.Close()
				}
				return err
			}
		} else if (s.subsequentExecutionMode == SubsequentResize || s.subsequentExecutionMode == SubsequentResizeAndCycleQuadrants) && repeated && isHalf(action) {
			bounds := s.selectedVisibleFrame(frame, ds, primary)
			split := s.splitFor(bounds)
			// The base half is the split ratio; a cycled 1/2 entry is the same base.
			fraction, next, _ := s.repeatCycleStep(frame, bounds, fractions, state.halfCycleIndex, true, action,
				func(f float64) Rect { return halfCycleRect(frame, bounds, action, f, split) }, nil)
			state.halfCycleIndex = next
			target = halfCycleRect(frame, bounds, action, fraction, split)
		} else if (s.subsequentExecutionMode == SubsequentResize || s.subsequentExecutionMode == SubsequentAcrossAndResize) && repeated && isCornerHalf(action) {
			bounds := s.selectedVisibleFrame(frame, ds, primary)
			split := s.splitFor(bounds)
			gapped := func(r Rect) Rect { return s.gapTarget(r, ds, primary, action) }
			// The base corner is the split ratio; a cycled 1/2 entry is the same base.
			axis := cornerCycleAxisFor(s.cornerCycleExpansionAxis, bounds)
			fraction, next, _ := s.repeatCycleStep(frame, bounds, fractions, state.cornerCycleIndex, false, action,
				func(f float64) Rect {
					return cornerCycleTarget(frame, bounds, action, f, axis, split)
				}, gapped)
			state.cornerCycleIndex = next
			target = cornerCycleTarget(frame, bounds, action, fraction, axis, split)
		} else if s.subsequentExecutionMode == SubsequentResizeAndCycleQuadrants && isCornerHalf(action) {
			requested := cornerPosition(action)
			next := requested
			if idx >= 0 && sameFrame(frame, state.lastFrame) && state.cornerSubValid && (state.lastAction == action || state.cornerSubPosition == requested) {
				next = (state.cornerSubPosition + 1) % 4
			}
			bounds := s.selectedVisibleFrame(frame, ds, primary)
			target = cornerSplitPlacement(frame, bounds, cornerAction(next), s.splitFor(bounds))
			state.cornerSubPosition = next
			state.cornerSubValid = true
		} else if s.traverseSingleScreen && s.subsequentExecutionMode == SubsequentAcrossMonitor && repeated && len(ds) == 1 && (action == "left-half" || action == "right-half") {
			// As upstream ScreenDetection, a lone display is its own adjacent display.
			resultingAction = oppositeHalf(action)
			target = placeOnSplit(frame, ds[0].Visible, mustAction(resultingAction), s.splitFor(ds[0].Visible))
		} else if (s.subsequentExecutionMode == SubsequentAcrossMonitor || s.subsequentExecutionMode == SubsequentAcrossAndResize) && repeated && isHalf(action) {
			target, resultingAction = planAcrossHalf(frame, ds, s.currentDisplay(frame, ds, primary), action, s.subsequentExecutionMode, s.screensOrderedByX, state, fractions, cycleEnv{split: s.splitFor, cooperative: s.cooperativeCornerResize})
		} else if s.subsequentExecutionMode == SubsequentCycleMonitor && repeated && (len(ds) > 1 || s.traverseSingleScreen) && cycleMonitorEligible(d) {
			state.centerHalfCycleIndex = baseCycleIndex
			if isTrackedVerticalThirdAction(action) || s.tracksVerticalBand(action) {
				verticalRepeatApplied = true
			}
			if isTrackedCornerThirdAction(action) {
				cornerThirdRepeatApplied = true
			}
			if isTrackedCornerSixthAction(action) || isTrackedCenterSixthAction(action) {
				sixthRepeatApplied = true
			}
			ordered := OrderedDisplaysByX(ds, s.screensOrderedByX)
			if len(ordered) == 1 {
				target = s.placeOnDisplay(frame, ordered[0].Visible, d)
			} else {
				current := orderedDisplayIndex(ds, ordered, s.currentDisplay(frame, ds, primary))
				next := (current + 1) % len(ordered)
				target = s.placeOnDisplay(frame, ordered[next].Visible, d)
			}
		} else if subsequentModeEnabled(s.subsequentExecutionMode) && s.verticalSixthsCycleTwelfths && isVerticalSixthAction(action) {
			bounds := s.selectedVisibleFrame(frame, ds, primary)
			target, resultingPositionAction = verticalSixthCyclePlacement(action, state.lastSubPosition, repeated, frame, bounds)
			verticalRepeatApplied = true
		} else if subsequentModeEnabled(s.subsequentExecutionMode) && isTrackedVerticalBandAction(action) {
			bounds := s.selectedVisibleFrame(frame, ds, primary)
			target, resultingPositionAction = verticalBandRepeatPlacement(action, state.lastSubPosition, repeated, frame, bounds)
			verticalRepeatApplied = true
		} else if subsequentModeEnabled(s.subsequentExecutionMode) && isTrackedVerticalThirdAction(action) {
			bounds := s.selectedVisibleFrame(frame, ds, primary)
			lastSub := state.lastSubPosition
			if bounds.Width <= bounds.Height {
				if lastSub == "two-start" {
					lastSub = "top-vertical-two-thirds"
				} else if lastSub == "two-end" {
					lastSub = "bottom-vertical-two-thirds"
				}
			}
			target, resultingPositionAction = verticalThirdRepeatPlacement(action, state.lastAction, lastSub, idx >= 0 && sameFrame(frame, state.lastFrame), frame, bounds)
			verticalRepeatApplied = true
		} else if subsequentModeEnabled(s.subsequentExecutionMode) && isTrackedGridAction(gridEighthRepeatOrder, action) {
			bounds := s.selectedVisibleFrame(frame, ds, primary)
			target, resultingPositionAction = gridEighthPlacement(action, state.lastSubPosition, repeated, frame, bounds)
			gridRepeatApplied = true
		} else if subsequentModeEnabled(s.subsequentExecutionMode) && isTrackedGridAction(gridNinthRepeatOrder, action) {
			bounds := ds[s.currentDisplay(frame, ds, primary)].Visible
			target, resultingPositionAction = gridNinthPlacement(action, state.lastSubPosition, repeated, frame, bounds)
			gridRepeatApplied = true
		} else if subsequentModeEnabled(s.subsequentExecutionMode) && isTrackedGridAction(gridTwelfthRepeatOrder, action) {
			bounds := s.selectedVisibleFrame(frame, ds, primary)
			target, resultingPositionAction = gridTwelfthPlacement(action, state.lastSubPosition, repeated, frame, bounds)
			gridRepeatApplied = true
		} else if subsequentModeEnabled(s.subsequentExecutionMode) && isTrackedGridAction(gridSixteenthRepeatOrder, action) {
			bounds := s.selectedVisibleFrame(frame, ds, primary)
			target, resultingPositionAction = gridSixteenthPlacement(action, state.lastSubPosition, repeated, frame, bounds)
			gridRepeatApplied = true
		} else if s.thirdsAndFourthsAcrossDisplays && s.subsequentExecutionMode == SubsequentAcrossMonitor && len(ds) > 1 && isAcrossEdgeThirdFourthAction(action) {
			if repeated {
				target, resultingAction = planAcrossThirdFourth(frame, ds, s.currentDisplay(frame, ds, primary), action, s.screensOrderedByX)
				resultingPositionAction = resultingAction
			} else {
				target = placeOn(frame, s.selectedVisibleFrame(frame, ds, primary), d)
			}
		} else if subsequentModeEnabled(s.subsequentExecutionMode) && isTrackedCornerThirdAction(action) {
			bounds := s.selectedVisibleFrame(frame, ds, primary)
			target, resultingPositionAction = cornerThirdPlacement(action, state.lastAction, state.lastSubPosition, idx >= 0 && sameFrame(frame, state.lastFrame), frame, bounds)
			cornerThirdRepeatApplied = true
		} else if subsequentModeEnabled(s.subsequentExecutionMode) && isTrackedCornerSixthAction(action) {
			bounds := s.selectedVisibleFrame(frame, ds, primary)
			target, resultingPositionAction = cornerSixthPlacement(action, state.lastAction, state.lastSubPosition, idx >= 0 && sameFrame(frame, state.lastFrame), frame, bounds)
			sixthRepeatApplied = true
		} else if subsequentModeEnabled(s.subsequentExecutionMode) && isTrackedCenterSixthAction(action) {
			bounds := s.selectedVisibleFrame(frame, ds, primary)
			target, resultingPositionAction = centerSixthPlacement(action, state.lastSubPosition, idx >= 0 && sameFrame(frame, state.lastFrame), frame, bounds)
			sixthRepeatApplied = true
		} else if subsequentModeEnabled(s.subsequentExecutionMode) && isTrackedThirdFourthAction(action) {
			bounds := s.selectedVisibleFrame(frame, ds, primary)
			lastSub := state.lastSubPosition
			if lastSub == "top-vertical-two-thirds" {
				lastSub = "two-start"
			} else if lastSub == "bottom-vertical-two-thirds" {
				lastSub = "two-end"
			}
			target, resultingPositionAction = thirdFourthPlacement(action, state.lastAction, lastSub, idx >= 0 && sameFrame(frame, state.lastFrame), frame, bounds)
		} else if (s.subsequentExecutionMode == SubsequentAcrossMonitor || s.subsequentExecutionMode == SubsequentAcrossAndResize) && repeated && len(ds) > 1 && (action == "move-left" || action == "move-right") {
			// As upstream MoveLeftRightCalculation, a repeated move traverses to the
			// adjacent display, wrapping at the ends, and runs the opposite move there
			// as a first placement. The recorded opposite action makes the next press a first move.
			destIndex, opposite := planAcrossMove(ds, s.currentDisplay(frame, ds, primary), action, s.screensOrderedByX)
			ordered := OrderedDisplaysByX(ds, s.screensOrderedByX)
			resultingAction = opposite
			target = s.placeOnDisplay(frame, ordered[destIndex].Visible, mustAction(opposite))
			state.moveCycleIndex = firstCycleSizeIndex(fractions)
			state.preMaxValid = false
			state.halfCycleIndex = 0
		} else if s.resizeOnDirectionalMove && d.kind == kindMove {
			bounds := s.selectedVisibleFrame(frame, ds, primary)
			fraction := .5
			if repeated {
				var ok bool
				fraction, state.moveCycleIndex, ok = s.repeatCycleStep(frame, bounds, fractions, state.moveCycleIndex, false, action,
					func(f float64) Rect {
						return moveWindowResized(frame, bounds, d.direction, f, !s.uncenteredDirectionalMove)
					}, nil)
				if !ok {
					fraction = .5
				}
			} else {
				state.moveCycleIndex = firstCycleSizeIndex(fractions)
			}
			target = moveWindowResized(frame, bounds, d.direction, fraction, !s.uncenteredDirectionalMove)
			state.preMaxValid = false
			state.halfCycleIndex = 0
		} else if (s.centerHalfCycles || subsequentModeResizes(s.subsequentExecutionMode)) && action == "center-half" {
			bounds := s.selectedVisibleFrame(frame, ds, primary)
			fraction := .5
			if repeated {
				var ok bool
				fraction, state.centerHalfCycleIndex, ok = s.repeatCycleStep(frame, bounds, fractions, state.centerHalfCycleIndex, false, action,
					func(f float64) Rect { return centerHalfCycleRect(bounds, f) }, nil)
				if !ok {
					fraction = .5
				}
			} else {
				state.centerHalfCycleIndex = firstCycleSizeIndex(fractions)
			}
			target = centerHalfCycleRect(bounds, fraction)
			state.preMaxValid = false
			state.halfCycleIndex = 0
		} else {
			target, err = s.staticPlacement(frame, ds, primary, action)
			if err != nil {
				if idx < 0 {
					state.window.Close()
				}
				return err
			}
			if action == "center-half" {
				state.centerHalfCycleIndex = baseCycleIndex
			}
			if centerExceedsBothAxes(d, frame, s.selectedVisibleFrame(frame, ds, primary)) {
				// As upstream CenterCalculation: a window larger than the usable frame on
				// both axes is maximized, and the result counts as a maximize for the
				// gaps (applyGapsToMaximize) and the recorded last action.
				resultingAction = "maximize"
			}
			if action == "maximize" || action == "almost-maximize" {
				state.preMaxFrame = frame
				state.preMaxValid = true
			} else {
				state.preMaxValid = false
			}
			if (s.subsequentExecutionMode == SubsequentResize || s.subsequentExecutionMode == SubsequentResizeAndCycleQuadrants || s.subsequentExecutionMode == SubsequentAcrossAndResize) && isHalf(action) {
				state.halfCycleIndex = baseCycleIndex
			} else if !isHalf(action) {
				state.halfCycleIndex = baseCycleIndex
			}
			if (s.subsequentExecutionMode == SubsequentResize || s.subsequentExecutionMode == SubsequentAcrossAndResize) && isCornerHalf(action) {
				state.cornerCycleIndex = baseCycleIndex
			} else if !isCornerHalf(action) {
				state.cornerCycleIndex = baseCycleIndex
			}
			if !isCornerHalf(action) {
				state.cornerSubValid = false
			}
		}
	}
	// Gaps apply to the final target of the resulting action; restores keep their recorded frame.
	initial := target
	if action != "restore" && !repeatedRestore {
		target = s.gapTarget(target, ds, primary, resultingAction)
		// The overlap offset follows the gaps, as upstream's WindowManager applies it to the gapped rect.
		if overlapOffsetApplies(action) {
			target = s.overlapOffsetTarget(w, target, ds, primary)
		}
	}
	// Cooperative corner resize moves the window's neighbours with it. Its move is
	// released on every path, after the history it may hand over is stored.
	var coop *coopMove
	if s.cooperativeCornerResize && action != "restore" && !repeatedRestore && len(ds) > 0 {
		coop = s.beginCooperativeMove(w, action, source, frame, target, ds, primary, coopLast)
	}
	defer coop.release(s)
	// requested is the gapped target before any cooperative move, the rect the size
	// warning compares the achieved frame with, as upstream's calcResult.rect is.
	requested := target
	if coop.planned() {
		outcome = nil
	}
	if outcome != nil {
		outcome.RequestedFrame = placementFrameFrom(requested)
	}
	var onCancelled func()
	var animationReported bool
	if outcome != nil {
		onCancelled = func() {
			animationReported = true
			outcome.Status = "cancelled"
			s.reportPlacement(outcome, nil)
		}
	}
	var applyErr error
	var settledFrame Rect
	var settled, historyRecorded bool
	warningGeneration := s.sizeWarningGeneration
	resizes := sizeWarningActionResizes(action, s.resizeOnDirectionalMove)
	onSettlement := func(actual Rect) {
		if outcome != nil && !animationReported {
			animationReported = true
			outcome.ObservedFrame = placementFrameFrom(actual)
			if outcome.ObservedFrame == nil {
				s.reportPlacement(outcome, errUnverifiedAnimation)
			} else {
				outcome.constrained = !sameFrame(requested, actual)
				s.reportPlacement(outcome, nil)
			}
		}
		if !winAnimValid(actual) {
			return
		}
		settledFrame, settled = actual, true
		if historyRecorded {
			state.lastFrame = actual
		}
		if warningGeneration == s.sizeWarningGeneration {
			s.postProcessSizeWarning(resizes, requested, actual, ds, primary, sizeWarningBundleID(w))
		}
	}
	// A window that cannot resize, or a system dialog, takes upstream's fixed-size
	// mover: it keeps its size, is aligned inside the requested zone, and is never
	// animated. A cooperative move plans its own frames, so it is left alone.
	fixedSize := false
	if !coop.planned() && action != "restore" && !repeatedRestore {
		target, fixedSize = s.fixedSizeTarget(w, action, initial, target, frame, ds, primary)
	}
	// achieved is the frame the window reached, read back where the window allows it.
	achieved := target
	if coop.planned() {
		if s.animator != nil {
			s.animator.Cancel()
		}
		target, applyErr = coop.run()
		achieved = target
	} else if !fixedSize && s.animatedMove(w, action, source, initial, target, frame, ds, primary, onSettlement, onCancelled) {
		// The animator records the achieved frame and handles the notice on settlement.
		animated = true
	} else {
		s.cancelAnimationFor(w)
		achieved, applyErr = writeAchievedFrameOrdered(w, target, s.immediateWriteSizeFirst(action, frame, target, ds, primary))
		if outcome != nil {
			outcome.recordConstraint(applyErr)
			if _, verifies := w.(achievedWriter); verifies && applyErr == nil {
				outcome.ObservedFrame = placementFrameFrom(achieved)
			}
		}
		if applyErr != nil {
			// A constrained resizing write may be realigned inside the gapped target; success then counts as the action's success.
			apply := w.Apply
			if outcome != nil {
				apply = func(frame Rect) error {
					actual, err := writeAchievedFrame(w, frame)
					if err == nil {
						outcome.ObservedFrame = nil
						if _, verifies := w.(achievedWriter); verifies {
							outcome.ObservedFrame = placementFrameFrom(actual)
						}
					}
					return err
				}
			}
			realigned, realignErr := s.realignConstrained(apply, applyErr, action, initial, target, ds, primary)
			if outcome != nil {
				outcome.recordConstraint(realignErr)
			}
			if realignErr == nil {
				// The realigned write keeps the size the application gave the window.
				target, applyErr = realigned, nil
				achieved.X, achieved.Y = realigned.X, realigned.Y
			} else {
				applyErr = realignErr
			}
		}
	}
	if fixedSize {
		outcome.recordFixedSize(applyErr)
	}
	var constrainedWrite *constrainedPlacementError
	if errors.As(applyErr, &constrainedWrite) {
		achieved = constrainedWrite.Actual
	}
	if !animated && (applyErr == nil || constrainedWrite != nil) {
		s.postProcessSizeWarning(resizes, requested, achieved, ds, primary, sizeWarningBundleID(w))
	}
	if applyErr != nil {
		var constrained *constrainedPlacementError
		if idx < 0 {
			if errors.As(applyErr, &constrained) {
				// Upstream records the restore frame before it moves a window, so a
				// first placement the application constrained still restores. The
				// marker keeps the next action from taking the constrained frame
				// for a move the user made.
				s.track(&historyState{window: w, restoreFrame: state.restoreFrame, lastFrame: frame,
					cycleSizes: s.selectedCycleSizes, constrainedFrame: constrained.Actual, constrainedValid: true})
			} else {
				state.window.Close()
			}
		} else if errors.As(applyErr, &constrained) {
			// Record only the marker on the stored state; the working copy holds speculative changes.
			stored := *s.states[idx]
			stored.constrainedFrame = constrained.Actual
			stored.constrainedValid = true
			s.states[idx] = &stored
		}
		return applyErr
	}
	if coop.planned() {
		// Learns the split from the frame the placement achieved, before the cleanup of the layout it left.
		s.sideRatioStore().recordAchievedCooperativeAction(action, target, coop.screenTL, coop.rt.cfg.GapSize, s.configuredSplitPercents())
	} else if s.cooperativeCornerResize && action != "restore" && !repeatedRestore {
		// Learns the side split of a successful placement on the display it landed on.
		screen := ds[BestDisplay(target, ds, primary)].Visible
		s.sideRatioStore().recordSideAction(resultingAction, initial, screen, s.configuredSplitPercents())
	}
	if coop != nil && !coop.crossesDisplays() && !coop.alreadyAtTarget(frame, requested) {
		// Tidies the layout the window left, then reads the frame it now has, as upstream's completion does.
		// A move that needs no write returns before upstream's completion, so it tidies nothing.
		coop.cleanUp(coop.focusedNow())
		target = coop.focusedNow()
	}
	state.lastFrame = target
	if settled {
		state.lastFrame = settledFrame
	}
	historyRecorded = true
	state.cycleSizes = s.selectedCycleSizes
	state.constrainedFrame = Rect{}
	state.constrainedValid = false
	nextCount := 1
	if !repeatedRestore && action != "restore" && state.lastAction == resultingAction {
		nextCount = state.actionCount + 1
	}
	if repeatedRestore {
		state.lastAction = ""
		state.preMaxValid = false
	} else if action == "restore" {
		state.lastAction = ""
		state.preMaxValid = false
	} else {
		state.lastAction = resultingAction
	}
	state.actionCount = nextCount
	state.lastShortcutGroup = shortcutGroup
	state.lastShortcutAction = groupAction
	if action == "restore" || !isCornerHalf(action) {
		state.cornerSubValid = false
		state.cornerCycleIndex = baseCycleIndex
	}
	if gridRepeatApplied || verticalRepeatApplied || cornerThirdRepeatApplied || sixthRepeatApplied {
		state.lastSubPosition = resultingPositionAction
	} else if subsequentModeEnabled(s.subsequentExecutionMode) && isTrackedThirdFourthAction(action) {
		state.lastSubPosition = thirdFourthSubPosition(resultingPositionAction)
	} else {
		state.lastSubPosition = ""
	}
	if displayReplayApplied {
		state.lastSubPosition = displayReplaySub
	}
	if stayedPut {
		// Only the shortcut cycle advances; the window's last action stays replayable.
		unchanged.lastFrame = state.lastFrame
		unchanged.lastShortcutGroup, unchanged.lastShortcutAction = shortcutGroup, groupAction
		*state = unchanged
	}
	if idx < 0 {
		s.track(state)
	} else {
		s.states[idx] = state
	}
	s.applyCooperativeRecords(coop)
	if !stayedPut {
		s.warpCursorAfterFor(state, frame, target, ds, primary, keyboard)
	}
	return nil
}

func isCornerHalf(action string) bool {
	return action == "top-left" || action == "top-right" || action == "bottom-left" || action == "bottom-right"
}
func cornerPosition(action string) int {
	switch action {
	case "top-left":
		return 0
	case "top-right":
		return 1
	case "bottom-left":
		return 2
	case "bottom-right":
		return 3
	}
	return -1
}
func cornerAction(position int) string {
	return []string{"top-left", "top-right", "bottom-left", "bottom-right"}[position]
}
func cornerCyclePlacement(bounds Rect, action string, widthFraction float64) Rect {
	w := math.Floor(bounds.Width * widthFraction)
	h := math.Floor(bounds.Height * .5)
	x, y := bounds.X, bounds.Y
	if action == "top-right" || action == "bottom-right" {
		x = bounds.maxX() - w
	}
	if action == "bottom-left" || action == "bottom-right" {
		y = bounds.maxY() - h
	}
	return Rect{x, y, w, h}
}

func isHalf(action string) bool {
	return action == "left-half" || action == "right-half" || action == "top-half" || action == "bottom-half"
}
func oppositeHalf(action string) string {
	switch action {
	case "left-half":
		return "right-half"
	case "right-half":
		return "left-half"
	case "top-half":
		return "bottom-half"
	case "bottom-half":
		return "top-half"
	}
	return ""
}
func cycleMonitorEligible(d ActionDefinition) bool {
	return d.kind != kindDisplayNext && d.kind != kindDisplayPrev && d.kind != kindDisplayIndex && d.kind != kindResize && d.kind != kindSpecified && d.kind != kindStackCycle && d.kind != kindTodo
}
func halfCyclePlacement(window, bounds Rect, action string, fraction float64) Rect {
	switch action {
	case "left-half":
		w := math.Floor(bounds.Width * fraction)
		return Rect{bounds.X, bounds.Y, w, bounds.Height}
	case "right-half":
		w := math.Floor(bounds.Width * fraction)
		return Rect{bounds.maxX() - w, bounds.Y, w, bounds.Height}
	case "top-half":
		h := math.Floor(bounds.Height * fraction)
		return Rect{bounds.X, bounds.Y, bounds.Width, h}
	case "bottom-half":
		h := math.Floor(bounds.Height * fraction)
		return Rect{bounds.X, bounds.maxY() - h, bounds.Width, h}
	default:
		return window
	}
}

// planAcrossHalf plans a half action across the ordered displays. currentIndex
// is the window's display as an index into displays. Each placement uses the
// split of the display it lands on.
func planAcrossHalf(window Rect, displays []Display, currentIndex int, action string, mode SubsequentExecutionMode, ordering int, state *historyState, fractions []float64, env cycleEnv) (Rect, string) {
	ordered := OrderedDisplaysByX(displays, ordering)
	current := orderedDisplayIndex(displays, ordered, currentIndex)
	if action == "left-half" || action == "right-half" {
		if len(ordered) == 1 {
			if mode == SubsequentAcrossAndResize {
				return cycleHalfSize(window, ordered[current].Visible, action, state, fractions, env), action
			}
			return placeOnSplit(window, ordered[current].Visible, mustAction(action), env.split(ordered[current].Visible)), action
		}
		if mode == SubsequentAcrossAndResize && ((action == "left-half" && current == 0) || (action == "right-half" && current == len(ordered)-1)) {
			return cycleHalfSize(window, ordered[current].Visible, action, state, fractions, env), action
		}
		next := current + 1
		if action == "left-half" {
			next = current - 1
		}
		if next < 0 {
			next = len(ordered) - 1
		}
		if next >= len(ordered) {
			next = 0
		}
		opposite := oppositeHalf(action)
		return placeOnSplit(window, ordered[next].Visible, mustAction(opposite), env.split(ordered[next].Visible)), opposite
	}
	if action == "top-half" || action == "bottom-half" {
		above := action == "top-half"
		neighbor, ok := verticalNeighborIndex(ordered, current, above, mode == SubsequentAcrossMonitor)
		if ok {
			opposite := oppositeHalf(action)
			return placeOnSplit(window, ordered[neighbor].Visible, mustAction(opposite), env.split(ordered[neighbor].Visible)), opposite
		}
		if mode == SubsequentAcrossAndResize {
			return cycleHalfSize(window, ordered[current].Visible, action, state, fractions, env), action
		}
		return placeOnSplit(window, ordered[current].Visible, mustAction(action), env.split(ordered[current].Visible)), action
	}
	return window, action
}

// planAcrossMove plans a repeated move-left or move-right across the displays,
// as upstream MoveLeftRightCalculation does. currentIndex is the window's display
// as an index into displays. It returns the destination as an index into
// OrderedDisplaysByX(displays, ordering), which wraps at both ends, and the
// opposite move the window records on that display. move-left goes to the
// previous display and records move-right; move-right goes to the next display
// and records move-left.
func planAcrossMove(displays []Display, currentIndex int, action string, ordering int) (int, string) {
	ordered := OrderedDisplaysByX(displays, ordering)
	if len(ordered) == 0 {
		return 0, oppositeMove(action)
	}
	current := orderedDisplayIndex(displays, ordered, currentIndex)
	if action == "move-left" {
		return (current - 1 + len(ordered)) % len(ordered), "move-right"
	}
	return (current + 1) % len(ordered), "move-left"
}

// oppositeMove is the move that undoes a directional move across displays.
func oppositeMove(action string) string {
	if action == "move-left" {
		return "move-right"
	}
	return "move-left"
}

func mustAction(name string) ActionDefinition { d, _ := LookupAction(name); return d }

// cycleHalfSize advances a half's cycle at a display edge. The cycled size
// comes from the stored index, or from the window's current frame when
// cooperative resize is on.
func cycleHalfSize(window, bounds Rect, action string, state *historyState, fractions []float64, env cycleEnv) Rect {
	split := env.split(bounds)
	sizeRect := func(f float64) Rect { return halfCycleRect(window, bounds, action, f, split) }
	fraction, next := .5, -1
	if env.cooperative {
		fraction, next = cooperativeCycleStep(window, fractions, state.halfCycleIndex, true, sizeRect, cycleFrameMatch{})
	} else {
		fraction, next, _ = nextCycleSize(fractions, state.halfCycleIndex)
	}
	state.halfCycleIndex = next
	return halfCycleRect(window, bounds, action, fraction, split)
}

func verticalNeighborIndex(displays []Display, current int, above, wrap bool) (int, bool) {
	if current < 0 || current >= len(displays) {
		return 0, false
	}
	source := displays[current].Frame
	type candidate struct {
		index             int
		distance, overlap float64
		opposite          bool
	}
	var directional, opposites []candidate
	for i, d := range displays {
		if i == current {
			continue
		}
		f := d.Frame
		overlap := min(source.maxX(), f.maxX()) - max(source.X, f.X)
		if overlap <= 0 {
			continue
		}
		if above {
			dist := source.Y - f.maxY()
			c := candidate{i, dist, overlap, f.Y >= source.maxY()}
			if dist >= 0 {
				directional = append(directional, c)
			} else if c.opposite {
				opposites = append(opposites, c)
			}
		} else {
			dist := f.Y - source.maxY()
			c := candidate{i, dist, overlap, f.maxY() <= source.Y}
			if dist >= 0 {
				directional = append(directional, c)
			} else if c.opposite {
				opposites = append(opposites, c)
			}
		}
	}
	choose := func(candidates []candidate) (int, bool) {
		if len(candidates) == 0 {
			return 0, false
		}
		best := candidates[0]
		for _, c := range candidates[1:] {
			if c.distance < best.distance || (c.distance == best.distance && c.overlap > best.overlap) {
				best = c
			}
		}
		return best.index, true
	}
	if idx, ok := choose(directional); ok {
		return idx, true
	}
	if wrap {
		return choose(opposites)
	}
	return 0, false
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
