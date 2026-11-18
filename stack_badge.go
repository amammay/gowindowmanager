package main

import (
	"cmp"
	"errors"
	"math"
	"slices"
	"strings"
	"time"
)

// Stack badge (upstream issue #12, StackBadgeManager, StackBadgeGeometry and
// StackBadgeListPanel). When the pointer rests near the top-left corner of a
// stack of windows, a list of the stack's windows opens below the corner, and
// a click or Return on a row raises that window.
//
// Every position here is in the flipped space of rg_displays and the window
// list: the origin is the top-left of the primary display and y grows down.
// Upstream works in AppKit space, so where a formula is written in AppKit terms
// the flipped form is noted beside it.
//
// The manager is driven by Tick from the listener loop, about every 100 ms, in
// place of upstream's timer. Its natives are an interface, so tests drive it
// with fakes.

const (
	// stackBadgeDwell is how long the pointer must rest, in seconds, before the
	// corner is checked. Upstream dwellInterval.
	stackBadgeDwell = 0.15
	// stackBadgeHoverZone is the square, in points, right of and below a corner
	// that opens the list, before the gap is added. Upstream hoverZone.
	stackBadgeHoverZone = 48.0
	// stackBadgeMoveTolerance is how far, in points, the pointer may drift on
	// either axis and still count as resting. Upstream moveTolerance.
	stackBadgeMoveTolerance = 2.0
	// stackBadgeTitleBarClearance is how far below the stack's top edge the list
	// starts, clear of the title bar. Upstream titleBarClearance.
	stackBadgeTitleBarClearance = 50.0
	// stackBadgeListInset is how far right of the stack's left edge the list starts.
	stackBadgeListInset = 12.0
	// stackBadgeListWidth is the width of the list panel. Upstream uses 260.
	stackBadgeListWidth = 260.0
	// stackBadgeRowHeight and stackBadgeListPadding size the rows and the padding
	// around them. Upstream rowHeight and listPadding.
	stackBadgeRowHeight   = 22.0
	stackBadgeListPadding = 4.0
	// stackBadgeCornerSlack is how far, in points, the pointer may sit above or
	// left of a corner and still be in its zone. Upstream uses 4 there.
	stackBadgeCornerSlack = 4.0
	// stackBadgeUIInset grows the visible UI frames when the pointer is tested
	// against them. Upstream insetBy(dx: -8, dy: -8).
	stackBadgeUIInset = 8.0
	// stackBadgeToggleMarker labels the toggleStackBadge binding in a registration
	// set. It is internal: LookupAction rejects it, as the Todo markers are.
	stackBadgeToggleMarker = "internal:stack-badge-toggle"
	// stackBadgeEventKey and stackBadgeEventClick are the kinds of list event.
	stackBadgeEventKey   = 1
	stackBadgeEventClick = 2
	// The navigation keys stackBadgeNavigationKey returns.
	stackBadgeKeyUp     = 1
	stackBadgeKeyDown   = 2
	stackBadgeKeyCommit = 3
	stackBadgeKeyEscape = 4
)

// stackBadgeGrids is every grid Rectangle places windows into, as (columns,
// rows). Cell corners from these are where stacked windows can share an origin.
// It mirrors StackBadgeGeometry.gridDimensions.
var stackBadgeGrids = []struct{ cols, rows int }{
	{2, 1}, {1, 2},
	{3, 1}, {1, 3},
	{2, 2},
	{4, 1}, {1, 4},
	{3, 2}, {2, 3},
	{4, 2},
	{3, 3},
	{4, 3}, {3, 4},
	{4, 4},
}

// stackBadgeEvent is one queued input from the list panel: a key press while the
// panel is key, or a row click. index is the clicked row; keyCode and modifiers
// describe the key.
type stackBadgeEvent struct {
	kind      int
	index     int
	keyCode   int
	modifiers uint64
}

