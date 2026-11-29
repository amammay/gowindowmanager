package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"reflect"
	"strings"
	"unicode/utf8"
)

const CurrentSettingsVersion = 1

// SettingsSnapshot is the validated configuration shared by the listener,
// one-shot CLI commands, and future settings readers. Its slices are owned by
// the snapshot.
type SettingsSnapshot struct {
	Shortcuts                        []Shortcut              `json:"shortcuts"`
	ShortcutPreset                   string                  `json:"shortcutPreset,omitempty"`
	RepeatedMaximizeRestoresPrevious bool                    `json:"repeatedMaximizeRestoresPrevious"`
	SubsequentExecutionMode          SubsequentExecutionMode `json:"subsequentExecutionMode"`
	// AllowAnyShortcut lifts only the requirement that each shortcut has at
	// least one modifier, as upstream's allowAnyShortcut does for the recorder.
	// Key names, duplicate chords, actions, modifier names and the shortcut cap
	// are still enforced. It is versioned-only and disabled unless explicitly
	// set to true.
	AllowAnyShortcut bool `json:"allowAnyShortcut"`
	// SpecifiedWidth and SpecifiedHeight configure the specified action. A value
	// <= 1 is a fraction of the visible frame; larger values are points.
	SpecifiedWidth  float64 `json:"specifiedWidth"`
	SpecifiedHeight float64 `json:"specifiedHeight"`
	// AlmostMaximizeWidth and AlmostMaximizeHeight configure almost-maximize as
	// fractions of the visible frame. As upstream, 0 (the default) or any value
	// outside (0, 1] selects 0.9.
	AlmostMaximizeWidth  float64 `json:"almostMaximizeWidth"`
	AlmostMaximizeHeight float64 `json:"almostMaximizeHeight"`
	// SizeOffset is the step for larger, smaller, larger-height and
	// smaller-height in the listener. As upstream, a value <= 0 (the default)
	// selects 30 points. Any finite number is accepted.
	SizeOffset float64 `json:"sizeOffset"`
	// WidthStepSize is the step for larger-width and smaller-width in the
	// listener. It defaults to 30; 0 selects 30 and negative values are rejected.
	WidthStepSize float64 `json:"widthStepSize"`
	// CascadeAllDeltaSize is the offset in points used by cascade-active-app and
	// cascade-all.
	// It defaults to 30; 0 also selects 30 (see cascadeDelta) and negative
	// values are rejected.
	CascadeAllDeltaSize float64 `json:"cascadeAllDeltaSize"`
	// MinimumWindowWidth and MinimumWindowHeight are the smallest size the
	// shrinking actions (smaller, smaller-width, smaller-height, halve-*) may
	// produce in the listener, as fractions of the visible frame. As upstream,
	// both default to 0.25, 0 means a 1-point minimum, and a value outside
	// [0, 1] selects 0.25.
	MinimumWindowWidth  float64 `json:"minimumWindowWidth"`
	MinimumWindowHeight float64 `json:"minimumWindowHeight"`
	// HorizontalSplitRatio and VerticalSplitRatio are the percentages of the
	// visible frame given to the left (or top) side by left-half, right-half,
	// top-half and bottom-half, and to the matching basic corners; the right
	// (or bottom) side takes the rest. Omitting them or setting 0 selects 50
	// (see horizontalSplit in the session); otherwise they must lie in [1, 99],
	// and fractional values are accepted. They are versioned-only.
	HorizontalSplitRatio float64 `json:"horizontalSplitRatio"`
	VerticalSplitRatio   float64 `json:"verticalSplitRatio"`
	// CurtainChangeSize keeps a window pinned to the screen edges it touches
	// while the larger/smaller resize actions run in the listener. As upstream,
	// it is enabled unless explicitly set to false.
	CurtainChangeSize bool `json:"curtainChangeSize"`
	// SmallerShrinksMaximizedHeight lets the listener's smaller action shrink
	// the height of a window pinned to the top and bottom edges, as
	// smaller-height always does. It defaults to false.
	SmallerShrinksMaximizedHeight bool `json:"smallerShrinksMaximizedHeight"`
	// CenteredDirectionalMove centers a window on the other axis when the
	// listener's move-left, move-right, move-up and move-down actions run. As
	// upstream, it is enabled unless explicitly set to false.
	CenteredDirectionalMove bool `json:"centeredDirectionalMove"`
	// ResizeOnDirectionalMove makes the listener's move-left, move-right,
	// move-up and move-down actions also resize the window along the move
	// axis: half of the visible frame first, then 2/3 and 1/3 on repeats. As
	// upstream, it defaults to false.
	ResizeOnDirectionalMove bool `json:"resizeOnDirectionalMove"`
	// CenterHalfCycles makes the listener's center-half action cycle through
	// 1/2, 2/3 and 1/3 of the visible frame when it is repeated. As upstream,
	// it is disabled unless explicitly set to true.
	CenterHalfCycles bool `json:"centerHalfCycles"`
	// SelectedCycleSizes is Rectangle's selectedCycleSizes bitmask. Missing
	// values default to half, two-thirds, and one-third; zero selects no repeat
	// sizes. Bits 0-4 encode two-thirds, half, one-third, one-quarter, three-quarters.
	SelectedCycleSizes int `json:"selectedCycleSizes"`
	// ThirdsAndFourthsAcrossDisplays makes repeated first/last third and
	// fourth actions traverse ordered displays in across-monitor mode.
	ThirdsAndFourthsAcrossDisplays bool `json:"thirdsAndFourthsAcrossDisplays"`
	// VerticalSixthsCycleTwelfths is Rectangle's hidden
	// verticalSixthsCycleTwelfths flag (2.0.5): a repeated vertical sixth
	// cycles through the whole sixth, its leading half and its trailing half
	// instead of first and last walking through the six positions. It
	// defaults to false.
	VerticalSixthsCycleTwelfths bool `json:"verticalSixthsCycleTwelfths"`
	// HalvesPreserveOtherAxisSize makes left-half, right-half, top-half and
	// bottom-half keep a tiled window's other-axis extent. As upstream, it
	// defaults to false.
	HalvesPreserveOtherAxisSize bool `json:"halvesPreserveOtherAxisSize"`
	// CornerCycleExpansionAxis selects which dimension a repeated top-left,
	// top-right, bottom-left or bottom-right cycles in the resize and
	// across-and-resize modes. Values match Rectangle's
	// CornerCycleExpansionMode: 0=horizontal (width, the default), 1=vertical
	// (height), 2=based on display orientation (width on a landscape display,
	// height on a portrait or square one).
	CornerCycleExpansionAxis int `json:"cornerCycleExpansionAxis"`
	// CooperativeCornerResize makes repeated cycles continue from the window's
	// current frame and learns each display's side split ratios. Neighbor
	// resizing is not implemented yet. As upstream, it defaults to false.
	CooperativeCornerResize bool `json:"cooperativeCornerResize"`
	// TraverseSingleScreen makes a lone display its own adjacent display for
	// repeat-based display traversal: in across-monitor mode a repeated
	// left-half or right-half alternates sides on the single display, and in
	// cycle-monitor mode a repeated eligible action is reapplied instead of
	// cycling. As upstream, it is disabled unless explicitly set to true.
	TraverseSingleScreen bool `json:"traverseSingleScreen"`
	// AttemptMatchOnNextPrevDisplay makes next-display, previous-display and the
	// indexed display actions replay the window's last eligible action on the
	// destination display, instead of the edge-preserving transfer; a remembered
	// display move replays as centering. It is versioned-only and disabled unless explicitly set to true.
	AttemptMatchOnNextPrevDisplay bool `json:"attemptMatchOnNextPrevDisplay"`
	// CenterAcrossDisplays makes next-display, previous-display and the indexed
	// display actions center the window on the destination (or maximize it when
	// the last action was a maximize and AutoMaximize is on) instead of the
	// edge-preserving transfer. It is versioned-only and disabled unless
	// explicitly set to true.
	CenterAcrossDisplays bool `json:"centerAcrossDisplays"`
	// UseCursorScreenDetection makes keyboard actions treat the display under
	// the mouse cursor as the window's current display, instead of the display
	// the window overlaps most, when the cursor lies on one of several displays.
	// It is versioned-only and disabled unless explicitly set to true.
	UseCursorScreenDetection bool `json:"useCursorScreenDetection"`
	// MoveCursor warps the mouse cursor to the center of the window's new frame
	// after a successful keyboard-shortcut action in the listener. Upstream
	// applies it only to the keyboard-shortcut source, so one-shot commands do
	// not warp for it. It is versioned-only and disabled unless set to true.
	MoveCursor bool `json:"moveCursor"`
	// MoveCursorAcrossDisplays warps the mouse cursor to the center of the
	// window's new frame after a successful action that moves the window to a
	// different display, from any source: the listener and one-shot commands
	// given a --config file. It is versioned-only and disabled unless set to true.
	MoveCursorAcrossDisplays bool `json:"moveCursorAcrossDisplays"`
	// IgnoreShortcutsInMissionControl makes the listener skip keyboard-shortcut
	// actions while Mission Control is showing, as upstream's
	// ignoreShortcutsInMissionControl does. One-shot commands and open-url are
	// never suppressed. It is versioned-only and enabled unless explicitly set
	// to false.
	IgnoreShortcutsInMissionControl bool `json:"ignoreShortcutsInMissionControl"`
	// AutoMaximize keeps a window that touches all edges of its display
	// maximized on the destination display, and chains maximize across repeated
	// display moves. It is versioned-only and enabled unless explicitly set to false.
	AutoMaximize bool `json:"autoMaximize"`
	// CombinedDisplayMode makes the usable frame of every display the union of
	// all displays' usable frames, and lets tile-rows and tile-columns take
	// windows from every display, when macOS does not give the displays separate
	// Spaces. It is versioned-only and disabled unless set to true.
	CombinedDisplayMode bool `json:"combinedDisplayMode"`
	// ScreensOrderedByX selects how displays are ordered for transfer and
	// repeat-based display selection. Values match Rectangle's ScreenOrdering:
	// 1=midX, 2=minX, 3=yThenMinX (the default).
	ScreensOrderedByX int `json:"screensOrderedByX"`
	// MoveFixedSizeToEdge selects how a window the application constrained is
	// realigned inside its zone after a resizing action. Values match Rectangle's
	// EdgeAlignment: 1=edgesAndCorners (the default), 2=corners, 3=centered and
	// 4=leadingCorner. Zero selects the default. It is versioned-only.
	MoveFixedSizeToEdge int `json:"moveFixedSizeToEdge"`
	// EnhancedUI selects when the application's AXEnhancedUserInterface is turned
	// off around window writes and on activation. Values match Rectangle's
	// EnhancedUI enum: 1=disableEnable, 2=disableOnly, 3=frontmostDisable and
	// 4=automatic (the default). Zero selects the default. It is versioned-only.
	EnhancedUI int `json:"enhancedUI"`
	// TileRowsMaxWindows and TileColumnsMaxWindows limit the windows per group
	// for tile-rows and tile-columns, which cycle through the stages of
	// subdivisions up to the limit. They default to 3; as upstream's
	// PositiveIntDefault, a value below 1 is raised to 1. They are versioned-only.
	TileRowsMaxWindows    int `json:"tileRowsMaxWindows"`
	TileColumnsMaxWindows int `json:"tileColumnsMaxWindows"`
	// DisabledApps lists bundle identifiers excluded from focused-window
	// one-shot and keyboard actions. An empty list disables no applications.
	DisabledApps []string `json:"disabledApps"`
	// ScreenEdgeGapTop, ScreenEdgeGapBottom, ScreenEdgeGapLeft and
	// ScreenEdgeGapRight inset each display's usable frame in points, as
	// upstream's adjustedVisibleFrame does. They are versioned-only, default to
	// 0, and may be negative; see screenEdgeGaps.
	ScreenEdgeGapTop    float64 `json:"screenEdgeGapTop"`
	ScreenEdgeGapBottom float64 `json:"screenEdgeGapBottom"`
	ScreenEdgeGapLeft   float64 `json:"screenEdgeGapLeft"`
	ScreenEdgeGapRight  float64 `json:"screenEdgeGapRight"`
	// ScreenEdgeGapsOnMainScreenOnly applies the screen edge gaps only to the
	// primary display. It is versioned-only and disabled unless set to true.
	ScreenEdgeGapsOnMainScreenOnly bool `json:"screenEdgeGapsOnMainScreenOnly"`
	// ScreenEdgeGapTopNotch replaces ScreenEdgeGapTop on a display with a notch
	// (a non-zero top safe-area inset; macOS 12 or later). Its default is -1,
	// which means unset so the regular top gap applies; any finite value is
	// accepted, and a value of 0 or more is used. It is versioned-only.
	ScreenEdgeGapTopNotch float64 `json:"screenEdgeGapTopNotch"`
	// IgnoreMenuBar extends each display's usable frame to the top of the
	// screen, staying below a notch, so windows can use the menu bar strip.
	// It applies before the screen edge gaps on every display. It is
	// versioned-only and disabled unless set to true.
	IgnoreMenuBar bool `json:"ignoreMenuBar"`
	// StageSize is upstream's stageSize: the width the Stage Manager strip takes
	// from a display's usable frame when the strip is visible. A value below 1 is a
	// fraction of the usable width, and other values are points; zero turns the
	// reservation off. It defaults to 190 and must not be negative or non-finite. It
	// is versioned-only; see stage_manager.go.
	StageSize float64 `json:"stageSize"`
	// AlwaysAccountForStage makes the center actions keep clear of the Stage
	// Manager strip, as upstream's alwaysAccountForStage does. It is versioned-only
	// and disabled unless set to true.
	AlwaysAccountForStage bool `json:"alwaysAccountForStage"`
	// DragFromStage makes a mouse-down on a window in a Stage Manager strip group act
	// on the group's first window, as upstream's dragFromStage does. It is
	// versioned-only and enabled unless set to false.
	DragFromStage bool `json:"dragFromStage"`
	// GapSize is the gap in points kept between windows and between windows
	// and the screen edges for gap-eligible placements, as upstream's gapSize.
	// It defaults to 0; zero and negative values disable gaps, and NaN or
	// infinite values are rejected. It is versioned-only.
	GapSize float64 `json:"gapSize"`
	// SkipGapTopEdge leaves the top edge of gap-eligible placements flush
	// when that edge is on the screen edge. It is versioned-only and disabled
	// unless set to true.
	SkipGapTopEdge bool `json:"skipGapTopEdge"`
	// ApplyGapsToMaximize applies gapSize to maximize. As upstream, it is
	// enabled unless explicitly set to false. It is versioned-only.
	ApplyGapsToMaximize bool `json:"applyGapsToMaximize"`
	// ApplyGapsToMaximizeHeight applies gapSize vertically to maximize-height.
	// As upstream, it is enabled unless explicitly set to false. It is
	// versioned-only.
	ApplyGapsToMaximizeHeight bool `json:"applyGapsToMaximizeHeight"`
	// DoubleClickTitleBar is the action run by a double click on a window's title
	// bar, named as in the CLI, or "restore"; "" turns the title bar action off.
	// It is versioned-only.
	DoubleClickTitleBar string `json:"doubleClickTitleBar"`
	// DoubleClickTitleBarRestore makes a repeated title bar double click restore
	// the window, as upstream's doubleClickTitleBarRestore does. It is enabled
	// unless explicitly set to false.
	DoubleClickTitleBarRestore bool `json:"doubleClickTitleBarRestore"`
	// DoubleClickTitleBarIgnoredApps lists bundle identifiers whose windows the
	// title bar action ignores. An empty list ignores none.
	DoubleClickTitleBarIgnoredApps []string `json:"doubleClickTitleBarIgnoredApps"`
	// DoubleClickToolBarIgnoredApps lists bundle identifiers whose toolbars are
	// not counted as title bar area. It defaults to ["epp.package.java"]; an
	// explicit empty list counts every toolbar.
	DoubleClickToolBarIgnoredApps []string `json:"doubleClickToolBarIgnoredApps"`
	// GreenButtonOverride makes a click on a window's full-screen button maximize
	// the window instead of entering native full screen, and a repeated click on
	// the unchanged maximized window restore it, as upstream's greenButtonOverride
	// does. It is versioned-only and disabled unless set to true.
	GreenButtonOverride bool `json:"greenButtonOverride"`

	// MouseButtonShortcutsUseWindowUnderCursor makes a mouse-button shortcut act on
	// the window under the pointer, without focusing it, instead of the focused
	// window, as upstream's mouseButtonShortcutsUseWindowUnderCursor does. It is
	// versioned-only and disabled unless set to true.
	MouseButtonShortcutsUseWindowUnderCursor bool `json:"mouseButtonShortcutsUseWindowUnderCursor"`

	// NewWindowAction is the single-window action applied to every window that
	// other applications open while the listener runs, named as in the CLI, or ""
	// to turn the feature off, as upstream's newWindowAction does. It is
	// versioned-only and stored in its normalised CLI form.
	NewWindowAction string `json:"newWindowAction"`
	// CyclingOverlapOffsetSize is the cascade step in points that
	// cycle-stacked-windows allows between the windows of one stack, as upstream's
	// cyclingOverlapOffsetSize. It defaults to 11. The planner floors the step at
	// one point. It is versioned-only; non-finite values are rejected.
	CyclingOverlapOffsetSize float64 `json:"cyclingOverlapOffsetSize"`
	// CyclingOverlapMaxCascade is the number of cascade steps that
	// cycle-stacked-windows may span, as upstream's cyclingOverlapMaxCascade. It
	// defaults to 1. Any integer is accepted; the planner clamps it to 1 through 5.
	// It is versioned-only.
	CyclingOverlapMaxCascade int `json:"cyclingOverlapMaxCascade"`
	// StackSameSizeOnly limits cycle-stacked-windows to windows of the focused
	// window's size, as upstream's stackSameSizeOnly. It is versioned-only and
	// disabled unless set to true.
	StackSameSizeOnly bool `json:"stackSameSizeOnly"`
	// StackBadge shows the list of the windows of a stack when the pointer rests
	// at the stack's corner, as upstream's stackBadge OptionalBoolDefault does.
	// Upstream reads only an explicit true as enabled, so the default is false.
	// Turning it on or off with toggleStackBadge is for the running listener only.
	// It is versioned-only.
	StackBadge bool `json:"stackBadge"`
	// StackBadgeToggleShortcut is upstream's toggleStackBadge shortcut, which
	// flips the badge for the running listener. Nil means unbound, which is the
	// default, as upstream has no default chord for it. It is versioned-only.
	StackBadgeToggleShortcut *Shortcut `json:"toggleStackBadge"`
	// ShowMinimumWindowSizeWarning shows a notice when a window cannot take the size
	// its placement asks for, as upstream's showMinimumWindowSizeWarning does. Upstream
	// reads only an explicit true as enabled, so the default is false. It is
	// versioned-only, and one-shot commands never show the notice.
	ShowMinimumWindowSizeWarning bool `json:"showMinimumWindowSizeWarning"`
	// CyclingOverlapOffset offsets a placement that would land exactly on another
	// window, as upstream's cyclingOverlapOffset does; the offset is
	// cyclingOverlapOffsetSize points per step, up to cyclingOverlapMaxCascade
	// steps. Upstream reads only an explicit true as enabled, so the default is
	// false. It is versioned-only.
	CyclingOverlapOffset bool `json:"cyclingOverlapOffset"`
	// Todo enables the Todo feature, as upstream's todo OptionalBoolDefault
	// does: upstream reads only an explicit true as enabled, so the default is
	// false. It is versioned-only.
	Todo bool `json:"todo"`
	// TodoMode turns on Todo mode, which keeps the Todo application's window on
	// one edge of its display. It is versioned-only and disabled by default.
	TodoMode bool `json:"todoMode"`
	// TodoApplication is the bundle identifier of the Todo application, or ""
	// for none. A non-empty value must be a bundle identifier by the same rules
	// as the other bundle identifier lists. It is versioned-only.
	TodoApplication string `json:"todoApplication"`
	// TodoSidebarWidth is the width of the Todo sidebar in TodoSidebarWidthUnit,
	// as upstream's todoSidebarWidth. It defaults to 400; negative and
	// non-finite values are rejected. It is versioned-only.
	TodoSidebarWidth float64 `json:"todoSidebarWidth"`
	// TodoSidebarWidthUnit and TodoSidebarSide are upstream's
	// todoSidebarWidthUnit and todoSidebarSide enums. Their values are listed on
	// the types in todo_plan.go; both are versioned-only.
	TodoSidebarWidthUnit todoWidthUnit `json:"todoSidebarWidthUnit"`
	TodoSidebarSide      todoSide      `json:"todoSidebarSide"`
	// TodoToggleShortcut and TodoReflowShortcut are upstream's toggleTodo and
	// reflowTodo shortcuts. Each is parsed and validated like the key and
	// modifiers of a shortcut entry, without an action. Nil means unbound, which
	// the document spells as an empty object. They are versioned-only.
	TodoToggleShortcut *Shortcut `json:"toggleTodo"`
	TodoReflowShortcut *Shortcut `json:"reflowTodo"`
	// WindowSnapping turns drag snapping on. Upstream's windowSnapping is an
	// OptionalBoolDefault that SnappingManager enables unless it is explicitly
	// false, so the effective default is true. It is versioned-only.
	WindowSnapping bool `json:"windowSnapping"`
	// SnapEdgeMarginTop, SnapEdgeMarginBottom, SnapEdgeMarginLeft and
	// SnapEdgeMarginRight are upstream's snapEdgeMargin* values, in points. They
	// default to 5 and must be finite and non-negative. They are versioned-only.
	SnapEdgeMarginTop    float64 `json:"snapEdgeMarginTop"`
	SnapEdgeMarginBottom float64 `json:"snapEdgeMarginBottom"`
	SnapEdgeMarginLeft   float64 `json:"snapEdgeMarginLeft"`
	SnapEdgeMarginRight  float64 `json:"snapEdgeMarginRight"`
	// CornerSnapAreaSize and ShortEdgeSnapAreaSize are the corner and short edge
	// snap areas in points, defaulting to 20 and 145, as upstream's
	// cornerSnapAreaSize and shortEdgeSnapAreaSize. They must be finite and
	// non-negative. They are versioned-only.
	CornerSnapAreaSize    float64 `json:"cornerSnapAreaSize"`
	ShortEdgeSnapAreaSize float64 `json:"shortEdgeSnapAreaSize"`
	// SnapBeforeReachingEdges is upstream's snapBeforeReachingEdges distance in
	// points, which widens the edge detection before the screen edge. It
	// defaults to 0 and must be finite and non-negative. It is versioned-only.
	SnapBeforeReachingEdges float64 `json:"snapBeforeReachingEdges"`
	// IgnoredSnapAreas is upstream's ignoredSnapAreas bitmask of the twelve
	// snap areas listed by snapAreaOption. Bits outside those twelve are
	// rejected. It defaults to 0 (none ignored) and is versioned-only.
	IgnoredSnapAreas int `json:"ignoredSnapAreas"`
	// MissionControlDragging is upstream's missionControlDragging. Upstream reads
	// an explicit false as "prevent dragging during Mission Control", which filters
	// the drag events of an active tap, and an unset or true value as a passive
	// listener. This port keeps a bool that defaults to true, so false selects the
	// filter. The filter is in native_snap_darwin.m (rg_mc_filter_step). It is
	// versioned-only.
	MissionControlDragging bool `json:"missionControlDragging"`
	// MissionControlDraggingAllowedOffscreenDistance is upstream's
	// missionControlDraggingAllowedOffscreenDistance, in points, and
	// MissionControlDraggingDisallowedDuration is upstream's
	// missionControlDraggingDisallowedDuration, in milliseconds. Both are read
	// only while MissionControlDragging is false. They default to 25 and 250, and
	// must be finite and non-negative. They are versioned-only.
	MissionControlDraggingAllowedOffscreenDistance float64 `json:"missionControlDraggingAllowedOffscreenDistance"`
	MissionControlDraggingDisallowedDuration       int     `json:"missionControlDraggingDisallowedDuration"`
	// SixthsSnapArea adds the top and bottom sixths areas to the landscape
	// snap areas, as upstream's sixthsSnapArea does. Upstream reads only an
	// explicit true, so the default is false. It is versioned-only.
	SixthsSnapArea bool `json:"sixthsSnapArea"`
	// SnapModifiers is upstream's snapModifiers: the NSEvent modifier flags a
	// drag must hold for snapping, compared with the device-independent flags.
	// Zero means no modifiers are required. Only bits in the device-independent
	// mask 0xffff0000 are accepted. It is versioned-only.
	SnapModifiers int `json:"snapModifiers"`
	// UnsnapRestore restores a window's size when it is dragged away from a
	// snap area, and UnsnapRestoreFromSizeChange extends that to windows last
	// resized by a size action. Upstream reads only an explicit false as off, so
	// both default to true. They are versioned-only.
	UnsnapRestore               bool `json:"unsnapRestore"`
	UnsnapRestoreFromSizeChange bool `json:"unsnapRestoreFromSizeChange"`
	// IgnoreDragSnapToo keeps drag snapping paused while a disabled application
	// is frontmost, as upstream's ignoreDragSnapToo does. Upstream reads only an
	// explicit false as off, so the default is true. It is versioned-only.
	IgnoreDragSnapToo bool `json:"ignoreDragSnapToo"`
	// FullIgnoreBundleIds is upstream's fullIgnoreBundleIds: bundle identifier
	// prefixes that pause drag snapping while the frontmost application is in
	// disabledApps and ignoreDragSnapToo is off. It defaults to upstream's list,
	// and an empty list matches nothing. Each entry is a prefix, so an entry
	// "com.adobe" also matches "com.adobe.illustrator". It is versioned-only.
	FullIgnoreBundleIds []string `json:"fullIgnoreBundleIds"`
	// ObtainWindowOnClick looks up the window under the pointer on mouse-down, as
	// upstream's obtainWindowOnClick does. Upstream reads only an explicit false
	// as off, so the default is true. When off, the lookup happens on the first
	// drag instead. It is versioned-only.
	ObtainWindowOnClick bool `json:"obtainWindowOnClick"`
	// HapticFeedbackOnSnap plays the alignment haptic when a drag enters a snap
	// zone, as upstream's hapticFeedbackOnSnap does. It defaults to off, since
	// upstream stores no value for it. It is versioned-only.
	HapticFeedbackOnSnap bool `json:"hapticFeedbackOnSnap"`
	// ShowAllActionsInMenu lists every window action in the status menu, as
	// upstream's showAllActionsInMenu does, instead of the grouped menu. Upstream
	// reads only an explicit true as on, so the default is false. It is
	// versioned-only.
	ShowAllActionsInMenu bool `json:"showAllActionsInMenu"`
	// ShowAdditionalSizesInMenu shows the thirds and size items as submenus and the
	// eighths, ninths, twelfths, sixteenths and tiling submenus, as upstream's
	// showAdditionalSizesInMenu does. Upstream reads only an explicit true as on,
	// so the default is false. It is versioned-only.
	ShowAdditionalSizesInMenu bool `json:"showAdditionalSizesInMenu"`
	// LaunchOnLogin asks for the listener to start at login, as upstream's
	// launchOnLogin does. This project has no app bundle, so the listener installs
	// a per-user LaunchAgent in place of SMAppService (see login_item.go). The
	// listener installs it at start when this is true and it is not installed, and
	// never removes it. Upstream's default is false. It is versioned-only.
	LaunchOnLogin bool `json:"launchOnLogin"`
	// HideMenubarIcon hides the menu bar status item of listen --menu-bar, as
	// upstream's hideMenubarIcon does. The key is spelled hideMenubarIcon upstream,
	// and the item is also hidden when the user removes it from the menu bar, which
	// writes this setting (see menu_bar.go). Upstream's default is false. It is
	// versioned-only.
	HideMenubarIcon bool `json:"hideMenubarIcon"`
	// RelaunchOpensMenu makes a second launch of the app open the menu bar menu,
	// as upstream's relaunchOpensMenu does for applicationShouldHandleReopen. With
	// it off, the relaunch opens the settings window, or the --config file when
	// there is no window (see relaunch.go). Upstream's default is false. It is
	// versioned-only.
	RelaunchOpensMenu bool `json:"relaunchOpensMenu"`
	// WasWelcomeDisplayed records that the first-launch welcome window has been
	// shown, as upstream's wasWelcomeDisplayed does. The listener shows it once,
	// when the menu bar listener had to wait for Accessibility access at launch and
	// has a --config file to save the choice to (see welcome.go). Upstream's default
	// is false. It is versioned-only.
	WasWelcomeDisplayed bool `json:"wasWelcomeDisplayed"`
	// LandscapeSnapAreas and PortraitSnapAreas are upstream's landscapeSnapAreas
	// and portraitSnapAreas maps, from each directional to a snap area. Nil means
	// unconfigured: upstream stores no value, so the default map applies after the
	// migration that snapAreaOptionsFor performs. A non-nil map is complete, as
	// upstream reads it: a directional it does not name does not snap, and an empty
	// map means nothing snaps. They are versioned-only.
	LandscapeSnapAreas map[directional]snapAreaConfig `json:"landscapeSnapAreas"`
	PortraitSnapAreas  map[directional]snapAreaConfig `json:"portraitSnapAreas"`
	// FootprintAlpha, FootprintBorderWidth and FootprintColor are upstream's
	// footprintAlpha, footprintBorderWidth and footprintColor, which style the
	// drag-snap preview. FootprintAlpha is the window alpha, from 0 to 1, and
	// FootprintBorderWidth is finite and non-negative. Upstream stores no value
	// for either until the user sets it, and its effective value depends on
	// footprintBlur, so a nil pointer is unset: see effectiveFootprintAlpha and
	// effectiveFootprintBorderWidth in footprint_presentation.go. A nil
	// FootprintColor is unset, which upstream fills black or white (see
	// footprintFills). The fill's own alpha is not used, since upstream tints it.
	// They are versioned-only.
	FootprintAlpha       *float64        `json:"footprintAlpha"`
	FootprintBorderWidth *float64        `json:"footprintBorderWidth"`
	FootprintColor       *footprintColor `json:"footprintColor"`
	// FootprintFade is upstream's footprintFade, which fades the drag-snap
	// preview in and out. It defaults to true, and upstream's notSet reads as
	// true too. FootprintBlur is footprintBlur, which draws the preview as a
	// blurred material instead of a flat fill, and it defaults to false.
	// BlurAppearance is blurAppearance: 0 (system, the default), 1 (light) or 2
	// (dark), which set the material's appearance. They are versioned-only.
	FootprintFade  bool `json:"footprintFade"`
	FootprintBlur  bool `json:"footprintBlur"`
	BlurAppearance int  `json:"blurAppearance"`
	// SystemWideMouseDown is upstream's systemWideMouseDown, which chooses the
	// system-wide Accessibility lookup for the window under a mouse-down before the
	// window-server lookup. Nil is notSet, which upstream's OptionalBoolDefault
	// reads as "decide by the frontmost application through
	// SystemWideMouseDownApps"; a value is explicit. The versioned document omits
	// the key when notSet, and Rectangle import and export write 0 for it. It is
	// versioned-only.
	SystemWideMouseDown *bool `json:"systemWideMouseDown"`
	// SystemWideMouseDownApps is upstream's systemWideMouseDownApps: the bundle
	// identifiers whose windows are looked up system-wide when SystemWideMouseDown
	// is notSet. It defaults to upstream's two identifiers. It is versioned-only.
	SystemWideMouseDownApps []string `json:"systemWideMouseDownApps"`
	// ExperimentalWindowAnimations is upstream's experimentalWindowAnimations. When
	// on, placements the listener makes glide to their target through the window
	// animator (window_animator.go) instead of being written at once. It is off by
	// default, and animation stays off while cooperative corner resize, Reduce
	// Motion, VoiceOver or Switch Control is on, as upstream's WindowAnimator.enabled
	// does. It is versioned-only.
	ExperimentalWindowAnimations bool `json:"experimentalWindowAnimations"`
	// FootprintAnimationDurationMultiplier is upstream's footprintAnimationDurationMultiplier,
	// which scales the duration of the drag-snap preview's geometry animation. It is
	// finite and non-negative. Zero disables the animation and 0.75 uses the
	// standard preview duration. It is versioned-only.
	FootprintAnimationDurationMultiplier float64 `json:"footprintAnimationDurationMultiplier"`
	// DirectAnimationNativeResizeApps is upstream's directAnimationNativeResizeApps: the
	// bundle identifiers of applications that apply their own resize, such as IINA, which
	// the animator resizes once and then aligns. It defaults to upstream's set and may be
	// empty. It is versioned-only.
	DirectAnimationNativeResizeApps []string `json:"directAnimationNativeResizeApps"`
}

