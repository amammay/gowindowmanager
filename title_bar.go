package main

import (
	"fmt"
	"github.com/amammay/gowindowmanager/internal/coop"
	"time"
)

// Title bar double-click (upstream issue #10, TitleBarManager.swift), as a
// partial port. The listener taps left mouse-up and mouse-down events, and when
// a click completes a double click it hit-tests the window under the pointer. The action
// runs only when that window is the focused window, which the click has just
// focused. Clicks inside a tab button are vetoed by the mouse-down sequence, by
// the double-click hit test and by the frontmost application's AXValueChanged
// notifications, so closing tabs does not trigger the action. A double click is
// decided titleBarSettle after it is taken, so a queued notification can join.

// Point is a position in the global, top-left-origin coordinate space.
type Point struct{ X, Y float64 }

// titleBarHit describes the window under a double click. Window is the hit
// window's handle, which the caller closes. Element flags describe the deepest
// accessibility element at the point, as upstream's isWindow and friends.
type titleBarHit struct {
	Window                                                                   historyWindow
	TitleBar                                                                 Rect
	HasTitleBar                                                              bool
	Toolbar                                                                  Rect
	HasToolbar                                                               bool
	IsWindow, IsToolbar, IsGroup, IsTabGroup, IsStaticText, IsTitleBarSpacer bool
	IsTabButton                                                              bool
	BundleID                                                                 string
	BundleIDAvailable                                                        bool
}

// titleBarNative is the event tap and Accessibility surface of the title bar
// source. Tests substitute a fake.
type titleBarNative interface {
	// Start installs the tap. It fails when the tap cannot be created.
	Start() error
	// Stop removes the tap; it is safe to call when the tap is not installed.
	Stop()
	// Take returns the pending double-click location and clears it.
	Take() (Point, bool)
	// TakeMouseDown returns the pending mouse-down location and clears it.
	TakeMouseDown() (Point, bool)
	// TakeTabButtonChange returns when the latest tab-button value change was
	// reported, and clears it. The native observer reports a change only when
	// it classifies the element as a tab button of the click's window, within
	// the double-click interval of that click.
	TakeTabButtonChange() (time.Time, bool)
	// TakeSequenceReset reports, once, that a drag, right press or key press
	// ended the click sequence since the last left press. Upstream's
	// TitleBarTabButtonPress forgets a tab-button press on those events.
	TakeSequenceReset() bool
	// SettleClick closes the native click sequence once a double click has been
	// decided, so later notifications cannot classify it.
	SettleClick()
	// Hit describes the window under the point.
	Hit(Point) (titleBarHit, error)
	// SystemDoubleClickActionNone reports the AppleActionOnDoubleClick setting is "None".
	SystemDoubleClickActionNone() bool
}

// upstreamWindowAction is one case of upstream's WindowAction enum. CLI is the
// action name in this project, or "" when the action has no CLI name yet.
type upstreamWindowAction struct {
	Raw      int
	Upstream string
	CLI      string
}