// stackBadgeNavigationKey reads a key press of the list. Only bare arrow, Return
// and Escape keys navigate; a held Command, Option, Control or Shift returns
// false, so a chord reaches the window that has the keyboard. Arrow keys report
// the function and keypad flags on macOS, so those are not treated as modifiers.
// It mirrors StackBadgeManager.navigationKey(forKeyCode:modifiers:).
func stackBadgeNavigationKey(keyCode int, modifiers uint64) (int, bool) {
	const (
		flagShift   = 1 << 17
		flagControl = 1 << 18
		flagOption  = 1 << 19
		flagCommand = 1 << 20
		keyReturn   = 0x24
		keyEnter    = 0x4C
		keyUp       = 0x7E
		keyDown     = 0x7D
		keyEscape   = 0x35
	)
	if modifiers&(flagShift|flagControl|flagOption|flagCommand) != 0 {
		return 0, false
	}
	switch keyCode {
	case keyUp:
		return stackBadgeKeyUp, true
	case keyDown:
		return stackBadgeKeyDown, true
	case keyReturn, keyEnter:
		return stackBadgeKeyCommit, true
	case keyEscape:
		return stackBadgeKeyEscape, true
	}
	return 0, false
}

// stackBadgeSelection returns the row selected after moving delta rows from
// current, clamped to a list of count rows. It returns false when there are no
// rows. It mirrors StackBadgeManager.selection(from:movedBy:count:).
func stackBadgeSelection(current, delta, count int) (int, bool) {
	if count <= 0 {
		return 0, false
	}
	return max(0, min(count-1, current+delta)), true
}

// stackBadgeRowsThatFit returns how many rows fit between the list's top edge and
// the bottom edge of the screen, in flipped coordinates where bottom is larger
// than top. Upstream's rowsThatFit(below:above:) takes AppKit's top and bottom,
// which are the same two edges, so the arithmetic is the same: the space less the
// padding, divided by the row height, never below zero.
func stackBadgeRowsThatFit(top, bottom float64) int {
	available := bottom - top - stackBadgeListPadding*2
	return max(0, int(available/stackBadgeRowHeight))
}

// stackBadgeCornerPoints returns the top-left corners of every grid cell across
// the grids, deduplicated, for a screen frame. It mirrors
// StackBadgeGeometry.cornerPoints. Rows of cells run down from the screen's top
// edge, which is the smaller y in this space.
func stackBadgeCornerPoints(screen Rect) []Point {
	if !(screen.Width > 0 && screen.Height > 0) {
		return nil
	}
	var points []Point
	for _, grid := range stackBadgeGrids {
		for col := 0; col < grid.cols; col++ {
			for row := 0; row < grid.rows; row++ {
				p := Point{
					X: screen.X + float64(col)*screen.Width/float64(grid.cols),
					Y: screen.Y + float64(row)*screen.Height/float64(grid.rows),
				}
				duplicate := slices.ContainsFunc(points, func(q Point) bool {
					return math.Abs(q.X-p.X) < 1 && math.Abs(q.Y-p.Y) < 1
				})
				if !duplicate {
					points = append(points, p)
				}
			}
		}
	}
	return points
}

// stackBadgeCorner returns the corner whose hover zone holds point, or false. The
// zone runs from a few points before the corner to zone points past it, on both
// axes, and down and right of it. Upstream's zone is down in AppKit, which is
// larger y here, so the test is point.y - corner.y. Among the corners that hold
// the point the nearest wins, the first on a tie.
func stackBadgeCorner(point Point, corners []Point, zone float64) (Point, bool) {
	var best Point
	bestDistance := math.Inf(1)
	found := false
	for _, corner := range corners {
		dx := point.X - corner.X
		dy := point.Y - corner.Y
		if dx < -stackBadgeCornerSlack || dx > zone || dy < -stackBadgeCornerSlack || dy > zone {
			continue
		}
		distance := dx*dx + dy*dy
		if !found || distance < bestDistance {
			best, bestDistance, found = corner, distance, true
		}
	}
	return best, found
}

// stackBadgeDensestIndices returns the indices of the densest cascade cluster
// among origins, the first anchor winning a tie. It mirrors
// StackBadgeGeometry.stackIndices.
func stackBadgeDensestIndices(origins []Point, cascadeRange, tolerance float64) []int {
	var best []int
	for _, anchor := range origins {
		cluster := stackClusterIndices(anchor, origins, cascadeRange, tolerance)
		if len(cluster) > len(best) {
			best = cluster
		}
	}
	return best
}

// stackBadgeSameSizeIndices returns the stack, among frames, of the densest
// cluster's front member, clustered only with frames of its size. It mirrors
// StackBadgeGeometry.sameSizeStackIndices.
func stackBadgeSameSizeIndices(frames []Rect, cascadeRange, tolerance, sizeTolerance float64) []int {
	hovered := stackBadgeDensestIndices(stackOrigins(frames), cascadeRange, tolerance)
	if len(hovered) == 0 {
		return nil
	}
	size := sizeTolerance
	anchor, ok := stackAnchor(hovered[0], frames, cascadeRange, tolerance, &size)
	if !ok {
		return nil
	}
	return stackMembers(anchor, frames, cascadeRange, tolerance, &size)
}