// footprintColor is upstream's CodableColor: the fill's red, green, blue and
// alpha components, each from 0 to 1.
type footprintColor struct {
	Red   float64 `json:"red"`
	Green float64 `json:"green"`
	Blue  float64 `json:"blue"`
	Alpha float64 `json:"alpha"`
}

// blurAppearance values, as upstream's BlurAppearance raw values.
const (
	blurAppearanceSystem = 0
	blurAppearanceLight  = 1
	blurAppearanceDark   = 2
)

// defaultTodoSidebarWidth is upstream's todoSidebarWidth default, in pixels.
const defaultTodoSidebarWidth = 400

// Upstream's snap-edge defaults, in points, from Config/Defaults.swift.
const (
	defaultSnapEdgeMargin         = 5
	defaultCornerSnapAreaSize     = 20
	defaultShortEdgeSnapAreaSize  = 145
	deviceIndependentModifierMask = 0xffff0000 // NSEventModifierFlagDeviceIndependentFlagsMask
)

// DefaultSettings is the single source of defaults for legacy and versioned
// settings documents, as well as the listener's built-in configuration.
func DefaultSettings() SettingsSnapshot {
	return SettingsSnapshot{
		Shortcuts:                       []Shortcut{{"Left", []string{"Control", "Option"}, "left-half", nil}, {"Right", []string{"Control", "Option"}, "right-half", nil}, {"Return", []string{"Control", "Option"}, "maximize", nil}},
		ShortcutPreset:                  shortcutPresetGo,
		SubsequentExecutionMode:         SubsequentNone,
		SelectedCycleSizes:              defaultCycleSizeBits,
		SpecifiedWidth:                  1680,
		SpecifiedHeight:                 1050,
		WidthStepSize:                   resizeWidthStep,
		CascadeAllDeltaSize:             defaultCascadeDelta,
		HorizontalSplitRatio:            defaultSplitPercent,
		VerticalSplitRatio:              defaultSplitPercent,
		MinimumWindowWidth:              defaultMinimumWindowFraction,
		MinimumWindowHeight:             defaultMinimumWindowFraction,
		CurtainChangeSize:               true,
		StageSize:                       defaultStageSize,
		DragFromStage:                   true,
		CenteredDirectionalMove:         true,
		AutoMaximize:                    true,
		IgnoreShortcutsInMissionControl: true,
		ApplyGapsToMaximize:             true,
		ApplyGapsToMaximizeHeight:       true,
		ScreenEdgeGapTopNotch:           -1,
		ScreensOrderedByX:               screenOrderingYThenMinX,
		MoveFixedSizeToEdge:             int(defaultEdgeAlignment),
		EnhancedUI:                      int(enhancedUIAutomatic),
		TileRowsMaxWindows:              defaultTileMaxWindows,
		TileColumnsMaxWindows:           defaultTileMaxWindows,
		DisabledApps:                    []string{},
		DoubleClickTitleBarRestore:      true,
		DoubleClickTitleBarIgnoredApps:  []string{},
		DoubleClickToolBarIgnoredApps:   []string{"epp.package.java"},
		CyclingOverlapOffsetSize:        defaultCyclingOverlapOffsetSize,
		CyclingOverlapMaxCascade:        defaultCyclingOverlapMaxCascade,
		TodoSidebarWidth:                defaultTodoSidebarWidth,
		TodoSidebarWidthUnit:            todoWidthPixels,
		TodoSidebarSide:                 todoSideRight,
		TodoToggleShortcut:              &Shortcut{Key: "B", Modifiers: []string{"Control", "Option"}},
		TodoReflowShortcut:              &Shortcut{Key: "N", Modifiers: []string{"Control", "Option"}},
		WindowSnapping:                  true,
		MissionControlDragging:          true,
		MissionControlDraggingAllowedOffscreenDistance: 25,
		MissionControlDraggingDisallowedDuration:       250,
		SnapEdgeMarginTop:                              defaultSnapEdgeMargin,
		SnapEdgeMarginBottom:                           defaultSnapEdgeMargin,
		SnapEdgeMarginLeft:                             defaultSnapEdgeMargin,
		SnapEdgeMarginRight:                            defaultSnapEdgeMargin,
		CornerSnapAreaSize:                             defaultCornerSnapAreaSize,
		ShortEdgeSnapAreaSize:                          defaultShortEdgeSnapAreaSize,
		UnsnapRestore:                                  true,
		UnsnapRestoreFromSizeChange:                    true,
		IgnoreDragSnapToo:                              true,
		FullIgnoreBundleIds:                            defaultFullIgnoreBundleIds(),
		ObtainWindowOnClick:                            true,
		FootprintFade:                                  true,
		BlurAppearance:                                 blurAppearanceSystem,
		SystemWideMouseDownApps:                        defaultSystemWideMouseDownApps(),
		DirectAnimationNativeResizeApps:                defaultDirectAnimationNativeResizeApps(),
	}
}