// upstreamWindowActions lists every case of WindowAction in declaration order,
// with its raw value. It was generated from WindowAction.swift at the pinned
// commit; scripts/check_action_parity.py checks the CLI names.
var upstreamWindowActions = []upstreamWindowAction{
	{0, "leftHalf", "left-half"},
	{1, "rightHalf", "right-half"},
	{2, "maximize", "maximize"},
	{3, "maximizeHeight", "maximize-height"},
	{4, "previousDisplay", "previous-display"},
	{5, "nextDisplay", "next-display"},
	{8, "larger", "larger"},
	{9, "smaller", "smaller"},
	{10, "bottomHalf", "bottom-half"},
	{11, "topHalf", "top-half"},
	{12, "center", "center"},
	{13, "bottomLeft", "bottom-left"},
	{14, "bottomRight", "bottom-right"},
	{15, "topLeft", "top-left"},
	{16, "topRight", "top-right"},
	{19, "restore", "restore"},
	{20, "firstThird", "first-third"},
	{21, "firstTwoThirds", "first-two-thirds"},
	{22, "centerThird", "center-third"},
	{23, "lastTwoThirds", "last-two-thirds"},
	{24, "lastThird", "last-third"},
	{25, "moveLeft", "move-left"},
	{26, "moveRight", "move-right"},
	{27, "moveUp", "move-up"},
	{28, "moveDown", "move-down"},
	{29, "almostMaximize", "almost-maximize"},
	{30, "centerHalf", "center-half"},
	{31, "firstFourth", "first-fourth"},
	{32, "secondFourth", "second-fourth"},
	{33, "thirdFourth", "third-fourth"},
	{34, "lastFourth", "last-fourth"},
	{35, "firstThreeFourths", "first-three-fourths"},
	{36, "lastThreeFourths", "last-three-fourths"},
	{37, "topLeftSixth", "top-left-sixth"},
	{38, "topCenterSixth", "top-center-sixth"},
	{39, "topRightSixth", "top-right-sixth"},
	{40, "bottomLeftSixth", "bottom-left-sixth"},
	{41, "bottomCenterSixth", "bottom-center-sixth"},
	{42, "bottomRightSixth", "bottom-right-sixth"},
	{43, "specified", "specified"},
	{44, "reverseAll", "reverse-all"},
	{45, "topLeftNinth", "top-left-ninth"},
	{46, "topCenterNinth", "top-center-ninth"},
	{47, "topRightNinth", "top-right-ninth"},
	{48, "middleLeftNinth", "middle-left-ninth"},
	{49, "middleCenterNinth", "middle-center-ninth"},
	{50, "middleRightNinth", "middle-right-ninth"},
	{51, "bottomLeftNinth", "bottom-left-ninth"},
	{52, "bottomCenterNinth", "bottom-center-ninth"},
	{53, "bottomRightNinth", "bottom-right-ninth"},
	{54, "topLeftThird", "top-left-third"},
	{55, "topRightThird", "top-right-third"},
	{56, "bottomLeftThird", "bottom-left-third"},
	{57, "bottomRightThird", "bottom-right-third"},
	{58, "topLeftEighth", "top-left-eighth"},
	{59, "topCenterLeftEighth", "top-center-left-eighth"},
	{60, "topCenterRightEighth", "top-center-right-eighth"},
	{61, "topRightEighth", "top-right-eighth"},
	{62, "bottomLeftEighth", "bottom-left-eighth"},
	{63, "bottomCenterLeftEighth", "bottom-center-left-eighth"},
	{64, "bottomCenterRightEighth", "bottom-center-right-eighth"},
	{65, "bottomRightEighth", "bottom-right-eighth"},
	{66, "tileAll", "tile-all"},
	{67, "cascadeAll", "cascade-all"},
	{68, "leftTodo", "left-todo"},
	{69, "rightTodo", "right-todo"},
	{70, "cascadeActiveApp", "cascade-active-app"},
	{71, "centerProminently", "center-prominently"},
	{72, "doubleHeightUp", "double-height-up"},
	{73, "doubleHeightDown", "double-height-down"},
	{74, "doubleWidthLeft", "double-width-left"},
	{75, "doubleWidthRight", "double-width-right"},
	{76, "halveHeightUp", "halve-height-up"},
	{77, "halveHeightDown", "halve-height-down"},
	{78, "halveWidthLeft", "halve-width-left"},
	{79, "halveWidthRight", "halve-width-right"},
	{80, "largerWidth", "larger-width"},
	{81, "smallerWidth", "smaller-width"},
	{82, "largerHeight", "larger-height"},
	{83, "smallerHeight", "smaller-height"},
	{84, "centerTwoThirds", "center-two-thirds"},
	{85, "centerThreeFourths", "center-three-fourths"},
	{86, "tileActiveApp", "tile-active-app"},
	{87, "topVerticalThird", "top-vertical-third"},
	{88, "middleVerticalThird", "middle-vertical-third"},
	{89, "bottomVerticalThird", "bottom-vertical-third"},
	{90, "topVerticalTwoThirds", "top-vertical-two-thirds"},
	{91, "bottomVerticalTwoThirds", "bottom-vertical-two-thirds"},
	{92, "topLeftTwelfth", "top-left-twelfth"},
	{93, "topCenterLeftTwelfth", "top-center-left-twelfth"},
	{94, "topCenterRightTwelfth", "top-center-right-twelfth"},
	{95, "topRightTwelfth", "top-right-twelfth"},
	{96, "middleLeftTwelfth", "middle-left-twelfth"},
	{97, "middleCenterLeftTwelfth", "middle-center-left-twelfth"},
	{98, "middleCenterRightTwelfth", "middle-center-right-twelfth"},
	{99, "middleRightTwelfth", "middle-right-twelfth"},
	{100, "bottomLeftTwelfth", "bottom-left-twelfth"},
	{101, "bottomCenterLeftTwelfth", "bottom-center-left-twelfth"},
	{102, "bottomCenterRightTwelfth", "bottom-center-right-twelfth"},
	{103, "bottomRightTwelfth", "bottom-right-twelfth"},
	{104, "topLeftSixteenth", "top-left-sixteenth"},
	{105, "topCenterLeftSixteenth", "top-center-left-sixteenth"},
	{106, "topCenterRightSixteenth", "top-center-right-sixteenth"},
	{107, "topRightSixteenth", "top-right-sixteenth"},
	{108, "upperMiddleLeftSixteenth", "upper-middle-left-sixteenth"},
	{109, "upperMiddleCenterLeftSixteenth", "upper-middle-center-left-sixteenth"},
	{110, "upperMiddleCenterRightSixteenth", "upper-middle-center-right-sixteenth"},
	{111, "upperMiddleRightSixteenth", "upper-middle-right-sixteenth"},
	{112, "lowerMiddleLeftSixteenth", "lower-middle-left-sixteenth"},
	{113, "lowerMiddleCenterLeftSixteenth", "lower-middle-center-left-sixteenth"},
	{114, "lowerMiddleCenterRightSixteenth", "lower-middle-center-right-sixteenth"},
	{115, "lowerMiddleRightSixteenth", "lower-middle-right-sixteenth"},
	{116, "bottomLeftSixteenth", "bottom-left-sixteenth"},
	{117, "bottomCenterLeftSixteenth", "bottom-center-left-sixteenth"},
	{118, "bottomCenterRightSixteenth", "bottom-center-right-sixteenth"},
	{119, "bottomRightSixteenth", "bottom-right-sixteenth"},
	{120, "displayOne", "display-one"},
	{121, "displayTwo", "display-two"},
	{122, "displayThree", "display-three"},
	{123, "displayFour", "display-four"},
	{124, "displayFive", "display-five"},
	{125, "displaySix", "display-six"},
	{126, "displaySeven", "display-seven"},
	{127, "displayEight", "display-eight"},
	{128, "displayNine", "display-nine"},
	{129, "tileRows", "tile-rows"},
	{130, "tileColumns", "tile-columns"},
	{131, "cycleStackedWindows", "cycle-stacked-windows"},
	{132, "cycleStackedWindowsBackward", "cycle-stacked-windows-backward"},
	{133, "firstVerticalEighth", "first-vertical-eighth"},
	{134, "secondVerticalEighth", "second-vertical-eighth"},
	{135, "thirdVerticalEighth", "third-vertical-eighth"},
	{136, "fourthVerticalEighth", "fourth-vertical-eighth"},
	{137, "fifthVerticalEighth", "fifth-vertical-eighth"},
	{138, "sixthVerticalEighth", "sixth-vertical-eighth"},
	{139, "seventhVerticalEighth", "seventh-vertical-eighth"},
	{140, "lastVerticalEighth", "last-vertical-eighth"},
	{141, "firstVerticalSixth", "first-vertical-sixth"},
	{142, "secondVerticalSixth", "second-vertical-sixth"},
	{143, "thirdVerticalSixth", "third-vertical-sixth"},
	{144, "fourthVerticalSixth", "fourth-vertical-sixth"},
	{145, "fifthVerticalSixth", "fifth-vertical-sixth"},
	{146, "lastVerticalSixth", "last-vertical-sixth"},
}