// stackBadgeStack returns the windows stacked at the corner, front to back. The
// candidates are the windows whose origin is within the candidate box around the
// corner, which is the gap plus the cascade range. The stack is the densest
// cascade cluster among them. With sameSizeOnly the stack holds only windows of
// the front window's size. It mirrors the candidate and stack steps of
// StackBadgeManager.query.
func stackBadgeStack(windows []stackCycleWindow, corner Point, cascadeRange, gap float64, sameSizeOnly bool) []stackCycleWindow {
	candidateRange := gap + cascadeRange
	var candidates []stackCycleWindow
	for _, window := range windows {
		dx := window.Frame.X - corner.X
		dy := window.Frame.Y - corner.Y
		if dx >= -stackCycleTolerance && dx <= candidateRange && dy >= -candidateRange && dy <= candidateRange {
			candidates = append(candidates, window)
		}
	}
	frames := make([]Rect, len(candidates))
	for index, window := range candidates {
		frames[index] = window.Frame
	}
	var indices []int
	if sameSizeOnly {
		indices = stackBadgeSameSizeIndices(frames, cascadeRange, stackCycleTolerance, stackSizeTolerance)
	} else {
		indices = stackBadgeDensestIndices(stackOrigins(frames), cascadeRange, stackCycleTolerance)
	}
	stacked := make([]stackCycleWindow, len(indices))
	for position, index := range indices {
		stacked[position] = candidates[index]
	}
	return stacked
}

// stackBadgeDisplayTitle is the row title of a window: its Accessibility title
// with the application's name and a separator removed from the front, or the
// application's name when nothing is left. It mirrors
// StackBadgeStackedWindow.displayTitle.
func stackBadgeDisplayTitle(owner, axTitle string) string {
	title := axTitle
	if owner != "" {
		for _, separator := range []string{" — ", " - ", ": "} {
			prefix := owner + separator
			if strings.HasPrefix(title, prefix) {
				title = title[len(prefix):]
				break
			}
		}
	}
	if title == "" {
		return owner
	}
	return title
}

// stackBadgeRowLess orders the rows: by title ignoring case, then by window
// identifier. Upstream compares with localizedStandardCompare, which also orders
// digit runs by value; this port does not, so "Window 10" sorts before "Window 2".
func stackBadgeRowLess(a, b stackBadgeRow) int {
	if c := cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)); c != 0 {
		return c
	}
	return cmp.Compare(a.ID, b.ID)
}

// stackBadgeListFrame returns the list panel for count rows whose top edge is
// listTop. The panel is kept inside the screen's right edge, as upstream does.
func stackBadgeListFrame(listTop Point, count int, screen Rect) Rect {
	height := float64(count)*stackBadgeRowHeight + stackBadgeListPadding*2
	frame := Rect{X: listTop.X, Y: listTop.Y, Width: stackBadgeListWidth, Height: height}
	if frame.maxX() > screen.maxX() {
		frame.X = screen.maxX() - frame.Width
	}
	return frame
}

// stackBadgeContains matches CGRect.contains: the minimum edges are inside and the
// maximum edges are not.
func stackBadgeContains(r Rect, p Point) bool {
	return p.X >= r.X && p.X < r.maxX() && p.Y >= r.Y && p.Y < r.maxY()
}

// stackBadgeInsideVisible reports whether p is inside any of the visible UI
// frames, each grown by the UI inset. Upstream isInsideVisibleUI.
func stackBadgeInsideVisible(frames []Rect, p Point) bool {
	for _, r := range frames {
		grown := Rect{X: r.X - stackBadgeUIInset, Y: r.Y - stackBadgeUIInset, Width: r.Width + 2*stackBadgeUIInset, Height: r.Height + 2*stackBadgeUIInset}
		if stackBadgeContains(grown, p) {
			return true
		}
	}
	return false
}

// stackBadgeRow is one listed window: its identifier and process, which Focus
// needs, and the title the row shows.
type stackBadgeRow struct {
	ID    stackWindowID
	PID   int
	Title string
}

// stackBadgeSettings are the settings the badge reads: the gap, which widens the
// hover zone and the candidate box, and the cascade settings, which size the
// stack.
type stackBadgeSettings struct {
	gap          float64
	offsetSize   float64
	maxCascade   int
	sameSizeOnly bool
}