// defaultDirectAnimationNativeResizeApps is upstream's directAnimationNativeResizeApps
// default. Each call returns a new slice.
func defaultDirectAnimationNativeResizeApps() []string {
	return []string{"com.colliderli.iina"}
}

// defaultSystemWideMouseDownApps is upstream's systemWideMouseDownApps default. It
// is a set, so it is kept in the sorted order that Rectangle stores it in, which
// makes an export and import round trip exact. Each call returns a new slice.
func defaultSystemWideMouseDownApps() []string {
	return []string{"com.microsoft.teams2", "org.languagetool.desktop"}
}

// defaultFullIgnoreBundleIds is upstream's fullIgnoreBundleIds default, in
// upstream's order. Each call returns a new slice.
func defaultFullIgnoreBundleIds() []string {
	return []string{
		"com.install4j",
		"com.mathworks.matlab",
		"com.live2d.cubism.CECubismEditorApp",
		"com.aquafold.datastudio.DataStudio",
		"com.adobe.illustrator",
		"com.adobe.AfterEffects",
	}
}

// defaultCyclingOverlapOffsetSize and defaultCyclingOverlapMaxCascade are
// upstream's cyclingOverlapOffsetSize and cyclingOverlapMaxCascade defaults.
const (
	defaultCyclingOverlapOffsetSize = 11
	defaultCyclingOverlapMaxCascade = 1
)