// titleBarActionName returns the CLI action for an upstream raw value, and false
// when the raw value is not a case or has no CLI name.
func titleBarActionName(raw int) (string, bool) {
	for _, a := range upstreamWindowActions {
		if a.Raw == raw && a.CLI != "" {
			return a.CLI, true
		}
	}
	return "", false
}

// titleBarRawForAction returns the upstream raw value of a CLI action name.
func titleBarRawForAction(name string) (int, bool) {
	for _, a := range upstreamWindowActions {
		if a.CLI != "" && a.CLI == name {
			return a.Raw, true
		}
	}
	return 0, false
}

// titleBarSettings is the part of the settings the title bar source reads.
type titleBarSettings struct {
	Action             string
	Restore            bool
	DisabledApps       []string
	IgnoredApps        []string
	ToolbarIgnoredApps []string
}

func titleBarSettingsFrom(s SettingsSnapshot) titleBarSettings {
	return titleBarSettings{
		Action:             s.DoubleClickTitleBar,
		Restore:            s.DoubleClickTitleBarRestore,
		DisabledApps:       s.DisabledApps,
		IgnoredApps:        s.DoubleClickTitleBarIgnoredApps,
		ToolbarIgnoredApps: s.DoubleClickToolBarIgnoredApps,
	}
}