func stackBadgeSettingsFrom(config listenerConfig) stackBadgeSettings {
	return stackBadgeSettings{
		gap:          config.GapSize,
		offsetSize:   config.CyclingOverlapOffsetSize,
		maxCascade:   config.CyclingOverlapMaxCascade,
		sameSizeOnly: config.StackSameSizeOnly,
	}
}

// stackBadgeNative is the window list, pointer, screens and list panel the badge
// uses. The darwin implementation is in native_darwin.go.
type stackBadgeNative interface {
	// Cursor returns the pointer location in flipped coordinates.
	Cursor() (Point, bool)
	// Windows lists the on-screen normal windows, front to back.
	Windows() ([]stackCycleWindow, error)
	// Screens returns the displays, with Visible as the usable frame.
	Screens() ([]Display, error)
	// Title returns the Accessibility title of a window and the name of its
	// application, either of which may be empty.
	Title(w stackCycleWindow) (title, owner string)
	// Show shows the list with the rows and selected row in frame.
	Show(rows []stackBadgeRow, selected int, frame Rect) error
	// Select highlights row index.
	Select(index int)
	// Hide orders the list out.
	Hide()
	// Visible reports whether the list is on screen.
	Visible() bool
	// IsKey reports whether the list has the keyboard.
	IsKey() bool
	// MakeKey gives the list the keyboard without activating the application.
	MakeKey()
	// Take pops the oldest queued list event.
	Take() (stackBadgeEvent, bool)
	// Focus raises the window and activates its application.
	Focus(pid int, id stackWindowID) error
}

// stackBadgeManager is the badge's state machine. It holds the list while it is
// shown and the dwell state of the pointer.
type stackBadgeManager struct {
	native   stackBadgeNative
	settings stackBadgeSettings

	last       Point
	lastMove   float64
	dwellFired bool

	shown       bool
	list        Rect
	rows        []stackBadgeRow
	selected    int
	visible     []Rect
	awaitingKey bool
}

func newStackBadgeManager(native stackBadgeNative) *stackBadgeManager {
	return &stackBadgeManager{native: native}
}

// Tick advances the badge by one poll. now is in seconds on a monotonic clock,
// and cursor is the pointer location. It handles queued list events, dismisses
// the list when the pointer leaves it or the stack's windows leave the screen,
// and opens the list when the pointer has rested at a stack's corner for the
// dwell. It mirrors StackBadgeManager.tick.
func (m *stackBadgeManager) Tick(now float64, cursor Point) error {
	eventErr := m.drainEvents()
	if m.shown && !m.stillOnScreen() {
		m.dismiss()
		return eventErr
	}
	dx := cursor.X - m.last.X
	dy := cursor.Y - m.last.Y
	if math.Abs(dx) > stackBadgeMoveTolerance || math.Abs(dy) > stackBadgeMoveTolerance {
		m.last = cursor
		m.lastMove = now
		m.dwellFired = false
		if len(m.visible) > 0 {
			if !stackBadgeInsideVisible(m.visible, cursor) {
				m.dismiss()
				return eventErr
			}
			m.takeKeyIfCursorIsOnIt(cursor)
			m.reclaimKeyIfNeeded()
		}
		return eventErr
	}
	// The list goes away if the system hid it, as a Space change can do.
	if m.shown && !m.native.Visible() {
		m.dismiss()
		return eventErr
	}
	m.takeKeyIfCursorIsOnIt(cursor)
	m.reclaimKeyIfNeeded()
	if m.dwellFired || now-m.lastMove < stackBadgeDwell {
		return eventErr
	}
	m.dwellFired = true
	if len(m.visible) > 0 {
		return eventErr
	}
	screen, ok, err := m.screenAt(cursor)
	if err != nil {
		return errors.Join(eventErr, err)
	}
	if !ok {
		return eventErr
	}
	corner, ok := stackBadgeCorner(cursor, stackBadgeCornerPoints(screen), stackBadgeHoverZone+m.settings.gap)
	if !ok {
		return eventErr
	}
	return errors.Join(eventErr, m.query(corner, screen, cursor))
}

// Stop dismisses the list and forgets the dwell. It is what turning the badge off does.
func (m *stackBadgeManager) Stop() {
	m.dismiss()
	m.dwellFired = false
}