type settingsDocument struct {
	Version                          json.RawMessage `json:"version"`
	Shortcuts                        json.RawMessage `json:"shortcuts"`
	ShortcutPreset                   json.RawMessage `json:"shortcutPreset"`
	AllowAnyShortcut                 json.RawMessage `json:"allowAnyShortcut"`
	RepeatedMaximizeRestoresPrevious json.RawMessage `json:"repeatedMaximizeRestoresPrevious"`
	SubsequentExecutionMode          json.RawMessage `json:"subsequentExecutionMode"`
	SpecifiedWidth                   json.RawMessage `json:"specifiedWidth"`
	SpecifiedHeight                  json.RawMessage `json:"specifiedHeight"`
	AlmostMaximizeWidth              json.RawMessage `json:"almostMaximizeWidth"`
	AlmostMaximizeHeight             json.RawMessage `json:"almostMaximizeHeight"`
	SizeOffset                       json.RawMessage `json:"sizeOffset"`
	WidthStepSize                    json.RawMessage `json:"widthStepSize"`
	CascadeAllDeltaSize              json.RawMessage `json:"cascadeAllDeltaSize"`
	HorizontalSplitRatio             json.RawMessage `json:"horizontalSplitRatio"`
	VerticalSplitRatio               json.RawMessage `json:"verticalSplitRatio"`
	MinimumWindowWidth               json.RawMessage `json:"minimumWindowWidth"`
	MinimumWindowHeight              json.RawMessage `json:"minimumWindowHeight"`
	CurtainChangeSize                json.RawMessage `json:"curtainChangeSize"`
	SmallerShrinksMaximizedHeight    json.RawMessage `json:"smallerShrinksMaximizedHeight"`
	CenteredDirectionalMove          json.RawMessage `json:"centeredDirectionalMove"`
	ResizeOnDirectionalMove          json.RawMessage `json:"resizeOnDirectionalMove"`
	CenterHalfCycles                 json.RawMessage `json:"centerHalfCycles"`
	SelectedCycleSizes               json.RawMessage `json:"selectedCycleSizes"`
	ThirdsAndFourthsAcrossDisplays   json.RawMessage `json:"thirdsAndFourthsAcrossDisplays"`
	VerticalSixthsCycleTwelfths      json.RawMessage `json:"verticalSixthsCycleTwelfths"`
	HalvesPreserveOtherAxisSize      json.RawMessage `json:"halvesPreserveOtherAxisSize"`
	CornerCycleExpansionAxis         json.RawMessage `json:"cornerCycleExpansionAxis"`
	CooperativeCornerResize          json.RawMessage `json:"cooperativeCornerResize"`
	TraverseSingleScreen             json.RawMessage `json:"traverseSingleScreen"`
	AttemptMatchOnNextPrevDisplay    json.RawMessage `json:"attemptMatchOnNextPrevDisplay"`
	CenterAcrossDisplays             json.RawMessage `json:"centerAcrossDisplays"`
	UseCursorScreenDetection         json.RawMessage `json:"useCursorScreenDetection"`
	MoveCursor                       json.RawMessage `json:"moveCursor"`
	MoveCursorAcrossDisplays         json.RawMessage `json:"moveCursorAcrossDisplays"`
	IgnoreShortcutsInMissionControl  json.RawMessage `json:"ignoreShortcutsInMissionControl"`
	AutoMaximize                     json.RawMessage `json:"autoMaximize"`
	CombinedDisplayMode              json.RawMessage `json:"combinedDisplayMode"`
	ScreensOrderedByX                json.RawMessage `json:"screensOrderedByX"`
	MoveFixedSizeToEdge              json.RawMessage `json:"moveFixedSizeToEdge"`
	EnhancedUI                       json.RawMessage `json:"enhancedUI"`
	TileRowsMaxWindows               json.RawMessage `json:"tileRowsMaxWindows"`
	TileColumnsMaxWindows            json.RawMessage `json:"tileColumnsMaxWindows"`
	ScreenEdgeGapTop                 json.RawMessage `json:"screenEdgeGapTop"`
	ScreenEdgeGapBottom              json.RawMessage `json:"screenEdgeGapBottom"`
	ScreenEdgeGapLeft                json.RawMessage `json:"screenEdgeGapLeft"`
	ScreenEdgeGapRight               json.RawMessage `json:"screenEdgeGapRight"`
	ScreenEdgeGapsOnMainScreenOnly   json.RawMessage `json:"screenEdgeGapsOnMainScreenOnly"`
	ScreenEdgeGapTopNotch            json.RawMessage `json:"screenEdgeGapTopNotch"`
	IgnoreMenuBar                    json.RawMessage `json:"ignoreMenuBar"`
	StageSize                        json.RawMessage `json:"stageSize"`
	AlwaysAccountForStage            json.RawMessage `json:"alwaysAccountForStage"`
	DragFromStage                    json.RawMessage `json:"dragFromStage"`
	GapSize                          json.RawMessage `json:"gapSize"`
	SkipGapTopEdge                   json.RawMessage `json:"skipGapTopEdge"`
	ApplyGapsToMaximize              json.RawMessage `json:"applyGapsToMaximize"`
	ApplyGapsToMaximizeHeight        json.RawMessage `json:"applyGapsToMaximizeHeight"`
	DisabledApps                     json.RawMessage `json:"disabledApps"`
	DoubleClickTitleBar              json.RawMessage `json:"doubleClickTitleBar"`
	DoubleClickTitleBarRestore       json.RawMessage `json:"doubleClickTitleBarRestore"`
	DoubleClickTitleBarIgnoredApps   json.RawMessage `json:"doubleClickTitleBarIgnoredApps"`
	DoubleClickToolBarIgnoredApps    json.RawMessage `json:"doubleClickToolBarIgnoredApps"`
	GreenButtonOverride              json.RawMessage `json:"greenButtonOverride"`

	MouseButtonShortcutsUseWindowUnderCursor json.RawMessage `json:"mouseButtonShortcutsUseWindowUnderCursor"`

	NewWindowAction                                json.RawMessage `json:"newWindowAction"`
	CyclingOverlapOffsetSize                       json.RawMessage `json:"cyclingOverlapOffsetSize"`
	CyclingOverlapMaxCascade                       json.RawMessage `json:"cyclingOverlapMaxCascade"`
	StackSameSizeOnly                              json.RawMessage `json:"stackSameSizeOnly"`
	StackBadge                                     json.RawMessage `json:"stackBadge"`
	ToggleStackBadge                               json.RawMessage `json:"toggleStackBadge"`
	ShowMinimumWindowSizeWarning                   json.RawMessage `json:"showMinimumWindowSizeWarning"`
	CyclingOverlapOffset                           json.RawMessage `json:"cyclingOverlapOffset"`
	Todo                                           json.RawMessage `json:"todo"`
	TodoMode                                       json.RawMessage `json:"todoMode"`
	TodoApplication                                json.RawMessage `json:"todoApplication"`
	TodoSidebarWidth                               json.RawMessage `json:"todoSidebarWidth"`
	TodoSidebarWidthUnit                           json.RawMessage `json:"todoSidebarWidthUnit"`
	TodoSidebarSide                                json.RawMessage `json:"todoSidebarSide"`
	ToggleTodo                                     json.RawMessage `json:"toggleTodo"`
	ReflowTodo                                     json.RawMessage `json:"reflowTodo"`
	WindowSnapping                                 json.RawMessage `json:"windowSnapping"`
	SnapEdgeMarginTop                              json.RawMessage `json:"snapEdgeMarginTop"`
	SnapEdgeMarginBottom                           json.RawMessage `json:"snapEdgeMarginBottom"`
	SnapEdgeMarginLeft                             json.RawMessage `json:"snapEdgeMarginLeft"`
	SnapEdgeMarginRight                            json.RawMessage `json:"snapEdgeMarginRight"`
	CornerSnapAreaSize                             json.RawMessage `json:"cornerSnapAreaSize"`
	ShortEdgeSnapAreaSize                          json.RawMessage `json:"shortEdgeSnapAreaSize"`
	SnapBeforeReachingEdges                        json.RawMessage `json:"snapBeforeReachingEdges"`
	IgnoredSnapAreas                               json.RawMessage `json:"ignoredSnapAreas"`
	MissionControlDragging                         json.RawMessage `json:"missionControlDragging"`
	MissionControlDraggingAllowedOffscreenDistance json.RawMessage `json:"missionControlDraggingAllowedOffscreenDistance"`
	MissionControlDraggingDisallowedDuration       json.RawMessage `json:"missionControlDraggingDisallowedDuration"`
	SixthsSnapArea                                 json.RawMessage `json:"sixthsSnapArea"`
	SnapModifiers                                  json.RawMessage `json:"snapModifiers"`
	UnsnapRestore                                  json.RawMessage `json:"unsnapRestore"`
	UnsnapRestoreFromSizeChange                    json.RawMessage `json:"unsnapRestoreFromSizeChange"`
	IgnoreDragSnapToo                              json.RawMessage `json:"ignoreDragSnapToo"`
	FullIgnoreBundleIds                            json.RawMessage `json:"fullIgnoreBundleIds"`
	ObtainWindowOnClick                            json.RawMessage `json:"obtainWindowOnClick"`
	HapticFeedbackOnSnap                           json.RawMessage `json:"hapticFeedbackOnSnap"`
	ShowAllActionsInMenu                           json.RawMessage `json:"showAllActionsInMenu"`
	ShowAdditionalSizesInMenu                      json.RawMessage `json:"showAdditionalSizesInMenu"`
	LaunchOnLogin                                  json.RawMessage `json:"launchOnLogin"`
	HideMenubarIcon                                json.RawMessage `json:"hideMenubarIcon"`
	RelaunchOpensMenu                              json.RawMessage `json:"relaunchOpensMenu"`
	WasWelcomeDisplayed                            json.RawMessage `json:"wasWelcomeDisplayed"`
	LandscapeSnapAreas                             json.RawMessage `json:"landscapeSnapAreas"`
	PortraitSnapAreas                              json.RawMessage `json:"portraitSnapAreas"`
	FootprintAlpha                                 json.RawMessage `json:"footprintAlpha"`
	FootprintBorderWidth                           json.RawMessage `json:"footprintBorderWidth"`
	FootprintColor                                 json.RawMessage `json:"footprintColor"`
	FootprintFade                                  json.RawMessage `json:"footprintFade"`
	FootprintBlur                                  json.RawMessage `json:"footprintBlur"`
	BlurAppearance                                 json.RawMessage `json:"blurAppearance"`
	SystemWideMouseDown                            json.RawMessage `json:"systemWideMouseDown"`
	SystemWideMouseDownApps                        json.RawMessage `json:"systemWideMouseDownApps"`
	ExperimentalWindowAnimations                   json.RawMessage `json:"experimentalWindowAnimations"`
	FootprintAnimationDurationMultiplier           json.RawMessage `json:"footprintAnimationDurationMultiplier"`
	DirectAnimationNativeResizeApps                json.RawMessage `json:"directAnimationNativeResizeApps"`
}