// unionRect returns the smallest rectangle containing a and b.
func unionRect(a, b Rect) Rect {
	minX, minY := min(a.X, b.X), min(a.Y, b.Y)
	maxX, maxY := max(a.EndX(), b.EndX()), max(a.EndY(), b.EndY())
	return Rect{minX, minY, maxX - minX, maxY - minY}
}

// containsPoint reports whether p lies in r, with the right and bottom edges
// excluded as in CGRect.contains.
func frameContainsPoint(r Rect, p Point) bool {
	return p.X >= r.X && p.X < r.EndX() && p.Y >= r.Y && p.Y < r.EndY()
}

func containsBundleID(ids []string, id string) bool {
	for _, candidate := range ids {
		if candidate == id {
			return true
		}
	}
	return false
}

// titleBarClickAccepted reports whether a double click at at, on the window
// described by hit, may run the title bar action. The title bar is the window's
// title bar, united with its toolbar unless the application is in
// doubleClickToolBarIgnoredApps. The clicked element must be a window, toolbar,
// group, tab group, static text or title bar spacer outside a tab button. An application in
// disabledApps or doubleClickTitleBarIgnoredApps is refused. When such a list is
// configured and the bundle identifier is unavailable, the click is refused
// rather than run unchecked.
func titleBarClickAccepted(hit titleBarHit, at Point, s titleBarSettings) bool {
	if !hit.HasTitleBar || hit.IsTabButton {
		return false
	}
	frame := hit.TitleBar
	if hit.HasToolbar && !(hit.BundleIDAvailable && containsBundleID(s.ToolbarIgnoredApps, hit.BundleID)) {
		frame = unionRect(frame, hit.Toolbar)
	}
	if !frameContainsPoint(frame, at) {
		return false
	}
	if !(hit.IsWindow || hit.IsToolbar || hit.IsGroup || hit.IsTabGroup || hit.IsStaticText || hit.IsTitleBarSpacer) {
		return false
	}
	if len(s.DisabledApps) > 0 || len(s.IgnoredApps) > 0 {
		if !hit.BundleIDAvailable {
			return false
		}
		if containsBundleID(s.DisabledApps, hit.BundleID) || containsBundleID(s.IgnoredApps, hit.BundleID) {
			return false
		}
	}
	return true
}