// screenAt returns the usable frame of the display that holds p.
func (m *stackBadgeManager) screenAt(p Point) (Rect, bool, error) {
	screens, err := m.native.Screens()
	if err != nil {
		return Rect{}, false, err
	}
	for _, screen := range screens {
		if stackBadgeContains(screen.Frame, p) {
			return screen.Visible, true, nil
		}
	}
	return Rect{}, false, nil
}

// stillOnScreen reports whether any listed window is still on screen. A window
// list that cannot be read counts as still there, so a failed read does not
// dismiss the list.
func (m *stackBadgeManager) stillOnScreen() bool {
	windows, err := m.native.Windows()
	if err != nil {
		return true
	}
	for _, row := range m.rows {
		if slices.ContainsFunc(windows, func(w stackCycleWindow) bool { return w.ID == row.ID }) {
			return true
		}
	}
	return false
}

// query finds the stack at corner and shows its list. It mirrors the second half
// of StackBadgeManager.query and of show.
func (m *stackBadgeManager) query(corner Point, screen Rect, cursor Point) error {
	windows, err := m.native.Windows()
	if err != nil {
		return err
	}
	cascade := stackCascadeRange(m.settings.offsetSize, m.settings.maxCascade, stackCycleTolerance)
	stacked := stackBadgeStack(windows, corner, cascade, m.settings.gap, m.settings.sameSizeOnly)
	if len(stacked) < 2 {
		return nil
	}
	left, top := stacked[0], stacked[0]
	for _, window := range stacked[1:] {
		if window.Frame.X < left.Frame.X {
			left = window
		}
		if window.Frame.Y < top.Frame.Y {
			top = window
		}
	}
	anchor := Point{X: left.Frame.X, Y: top.Frame.Y}
	front := stacked[0].ID

	rows := make([]stackBadgeRow, len(stacked))
	for index, window := range stacked {
		title, owner := m.native.Title(window)
		rows[index] = stackBadgeRow{ID: window.ID, PID: window.PID, Title: stackBadgeDisplayTitle(owner, title)}
	}
	slices.SortStableFunc(rows, stackBadgeRowLess)

	listTop := Point{X: anchor.X + stackBadgeListInset, Y: anchor.Y + stackBadgeTitleBarClearance}
	fit := stackBadgeRowsThatFit(listTop.Y, screen.maxY())
	listed := rows[:min(fit, len(rows))]
	m.dismiss()
	if len(listed) == 0 {
		return nil
	}
	selected := slices.IndexFunc(listed, func(row stackBadgeRow) bool { return row.ID == front })
	if selected < 0 {
		selected = 0
	}
	frame := stackBadgeListFrame(listTop, len(listed), screen)
	// The corridor joins the list to where the pointer really is, so the first
	// move toward the list does not read as leaving it. A gap pushes the stack
	// down and right of its corner, and the pointer can sit outside the list's width.
	minX := min(frame.X, anchor.X, cursor.X)
	maxX := max(frame.maxX(), anchor.X, cursor.X)
	corridorTop := min(anchor.Y, cursor.Y)
	corridor := Rect{X: minX, Y: corridorTop, Width: maxX - minX, Height: max(0, frame.Y-corridorTop)}
	if err := m.native.Show(listed, selected, frame); err != nil {
		m.dismiss()
		return err
	}
	m.shown = true
	m.rows = listed
	m.selected = selected
	m.list = frame
	m.visible = []Rect{frame, corridor}
	return nil
}

// dismiss orders the list out and forgets it. It is safe when nothing is shown.
func (m *stackBadgeManager) dismiss() {
	if m.shown {
		m.native.Hide()
	}
	m.shown = false
	m.rows = nil
	m.selected = 0
	m.visible = nil
	m.awaitingKey = false
}

// takeKeyIfCursorIsOnIt gives the list the keyboard once the pointer is on it.
// Only then, so a bare dwell does not take keys from the window being typed in.
func (m *stackBadgeManager) takeKeyIfCursorIsOnIt(cursor Point) {
	if !m.shown || !m.native.Visible() || !stackBadgeContains(m.list, cursor) || m.native.IsKey() {
		return
	}
	m.native.MakeKey()
}

// reclaimKeyIfNeeded takes the keyboard back after a Focus, which activates
// another application and so takes it from the list. It does not look at the
// pointer, since walking a stack moves the pointer off the rows.
func (m *stackBadgeManager) reclaimKeyIfNeeded() {
	if !m.awaitingKey {
		return
	}
	if !m.shown || !m.native.Visible() || m.native.IsKey() {
		return
	}
	m.awaitingKey = false
	m.native.MakeKey()
}