type legacySettingsValues struct {
	Shortcuts                        json.RawMessage `json:"shortcuts"`
	RepeatedMaximizeRestoresPrevious bool            `json:"repeatedMaximizeRestoresPrevious,omitempty"`
	SubsequentExecutionMode          string          `json:"subsequentExecutionMode,omitempty"`
}

// DecodeSettings accepts the historic listener JSON shape and the flat,
// versioned settings shape. Omitting version selects legacy compatibility.
func DecodeSettings(r io.Reader) (SettingsSnapshot, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return SettingsSnapshot{}, fmt.Errorf("read settings: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var doc settingsDocument
	if err := dec.Decode(&doc); err != nil {
		return SettingsSnapshot{}, fmt.Errorf("decode settings: %w", err)
	}
	if err := ensureJSONEOF(dec); err != nil {
		return SettingsSnapshot{}, err
	}
	if len(doc.Version) == 0 {
		return decodeLegacySettings(data)
	}
	return decodeVersionedSettings(doc)
}

func decodeVersionedSettings(doc settingsDocument) (SettingsSnapshot, error) {
	if bytes.Equal(bytes.TrimSpace(doc.Version), []byte("null")) {
		return SettingsSnapshot{}, fmt.Errorf("settings version is required")
	}
	var version int
	if err := json.Unmarshal(doc.Version, &version); err != nil {
		return SettingsSnapshot{}, fmt.Errorf("invalid settings version: %w", err)
	}
	if version != CurrentSettingsVersion {
		return SettingsSnapshot{}, fmt.Errorf("unsupported settings version %d", version)
	}
	settings := DefaultSettings()
	if err := decodeSettingsShortcuts(doc, &settings); err != nil {
		return SettingsSnapshot{}, err
	}
	values := reflect.ValueOf(doc)
	index := jsonFieldIndex(values.Type())
	for _, k := range settingsKeys {
		raw := values.Field(index[k.key]).Interface().(json.RawMessage)
		if k.manual || len(raw) == 0 {
			continue
		}
		var err error
		if k.decode != nil {
			err = k.decode(&settings, raw)
		} else {
			err = decodeSettingsField(k.key, raw, settingsField(&settings, k.key))
		}
		if err != nil {
			return SettingsSnapshot{}, err
		}
	}
	return validateSettings(settings)
}

// decodeFootprintColor requires an object with red, green, blue and alpha, each
// a number, and no other member. Explicit null is rejected, and omitting the key
// leaves the footprint color unset. Ranges are checked by validateSettings.
func decodeFootprintColor(name string, raw json.RawMessage) (*footprintColor, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, fmt.Errorf("%s must be an object", name)
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw, &members); err != nil || members == nil {
		return nil, fmt.Errorf("%s must be an object with red, green, blue and alpha", name)
	}
	for _, key := range sortedRawKeys(members) {
		switch key {
		case "red", "green", "blue", "alpha":
		default:
			return nil, fmt.Errorf("%s: %q is not a color component; use red, green, blue and alpha", name, key)
		}
	}
	var color footprintColor
	for _, component := range []struct {
		name  string
		field *float64
	}{
		{"red", &color.Red},
		{"green", &color.Green},
		{"blue", &color.Blue},
		{"alpha", &color.Alpha},
	} {
		member, ok := members[component.name]
		if !ok {
			return nil, fmt.Errorf("%s.%s is required", name, component.name)
		}
		value, err := decodeNumber(name+"."+component.name, member)
		if err != nil {
			return nil, err
		}
		*component.field = value
	}
	return &color, nil
}