// resolveTitleBarAction returns restore when restore is enabled and the window's
// last successful action in this session was action and left the window at its
// current or pending destination frame. Otherwise it returns action. A repeated
// double click undoes the first one, as upstream's resolveAction does.
func (s *actionSession) resolveTitleBarAction(w historyWindow, action string, restoreEnabled bool) string {
	if !restoreEnabled || action == "restore" {
		return action
	}
	idx := s.find(w)
	if idx < 0 {
		return action
	}
	state := s.states[idx]
	if state.lastAction == action && sameFrame(s.frameOf(w), state.lastFrame) {
		return "restore"
	}
	return action
}

// performTitleBarAction runs the configured title bar action on the focused
// window w, which the session takes ownership of. Multi-window actions act on the
// focused application as in the listener, stacked-window actions cycle the
// stack of w, and Todo actions reflow with w as the focused window. Keyboard-only
// cursor behaviour does not apply.
func (s *actionSession) performTitleBarAction(w historyWindow, action string, restoreEnabled bool) error {
	if d, ok := LookupAction(action); ok && d.kind == kindMultiWindow {
		w.Close()
		if s.activeAppArrangement == nil {
			return s.recordNonWindowAction(action, coop.SourceTitleBar, nil, func() error { return fmt.Errorf("%s is unavailable in this session", action) })
		}
		return s.recordNonWindowAction(action, coop.SourceTitleBar, nil, func() error {
			return s.activeAppArrangement(action, s.disabledApps, s.cascadeDelta, s.edgeGaps)
		})
	}
	if d, ok := LookupAction(action); ok && d.kind == kindStackCycle {
		return s.recordNonWindowAction(action, coop.SourceTitleBar, w, func() error { return s.cycleStackedFrom(w, d.direction == "forward") })
	}
	if d, ok := LookupAction(action); ok && d.kind == kindTodo {
		return s.reflowTodoFrom(w, true, coop.SourceTitleBar)
	}
	resolved := s.resolveTitleBarAction(w, action, restoreEnabled)
	return s.performWindow(w, resolved, nil, "", coop.SourceTitleBar)
}

const (
	// titleBarSettle is how long a taken double click waits so that queued
	// tab-button notifications can veto it, as upstream's 30 ms settle does.
	titleBarSettle = 30 * time.Millisecond
	// titleBarTabButtonWindow is how old a tab-button hit or change may be and
	// still veto a double click.
	titleBarTabButtonWindow = 600 * time.Millisecond
)

// titleBarPendingClick is a taken double click that waits for its settle time.
type titleBarPendingClick struct {
	at       Point
	decideAt time.Time
}

// titleBarController runs the title bar source for one listener session. It
// starts the native tap only while doubleClickTitleBar is configured, and it
// handles at most one pending double click per poll. A taken double click is
// decided once titleBarSettle has passed, so a tab-button notification that
// arrives just after the double click still vetoes it.
type titleBarController struct {
	native        titleBarNative
	session       *actionSession
	settings      titleBarSettings
	started       bool
	tabButtonHit  bool
	tabButtonTime time.Time
	pending       *titleBarPendingClick
	// now is the clock; nil uses time.Now.
	now  func() time.Time
	logf func(format string, args ...any)
}

func (c *titleBarController) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// Sync applies settings: it starts the tap when the title bar action is
// configured and stops it when not. A start failure is returned and leaves the
// tap stopped.
func (c *titleBarController) Sync(s SettingsSnapshot) error {
	c.settings = titleBarSettingsFrom(s)
	if s.DoubleClickTitleBar == "" {
		c.Stop()
		return nil
	}
	if c.started {
		return nil
	}
	if err := c.native.Start(); err != nil {
		return err
	}
	c.started = true
	return nil
}