// drainEvents handles every queued list event.
func (m *stackBadgeManager) drainEvents() error {
	var err error
	for {
		event, ok := m.native.Take()
		if !ok {
			return err
		}
		err = errors.Join(err, m.handleEvent(event))
	}
}

// handleEvent applies one key press or row click, as StackBadgeListPanel does: an
// arrow moves the selection, Return raises the selected window, Escape and any
// other key dismiss, and a click selects the row and raises it. The list stays
// open after a raise, so Return reads as "show me this one".
func (m *stackBadgeManager) handleEvent(event stackBadgeEvent) error {
	if !m.shown {
		return nil
	}
	switch event.kind {
	case stackBadgeEventKey:
		key, ok := stackBadgeNavigationKey(event.keyCode, event.modifiers)
		if !ok {
			m.dismiss()
			return nil
		}
		switch key {
		case stackBadgeKeyUp, stackBadgeKeyDown:
			delta := 1
			if key == stackBadgeKeyUp {
				delta = -1
			}
			if next, ok := stackBadgeSelection(m.selected, delta, len(m.rows)); ok && next != m.selected {
				m.selectRow(next)
			}
		case stackBadgeKeyCommit:
			return m.focusRow(m.selected)
		case stackBadgeKeyEscape:
			m.dismiss()
		}
	case stackBadgeEventClick:
		if event.index < 0 || event.index >= len(m.rows) {
			return nil
		}
		m.selectRow(event.index)
		return m.focusRow(event.index)
	}
	return nil
}

func (m *stackBadgeManager) selectRow(index int) {
	m.selected = index
	m.native.Select(index)
}

// focusRow raises the window of row index. The list is left open, and the
// keyboard is reclaimed on a later poll, once the activation has taken it.
func (m *stackBadgeManager) focusRow(index int) error {
	if index < 0 || index >= len(m.rows) {
		return nil
	}
	row := m.rows[index]
	m.awaitingKey = true
	return m.native.Focus(row.PID, row.ID)
}

// stackBadgeController owns the badge's session state and the poll. The enabled
// state starts from the stackBadge setting and is flipped by the toggle shortcut
// for the running listener only. A reload keeps the flipped state unless the
// file's own stackBadge changed since the previous load, as the Todo mode does.
type stackBadgeController struct {
	manager   *stackBadgeManager
	enabled   bool
	fileValue bool
	clock     func() float64
}

// newStackBadgeController returns a controller for config. The clock reads
// seconds on a monotonic clock; nil uses the process clock.
func newStackBadgeController(native stackBadgeNative, config listenerConfig, clock func() float64) *stackBadgeController {
	if clock == nil {
		start := time.Now()
		clock = func() float64 { return time.Since(start).Seconds() }
	}
	manager := newStackBadgeManager(native)
	manager.settings = stackBadgeSettingsFrom(config)
	return &stackBadgeController{manager: manager, enabled: config.StackBadge, fileValue: config.StackBadge, clock: clock}
}

// Poll runs one badge tick. It reads nothing and calls no native while the badge
// is off, so an off badge costs nothing in the loop.
func (c *stackBadgeController) Poll() error {
	if c == nil || !c.enabled {
		return nil
	}
	cursor, ok := c.manager.native.Cursor()
	if !ok {
		return nil
	}
	return c.manager.Tick(c.clock(), cursor)
}

// Toggle flips the badge for this session. Turning it off dismisses the list.
// It mirrors toggling Defaults.stackBadge, without writing the settings file.
func (c *stackBadgeController) Toggle() error {
	if c == nil {
		return nil
	}
	c.enabled = !c.enabled
	if !c.enabled {
		c.manager.Stop()
	}
	return nil
}

// Sync applies a reloaded config.
func (c *stackBadgeController) Sync(config listenerConfig) {
	if c == nil {
		return
	}
	c.enabled = reloadedStackBadge(c.enabled, c.fileValue, config.StackBadge)
	c.fileValue = config.StackBadge
	c.manager.settings = stackBadgeSettingsFrom(config)
	if !c.enabled {
		c.manager.Stop()
	}
}

// reloadedStackBadge is the effective stackBadge after a reload: the session's
// value, unless the file's value changed since the last load, in which case the
// file's value wins. It follows reloadedTodoMode.
func reloadedStackBadge(effective, fileAtLastLoad, fileNow bool) bool {
	if fileNow != fileAtLastLoad {
		return fileNow
	}
	return effective
}