// decodeBundleIDList requires a JSON array of strings. Explicit null is rejected;
// omitting the key selects the default. Entries are checked by validateBundleIDList.
func decodeBundleIDList(name string, raw json.RawMessage) ([]string, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, fmt.Errorf("%s must be an array of bundle identifiers", name)
	}
	var ids []string
	if err := json.Unmarshal(raw, &ids); err != nil {
		return nil, fmt.Errorf("invalid %s: %w", name, err)
	}
	if ids == nil {
		ids = []string{}
	}
	return ids, nil
}

// validateFinite rejects NaN and infinite values, naming the key.
func validateFinite(name string, value float64) error {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return fmt.Errorf("%s must be a finite number", name)
	}
	return nil
}

// validateLength rejects non-finite and negative values, naming the key.
func validateLength(name string, value float64) error {
	if err := validateFinite(name, value); err != nil {
		return err
	}
	if value < 0 {
		return fmt.Errorf("%s must not be negative", name)
	}
	return nil
}

// validateBundleIDKeys checks the bundle identifier lists held by keys, in
// order, and replaces each with its copy.
func validateBundleIDKeys(settings *SettingsSnapshot, keys ...string) error {
	for _, key := range keys {
		ids := settingsField(settings, key).(*[]string)
		valid, err := validateBundleIDList(key, *ids)
		if err != nil {
			return err
		}
		*ids = valid
	}
	return nil
}