// Stop removes the tap if it is installed, and drops any tab-button state and
// any double click waiting for its settle time.
func (c *titleBarController) Stop() {
	if c.started {
		c.native.Stop()
		c.started = false
	}
	c.tabButtonHit = false
	c.tabButtonTime = time.Time{}
	c.pending = nil
}

// NextDeadline reports how long until a pending double click can be decided,
// so the listener wakes for it instead of waiting out its poll interval.
func (c *titleBarController) NextDeadline() (time.Duration, bool) {
	if c.pending == nil {
		return 0, false
	}
	d := c.pending.decideAt.Sub(c.clock())
	if d < time.Millisecond {
		d = time.Millisecond
	}
	return d, true
}

// earliestWake combines wake sources, reporting the nearest deadline. A nil source
// is skipped.
func earliestWake(sources ...func() (time.Duration, bool)) func() (time.Duration, bool) {
	return func() (time.Duration, bool) {
		var earliest time.Duration
		found := false
		for _, source := range sources {
			if source == nil {
				continue
			}
			if d, ok := source(); ok && (!found || d < earliest) {
				earliest, found = d, true
			}
		}
		return earliest, found
	}
}

// Poll takes the pending mouse-down and tab-button change, takes a new double
// click when none is waiting, and decides a waiting double click once its
// settle time has passed. It is a no-op while the tap is not installed.
func (c *titleBarController) Poll() {
	if !c.started {
		return
	}
	if downAt, ok := c.native.TakeMouseDown(); ok {
		hit, err := c.native.Hit(downAt)
		if err == nil && hit.Window != nil {
			hit.Window.Close()
			if hit.IsTabButton {
				c.tabButtonHit = true
				c.tabButtonTime = c.clock()
			}
		}
	}
	if c.native.TakeSequenceReset() {
		c.tabButtonHit = false
		c.tabButtonTime = time.Time{}
	}
	if changedAt, ok := c.native.TakeTabButtonChange(); ok {
		now := c.clock()
		if now.Sub(changedAt) <= titleBarTabButtonWindow {
			c.tabButtonHit = true
			c.tabButtonTime = changedAt
		}
	}
	if c.pending == nil {
		at, ok := c.native.Take()
		if !ok {
			return
		}
		c.pending = &titleBarPendingClick{at: at, decideAt: c.clock().Add(titleBarSettle)}
	}
	if c.clock().Before(c.pending.decideAt) {
		return
	}
	at := c.pending.at
	c.pending = nil
	c.decide(at)
}

// decide closes the native click sequence and runs the action for a double
// click, unless a tab-button hit or change within titleBarTabButtonWindow vetoes it.
func (c *titleBarController) decide(at Point) {
	c.native.SettleClick()
	veto := c.tabButtonHit && c.clock().Sub(c.tabButtonTime) <= titleBarTabButtonWindow
	c.tabButtonHit = false
	if veto {
		return
	}
	if err := c.handle(at); err != nil && c.logf != nil {
		c.logf("title bar double-click failed: %v", err)
	}
}

// handle runs the action for one double click. Clicks that do not qualify are
// ignored silently, as upstream ignores them; a click on a window that is not
// focused is logged and skipped.
func (c *titleBarController) handle(at Point) error {
	if !c.native.SystemDoubleClickActionNone() {
		return nil
	}
	hit, err := c.native.Hit(at)
	if err != nil || hit.Window == nil {
		return nil
	}
	defer hit.Window.Close()
	if !titleBarClickAccepted(hit, at, c.settings) {
		return nil
	}
	focused, err := c.session.open()
	if err != nil {
		return err
	}
	if !hit.Window.Same(focused) {
		focused.Close()
		if c.logf != nil {
			c.logf("title bar double-click skipped: the clicked window is not the focused window")
		}
		return nil
	}
	return c.session.performTitleBarAction(focused, c.settings.Action, c.settings.Restore)
}