// validateBundleIDList rejects empty entries, entries with surrounding white
// space and duplicates, naming the key in each message. It returns a copy.
func validateBundleIDList(name string, ids []string) ([]string, error) {
	seen := make(map[string]bool, len(ids))
	for _, bundleID := range ids {
		if !validBundleID(bundleID) {
			return nil, fmt.Errorf("%s entries must be non-empty bundle identifiers without surrounding whitespace", name)
		}
		if seen[bundleID] {
			return nil, fmt.Errorf("%s contains duplicate bundle identifier %q", name, bundleID)
		}
		seen[bundleID] = true
	}
	return append([]string{}, ids...), nil
}

// validBundleID is the bundle identifier rule shared by every bundle identifier
// setting: non-empty, with no surrounding white space.
func validBundleID(bundleID string) bool {
	return bundleID != "" && utf8.ValidString(bundleID) && strings.TrimSpace(bundleID) == bundleID
}

// decodeBool requires a JSON boolean. Explicit null is rejected; omitting the
// key selects the default.
func decodeBool(name string, raw json.RawMessage) (bool, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return false, fmt.Errorf("%s must be a boolean", name)
	}
	var value bool
	if err := json.Unmarshal(raw, &value); err != nil {
		return false, fmt.Errorf("invalid %s: %w", name, err)
	}
	return value, nil
}

// defaultTileMaxWindows is the default tileRowsMaxWindows and
// tileColumnsMaxWindows value, as upstream's PositiveIntDefault.
const defaultTileMaxWindows = 3

// decodePositiveInt requires a JSON integer. Explicit null, fractions and other
// non-integer values are rejected naming the key; omitting the key selects the default.
func decodePositiveInt(name string, raw json.RawMessage) (int, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return 0, fmt.Errorf("%s must be an integer", name)
	}
	var value int
	if err := json.Unmarshal(raw, &value); err != nil {
		return 0, fmt.Errorf("invalid %s: %w", name, err)
	}
	return value, nil
}

// decodeNumber requires a JSON number. Explicit null is rejected,
// matching the other versioned scalar fields; omitting the key selects the default.
func decodeNumber(name string, raw json.RawMessage) (float64, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return 0, fmt.Errorf("%s must be a number", name)
	}
	var value float64
	if err := json.Unmarshal(raw, &value); err != nil {
		return 0, fmt.Errorf("invalid %s: %w", name, err)
	}
	return value, nil
}

func decodeLegacySettings(data []byte) (SettingsSnapshot, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var values legacySettingsValues
	if err := dec.Decode(&values); err != nil {
		return SettingsSnapshot{}, fmt.Errorf("decode shortcut config: %w", err)
	}
	if err := ensureJSONEOF(dec); err != nil {
		return SettingsSnapshot{}, err
	}
	settings := DefaultSettings()
	if len(values.Shortcuts) > 0 {
		shortcuts, err := decodeShortcutList(values.Shortcuts, false)
		if err != nil {
			return SettingsSnapshot{}, err
		}
		settings.Shortcuts = shortcuts
	}
	// Typed Go JSON decoding preserves historic behavior: explicit null scalar
	// values act like omitted values, and an empty mode selects the default.
	settings.RepeatedMaximizeRestoresPrevious = values.RepeatedMaximizeRestoresPrevious
	if values.SubsequentExecutionMode != "" {
		settings.SubsequentExecutionMode = SubsequentExecutionMode(values.SubsequentExecutionMode)
	}
	return validateSettings(settings)
}

func decodeShortcutList(raw json.RawMessage, strict bool) ([]Shortcut, error) {
	var shortcuts []Shortcut
	var err error
	if strict {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		err = dec.Decode(&shortcuts)
		if err == nil {
			err = ensureJSONEOF(dec)
		}
	} else {
		err = json.Unmarshal(raw, &shortcuts)
	}
	if err != nil {
		return nil, fmt.Errorf("decode shortcut list: %w", err)
	}
	if shortcuts == nil {
		return nil, fmt.Errorf("shortcut list must be an array")
	}
	var entries []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("decode shortcut list: %w", err)
	}
	for i, entry := range entries {
		var hasAction, hasActions bool
		for key, value := range entry {
			if strings.EqualFold(key, "action") {
				hasAction = true
				if strict && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
					return nil, fmt.Errorf("shortcut %d: action must not be null", i+1)
				}
			}
			if strings.EqualFold(key, "actions") {
				hasActions = true
				if !strict {
					return nil, fmt.Errorf("shortcut %d: action groups require versioned settings", i+1)
				}
				if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
					return nil, fmt.Errorf("shortcut %d: actions must not be null", i+1)
				}
			}
		}
		if strict && hasAction == hasActions {
			return nil, fmt.Errorf("shortcut %d: exactly one of action or actions is required", i+1)
		}
	}
	return shortcuts, nil
}

func ensureJSONEOF(dec *json.Decoder) error {
	var extra any
	if err := dec.Decode(&extra); err == io.EOF {
		return nil
	} else if err != nil {
		return fmt.Errorf("decode settings: %w", err)
	}
	return fmt.Errorf("decode settings: multiple JSON values")
}

func validateSettings(settings SettingsSnapshot) (SettingsSnapshot, error) {
	if settings.ShortcutPreset == "" {
		settings.ShortcutPreset = shortcutPresetGo
	}
	if _, err := shortcutPresetShortcuts(settings.ShortcutPreset); err != nil {
		return SettingsSnapshot{}, err
	}
	if settings.SelectedCycleSizes < 0 || settings.SelectedCycleSizes & ^validCycleSizeBits != 0 {
		return SettingsSnapshot{}, fmt.Errorf("selectedCycleSizes must use only non-negative bits 0 through 4")
	}
	switch settings.ScreensOrderedByX {
	case screenOrderingMidX, screenOrderingMinX, screenOrderingYThenMinX:
	default:
		return SettingsSnapshot{}, fmt.Errorf("screensOrderedByX must be one of 1 (midX), 2 (minX), or 3 (yThenMinX); got %d", settings.ScreensOrderedByX)
	}
	// Zero selects the default, as upstream's IntEnumDefault does for a missing value.
	if settings.MoveFixedSizeToEdge == 0 {
		settings.MoveFixedSizeToEdge = int(defaultEdgeAlignment)
	}
	switch edgeAlignment(settings.MoveFixedSizeToEdge) {
	case edgeAlignmentEdgesAndCorners, edgeAlignmentCorners, edgeAlignmentCentered, edgeAlignmentLeadingCorner:
	default:
		return SettingsSnapshot{}, fmt.Errorf("moveFixedSizeToEdge must be one of 1 (edgesAndCorners), 2 (corners), 3 (centered), or 4 (leadingCorner); got %d", settings.MoveFixedSizeToEdge)
	}
	// Zero selects the default, as for moveFixedSizeToEdge. Upstream's IntEnumDefault
	// falls back to disableEnable for a stored value it does not know, so an unknown
	// value is rejected here instead, as screensOrderedByX is.
	if settings.EnhancedUI == 0 {
		settings.EnhancedUI = int(enhancedUIAutomatic)
	}
	switch enhancedUIMode(settings.EnhancedUI) {
	case enhancedUIDisableEnable, enhancedUIDisableOnly, enhancedUIFrontmostDisable, enhancedUIAutomatic:
	default:
		return SettingsSnapshot{}, fmt.Errorf("enhancedUI must be one of 1 (disableEnable), 2 (disableOnly), 3 (frontmostDisable), or 4 (automatic); got %d", settings.EnhancedUI)
	}
	// As upstream's PositiveIntDefault, values below 1 are raised to 1.
	settings.TileRowsMaxWindows = max(1, settings.TileRowsMaxWindows)
	settings.TileColumnsMaxWindows = max(1, settings.TileColumnsMaxWindows)
	// Deliberate difference from upstream, which falls back to horizontal for an
	// unknown value: unknown values are rejected here, like screensOrderedByX.
	switch settings.CornerCycleExpansionAxis {
	case cornerCycleExpansionHorizontal, cornerCycleExpansionVertical, cornerCycleExpansionDisplayOrientation:
	default:
		return SettingsSnapshot{}, fmt.Errorf("cornerCycleExpansionAxis must be 0 (horizontal), 1 (vertical) or 2 (display orientation); got %d", settings.CornerCycleExpansionAxis)
	}
	// An empty value means no Todo application; anything else must be a bundle identifier.
	if settings.TodoApplication != "" && !validBundleID(settings.TodoApplication) {
		return SettingsSnapshot{}, fmt.Errorf("todoApplication must be empty or a bundle identifier without surrounding whitespace")
	}
	if err := validateLength("todoSidebarWidth", settings.TodoSidebarWidth); err != nil {
		return SettingsSnapshot{}, err
	}
	// Zero selects the default, as upstream's IntEnumDefault falls back to its
	// default for a stored value that is not an upstream raw value.
	if settings.TodoSidebarWidthUnit == 0 {
		settings.TodoSidebarWidthUnit = todoWidthPixels
	}
	switch settings.TodoSidebarWidthUnit {
	case todoWidthPixels, todoWidthPercent:
	default:
		return SettingsSnapshot{}, fmt.Errorf("todoSidebarWidthUnit must be one of 1 (pixels) or 2 (percent); got %d", settings.TodoSidebarWidthUnit)
	}
	if settings.TodoSidebarSide == 0 {
		settings.TodoSidebarSide = todoSideRight
	}
	switch settings.TodoSidebarSide {
	case todoSideRight, todoSideLeft:
	default:
		return SettingsSnapshot{}, fmt.Errorf("todoSidebarSide must be one of 1 (right) or 2 (left); got %d", settings.TodoSidebarSide)
	}
	for _, key := range []string{"toggleTodo", "reflowTodo", "toggleStackBadge"} {
		shortcut := settingsField(&settings, key).(**Shortcut)
		valid, err := validateTodoShortcut(key, *shortcut, settings.AllowAnyShortcut)
		if err != nil {
			return SettingsSnapshot{}, err
		}
		*shortcut = valid
	}
	for _, key := range []string{"snapEdgeMarginTop", "snapEdgeMarginBottom", "snapEdgeMarginLeft", "snapEdgeMarginRight",
		"cornerSnapAreaSize", "shortEdgeSnapAreaSize", "snapBeforeReachingEdges", "missionControlDraggingAllowedOffscreenDistance"} {
		if err := validateLength(key, *settingsField(&settings, key).(*float64)); err != nil {
			return SettingsSnapshot{}, err
		}
	}
	if settings.MissionControlDraggingDisallowedDuration < 0 {
		return SettingsSnapshot{}, fmt.Errorf("missionControlDraggingDisallowedDuration must not be negative; got %d", settings.MissionControlDraggingDisallowedDuration)
	}
	// NaN fails both comparisons, so it is rejected with the out-of-range values.
	// A nil pointer is unset and is not checked.
	if settings.FootprintAlpha != nil && !(*settings.FootprintAlpha >= 0 && *settings.FootprintAlpha <= 1) {
		return SettingsSnapshot{}, fmt.Errorf("footprintAlpha must be a number from 0 to 1; got %v", *settings.FootprintAlpha)
	}
	if border := settings.FootprintBorderWidth; border != nil {
		if err := validateLength("footprintBorderWidth", *border); err != nil {
			return SettingsSnapshot{}, err
		}
	}
	switch settings.BlurAppearance {
	case blurAppearanceSystem, blurAppearanceLight, blurAppearanceDark:
	default:
		return SettingsSnapshot{}, fmt.Errorf("blurAppearance must be one of 0 (system), 1 (light), or 2 (dark); got %d", settings.BlurAppearance)
	}
	if settings.FootprintColor != nil {
		for _, component := range []struct {
			name  string
			value float64
		}{
			{"red", settings.FootprintColor.Red},
			{"green", settings.FootprintColor.Green},
			{"blue", settings.FootprintColor.Blue},
			{"alpha", settings.FootprintColor.Alpha},
		} {
			if !(component.value >= 0 && component.value <= 1) {
				return SettingsSnapshot{}, fmt.Errorf("footprintColor.%s must be a number from 0 to 1; got %v", component.name, component.value)
			}
		}
	}
	// Only the twelve snap areas named by snapAreaOption may be ignored.
	if settings.IgnoredSnapAreas < 0 || snapAreaOption(settings.IgnoredSnapAreas)&^allSnapAreaOptions != 0 {
		return SettingsSnapshot{}, fmt.Errorf("ignoredSnapAreas must be a bitmask of the twelve snap areas (bits 0 through 11); got %d", settings.IgnoredSnapAreas)
	}
	// Zero means no modifiers are required. Otherwise the flags must be a subset
	// of the device-independent mask, which is how upstream compares them.
	if settings.SnapModifiers < 0 || settings.SnapModifiers&^deviceIndependentModifierMask != 0 {
		return SettingsSnapshot{}, fmt.Errorf("snapModifiers must be zero or device-independent modifier flags within 0x%x; got %d", deviceIndependentModifierMask, settings.SnapModifiers)
	}
	for _, area := range []struct {
		key         string
		orientation displayOrientation
	}{{"landscapeSnapAreas", orientationLandscape}, {"portraitSnapAreas", orientationPortrait}} {
		areas := settingsField(&settings, area.key).(*map[directional]snapAreaConfig)
		valid, err := validateSnapAreaMap(area.key, *areas, area.orientation)
		if err != nil {
			return SettingsSnapshot{}, err
		}
		*areas = valid
	}
	if err := validateBundleIDKeys(&settings, "disabledApps"); err != nil {
		return SettingsSnapshot{}, err
	}
	// An alias is stored under its canonical name, which the Rectangle export needs.
	if name := settings.DoubleClickTitleBar; name != "" && name != "restore" {
		def, ok := LookupAction(name)
		if !ok {
			return SettingsSnapshot{}, fmt.Errorf("doubleClickTitleBar must be an action name or empty; unknown action %q", name)
		}
		settings.DoubleClickTitleBar = def.Name
	}
	if err := validateBundleIDKeys(&settings, "doubleClickTitleBarIgnoredApps", "fullIgnoreBundleIds",
		"systemWideMouseDownApps", "directAnimationNativeResizeApps", "doubleClickToolBarIgnoredApps"); err != nil {
		return SettingsSnapshot{}, err
	}
	if settings.SystemWideMouseDown != nil {
		value := *settings.SystemWideMouseDown
		settings.SystemWideMouseDown = &value
	}
	// An empty value turns the feature off; anything else must name a single-window
	// action, and is stored in its CLI form.
	if settings.NewWindowAction != "" {
		name, ok := newWindowActionName(settings.NewWindowAction)
		if !ok {
			return SettingsSnapshot{}, fmt.Errorf("newWindowAction must be a single-window action name or empty; unsupported value %q", settings.NewWindowAction)
		}
		settings.NewWindowAction = name
	}
	mode := settings.SubsequentExecutionMode
	switch mode {
	case SubsequentNone, SubsequentResize, SubsequentSwitchSides, SubsequentCycleMonitor, SubsequentResizeAndCycleQuadrants, SubsequentAcrossMonitor, SubsequentAcrossAndResize:
	default:
		return SettingsSnapshot{}, fmt.Errorf("unsupported subsequentExecutionMode %q", mode)
	}
	shortcuts, err := validateShortcuts(settings.Shortcuts)
	if err != nil {
		return SettingsSnapshot{}, err
	}
	if !settings.AllowAnyShortcut {
		if err := requireShortcutModifiers(shortcuts); err != nil {
			return SettingsSnapshot{}, err
		}
	}
	settings.Shortcuts = shortcuts
	for _, dim := range []struct {
		name  string
		value float64
	}{{"specifiedWidth", settings.SpecifiedWidth}, {"specifiedHeight", settings.SpecifiedHeight}} {
		if err := validateFinite(dim.name, dim.value); err != nil {
			return SettingsSnapshot{}, err
		}
		if dim.value <= 0 {
			return SettingsSnapshot{}, fmt.Errorf("%s must be greater than zero", dim.name)
		}
	}
	for _, key := range []string{"almostMaximizeWidth", "almostMaximizeHeight", "sizeOffset", "widthStepSize", "cascadeAllDeltaSize", "minimumWindowWidth", "minimumWindowHeight",
		"screenEdgeGapTop", "screenEdgeGapBottom", "screenEdgeGapLeft", "screenEdgeGapRight", "screenEdgeGapTopNotch",
		"gapSize", "cyclingOverlapOffsetSize", "stageSize", "footprintAnimationDurationMultiplier"} {
		if err := validateFinite(key, *settingsField(&settings, key).(*float64)); err != nil {
			return SettingsSnapshot{}, err
		}
	}
	// Deliberate difference from upstream: its settings UI clamps to at least 1,
	// but a negative step here would invert larger-width and smaller-width.
	if settings.WidthStepSize < 0 {
		return SettingsSnapshot{}, fmt.Errorf("widthStepSize must not be negative")
	}
	if settings.FootprintAnimationDurationMultiplier < 0 {
		return SettingsSnapshot{}, fmt.Errorf("footprintAnimationDurationMultiplier must not be negative")
	}
	if settings.CascadeAllDeltaSize < 0 {
		return SettingsSnapshot{}, fmt.Errorf("cascadeAllDeltaSize must not be negative")
	}
	if settings.StageSize < 0 {
		return SettingsSnapshot{}, fmt.Errorf("stageSize must not be negative")
	}
	for _, split := range []struct {
		name  string
		value float64
	}{{"horizontalSplitRatio", settings.HorizontalSplitRatio}, {"verticalSplitRatio", settings.VerticalSplitRatio}} {
		// Zero selects the default 50, as upstream's FloatDefault does.
		if split.value == 0 {
			continue
		}
		if math.IsNaN(split.value) || math.IsInf(split.value, 0) || split.value < 1 || split.value > 99 {
			return SettingsSnapshot{}, fmt.Errorf("%s must be 0 (default 50) or a number from 1 to 99", split.name)
		}
	}
	return settings, nil
}
