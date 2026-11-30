package main

import (
	"errors"
	"fmt"
	"github.com/amammay/gowindowmanager/internal/coop"
	"sort"
)

type applicationWindowProvider interface {
	ApplicationWindows() ([]historyWindow, error)
}

// allWindowsProvider enumerates the eligible windows of every application that owns
// an on-screen window, except Dock, WindowManager and Notification Center. The result is stably sorted by process ID descending, which keeps
// each application's Accessibility order intact.
type allWindowsProvider interface {
	AllWindows() ([]historyWindow, error)
}

// unfilteredWindowsProvider enumerates the windows of the same applications as
// allWindowsProvider without the eligibility checks. Upstream's reverse-all applies
// none (no role, minimized, system-dialog or hidden-application test), so it
// mirrors minimized and hidden-application windows as well. Full-screen windows
// and windows without a readable frame stay out, as a deliberate difference.
type unfilteredWindowsProvider interface {
	AllWindowsUnfiltered() ([]historyWindow, error)
}

// frontBringableWindow is implemented by windows that can be brought to the front
// as upstream's bringToFront does: set as their application's main window, and the
// application activated when it is not already active. Both cascades bring each
// window to the front after its placement attempt; tile and reverse-all never do.
// A failed bring-to-front never fails the placement.
type frontBringableWindow interface {
	BringToFront() error
}

// defaultCascadeDelta is Rectangle's cascadeAllDeltaSize default, in points.
const defaultCascadeDelta = 30.0

// cascadeDelta maps the configured cascadeAllDeltaSize to the cascade offset.
// As upstream's FloatDefault, a stored 0 selects the default. Validation has
// already rejected negative and non-finite values.
func cascadeDelta(configured float64) float64 {
	if configured == 0 {
		return defaultCascadeDelta
	}
	return configured
}

// gridTilingOptions carries the tile-rows and tile-columns limits and the
// listener's retained stages. A nil states map (one-shot runs) retains nothing.
type gridTilingOptions struct {
	rowsLimit, columnsLimit int
	states                  map[int]gridState
}

func (o gridTilingOptions) limit(direction gridDirection) int {
	if direction == gridRows {
		return o.rowsLimit
	}
	return o.columnsLimit
}

// performMultiWindowAction routes the multi-window actions: tile-all,
// cascade-all and reverse-all use the windows of every application that owns an
// on-screen window, tile-rows and tile-columns use them with grid stages retained in grid,
// and the active-app
// actions use the focused application only.
func performMultiWindowAction(action string, disabledApps []string, cascadeDelta float64, gaps screenEdgeGaps, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), applied func(historyWindow, Rect)) error {
	return performMultiWindowActionWithGrid(action, disabledApps, cascadeDelta, gaps, open, getDisplays, applied, gridTilingOptions{})
}

// performMultiWindowActionWithGrid is performMultiWindowAction with the grid
// tiling options supplied. The options are consulted only by tile-rows and
// tile-columns.
func performMultiWindowActionWithGrid(action string, disabledApps []string, cascadeDelta float64, gaps screenEdgeGaps, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), applied func(historyWindow, Rect), grid gridTilingOptions) error {
	return performMultiWindowActionExcluding(action, disabledApps, cascadeDelta, gaps, open, getDisplays, applied, grid, nil)
}

// windowExclusion reports a window that a multi-window or stacked-window action
// must leave alone, such as the Todo window while the todo setting is on.
type windowExclusion func(historyWindow) bool

// excludeWindows returns the windows that exclude does not reject, in their
// original order. Each rejected window is closed, since the caller hands the
// returned slice on as the owner of every handle. A nil exclude keeps them all.
// It is the single place where multi-window candidates are filtered.
func excludeWindows(windows []historyWindow, exclude windowExclusion) []historyWindow {
	if exclude == nil {
		return windows
	}
	kept := make([]historyWindow, 0, len(windows))
	for _, w := range windows {
		if w != nil && exclude(w) {
			w.Close()
			continue
		}
		kept = append(kept, w)
	}
	return kept
}

// performMultiWindowActionExcluding is performMultiWindowActionWithGrid with the
// candidate exclusion supplied. The exclusion applies to every multi-window
// action's candidate windows, the focused application's included.
func performMultiWindowActionExcluding(action string, disabledApps []string, cascadeDelta float64, gaps screenEdgeGaps, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), applied func(historyWindow, Rect), grid gridTilingOptions, exclude windowExclusion) error {
	switch action {
	case "tile-all", "cascade-all", "reverse-all":
		return performAllWindowsMultiWindowExcluding(action, disabledApps, cascadeDelta, gaps, open, getDisplays, applied, exclude)
	case "tile-rows", "tile-columns":
		return performGridTiling(action, disabledApps, gaps, open, getDisplays, grid, applied, exclude)
	default:
		return performActiveAppMultiWindowExcluding(action, disabledApps, cascadeDelta, gaps, open, getDisplays, applied, exclude)
	}
}

func performTileActiveApp(disabledApps []string, gaps screenEdgeGaps, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), applied func(historyWindow, Rect)) error {
	return performActiveAppMultiWindow("tile-active-app", disabledApps, defaultCascadeDelta, gaps, open, getDisplays, applied)
}

func tileApplicationWindows(windows []historyWindow, displays []Display, primary, selected int, bounds Rect, applied func(historyWindow, Rect)) error {
	return arrangeApplicationWindows("tile-active-app", windows, displays, primary, selected, bounds, defaultCascadeDelta, applied)
}

// performActiveAppMultiWindow owns the focused identity and every enumerated handle.
// Enumeration is anchored to the focused window's process, and exclusions are
// evaluated before asking the native backend to enumerate child windows.
// cascadeDelta is the cascade-active-app offset in points (see cascadeDelta).
// gaps insets each display's usable frame before the layout is planned.
func performActiveAppMultiWindow(action string, disabledApps []string, cascadeDelta float64, gaps screenEdgeGaps, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), applied func(historyWindow, Rect)) error {
	return performActiveAppMultiWindowExcluding(action, disabledApps, cascadeDelta, gaps, open, getDisplays, applied, nil)
}

// performActiveAppMultiWindowExcluding is performActiveAppMultiWindow with the
// candidate exclusion supplied.
func performActiveAppMultiWindowExcluding(action string, disabledApps []string, cascadeDelta float64, gaps screenEdgeGaps, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), applied func(historyWindow, Rect), exclude windowExclusion) error {
	focused, err := open()
	if err != nil {
		return err
	}
	defer focused.Close()
	if err := checkApplicationAllowed(focused, disabledApps); err != nil {
		return err
	}
	provider, ok := focused.(applicationWindowProvider)
	if !ok {
		return fmt.Errorf("%s requires focused application window enumeration", action)
	}
	displays, primary, err := getDisplays()
	if err != nil {
		return err
	}
	displays = applyScreenEdgeGaps(displays, primary, gaps)
	if len(displays) == 0 {
		return errNoDisplays
	}
	selectedDisplay := BestDisplay(focused.Frame(), displays, primary)
	windows, err := provider.ApplicationWindows()
	if err != nil {
		closeHistoryWindows(windows)
		return err
	}
	windows = excludeWindows(windows, exclude)
	return arrangeApplicationWindows(action, windows, displays, primary, selectedDisplay, displays[selectedDisplay].Visible, cascadeDelta, applied)
}

// performAllWindowsMultiWindow implements tile-all, cascade-all and reverse-all. The focused
// window identifies the display and is the only application whose exclusion
// applies; windows of other applications are not filtered by disabledApps.
// Enumeration is not limited to the focused application or to the current Space.
func performAllWindowsMultiWindow(action string, disabledApps []string, cascadeDelta float64, gaps screenEdgeGaps, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), applied func(historyWindow, Rect)) error {
	return performAllWindowsMultiWindowExcluding(action, disabledApps, cascadeDelta, gaps, open, getDisplays, applied, nil)
}

// performAllWindowsMultiWindowExcluding is performAllWindowsMultiWindow with the
// candidate exclusion supplied.
func performAllWindowsMultiWindowExcluding(action string, disabledApps []string, cascadeDelta float64, gaps screenEdgeGaps, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), applied func(historyWindow, Rect), exclude windowExclusion) error {
	ctx, err := openAllWindowsContext(action, disabledApps, gaps, open, getDisplays)
	if err != nil {
		return err
	}
	defer ctx.focused.Close()
	enumerate := ctx.provider.AllWindows
	if action == "reverse-all" {
		if p, ok := ctx.focused.(unfilteredWindowsProvider); ok {
			enumerate = p.AllWindowsUnfiltered
		}
	}
	windows, err := enumerate()
	if err != nil {
		closeHistoryWindows(windows)
		return err
	}
	windows = excludeWindows(windows, exclude)
	return arrangeApplicationWindows(action, windows, ctx.displays, ctx.primary, ctx.selected, ctx.displays[ctx.selected].Visible, cascadeDelta, applied)
}

// allWindowsContext is the focused-window prelude shared by the all-application
// actions: the focused handle (which the caller closes), its enumeration
// provider, the gap-adjusted displays and the display the focused window is on.
type allWindowsContext struct {
	focused  historyWindow
	provider allWindowsProvider
	displays []Display
	primary  int
	selected int
}

// openAllWindowsContext performs the checks before enumeration. On error the
// focused handle is already closed.
func openAllWindowsContext(action string, disabledApps []string, gaps screenEdgeGaps, open func() (historyWindow, error), getDisplays func() ([]Display, int, error)) (allWindowsContext, error) {
	focused, err := open()
	if err != nil {
		return allWindowsContext{}, err
	}
	fail := func(err error) (allWindowsContext, error) {
		focused.Close()
		return allWindowsContext{}, err
	}
	if err := checkApplicationAllowed(focused, disabledApps); err != nil {
		return fail(err)
	}
	provider, ok := focused.(allWindowsProvider)
	if !ok {
		return fail(fmt.Errorf("%s requires all-application window enumeration", action))
	}
	displays, primary, err := getDisplays()
	if err != nil {
		return fail(err)
	}
	displays = applyScreenEdgeGaps(displays, primary, gaps)
	if len(displays) == 0 {
		return fail(errNoDisplays)
	}
	return allWindowsContext{focused: focused, provider: provider, displays: displays, primary: primary, selected: BestDisplay(focused.Frame(), displays, primary)}, nil
}

// performGridTiling implements tile-rows and tile-columns. It uses the same
// windows as tile-all, arranged in the grid of GridTiling. Each display keeps
// its last stage in options.states, so repeats cycle through the stages.
// Constrained placements are learned from, not reported as failures; other
// placement errors are reported after every window has been attempted.
func performGridTiling(action string, disabledApps []string, gaps screenEdgeGaps, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), options gridTilingOptions, applied func(historyWindow, Rect), exclude windowExclusion) error {
	direction := gridRows
	if action == "tile-columns" {
		direction = gridColumns
	} else if action != "tile-rows" {
		return fmt.Errorf("unsupported grid tiling action: %s", action)
	}
	ctx, err := openAllWindowsContext(action, disabledApps, gaps, open, getDisplays)
	if err != nil {
		return err
	}
	defer ctx.focused.Close()
	windows, err := ctx.provider.AllWindows()
	if err != nil {
		closeHistoryWindows(windows)
		return err
	}
	windows = excludeWindows(windows, exclude)
	defer closeHistoryWindows(windows)
	var eligible []historyWindow
	if gaps.CombinedDisplays {
		eligible = windowsOnAnyDisplay(windows, ctx.displays)
	} else {
		eligible = eligibleWindowsOnDisplay(windows, ctx.displays, ctx.primary, ctx.selected)
	}
	// The CG list is read after the Accessibility enumeration, not in the same
	// instant as upstream's forced refresh. Windows dropped here are still in
	// windows, so the deferred close above releases them.
	if lister, ok := ctx.provider.(visibleWindowLister); ok {
		if visible, ok := lister.VisibleWindowRecords(); ok {
			eligible = windowsOnCurrentSpace(eligible, ctx.focused, visible)
		}
	}
	if len(eligible) == 0 {
		if gaps.CombinedDisplays {
			return skipped(skipNoEligibleWindow, fmt.Errorf("%s found no eligible windows on any display", action))
		}
		return skipped(skipNoEligibleWindow, fmt.Errorf("%s found no eligible windows on the focused display", action))
	}
	bounds := boundsOf(ctx.displays[ctx.selected].Visible)
	if bounds.extent(gridRows) <= 0 || bounds.extent(gridColumns) <= 0 {
		return fmt.Errorf("%s requires a focused display with positive dimensions", action)
	}
	gridOrder(eligible, historyWindow.Frame, direction)

	observed := make([]Rect, len(eligible))
	constraints := make([]gridWindowConstraints, len(eligible))
	for index, window := range eligible {
		observed[index] = boundsOf(window.Frame()).rect()
		constraints[index] = gridConstraintsOf(window, bounds)
	}

	states := options.states
	if states == nil {
		states = map[int]gridState{}
	}
	var previous *gridState
	if state, ok := states[ctx.selected]; ok {
		previous = &state
	}
	var failures []error
	setFrame := func(index int, target Rect) (Rect, bool) {
		err := eligible[index].Apply(target)
		if err == nil {
			return target, true
		}
		var constrained *constrainedPlacementError
		if errors.As(err, &constrained) {
			return boundsOf(constrained.Actual).rect(), true
		}
		failures = append(failures, fmt.Errorf("window %d: %w", index+1, err))
		return unknownFrame(), false
	}
	state := gridPerform(observed, bounds, direction, options.limit(direction), constraints, previous, setFrame)
	states[ctx.selected] = state
	for index, window := range eligible {
		if frame := state.frames[index]; !isUnknownFrame(frame) && applied != nil {
			applied(window, frame)
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("%s placement failures: %w", action, errors.Join(failures...))
	}
	return nil
}

// gridConstraintsOf reads a window's resizability and minimum size, as upstream
// does, and seeds its grid constraints from them. A window that does not report
// traits, or whose read fails (which reports resizable with no minimum), keeps
// the unconstrained range. Application clamps are still learned from achieved
// frames by apply.
func gridConstraintsOf(window historyWindow, bounds gridBounds) gridWindowConstraints {
	traits := coop.WindowTraits{Resizable: true}
	if r, ok := window.(resizableWindow); ok {
		traits = r.traits()
	}
	return gridConstraintsFor(traits, window.Frame(), bounds)
}

// eligibleWindowsOnDisplay keeps the windows that overlap the selected display
// and whose best display is that display, preserving their order.
func eligibleWindowsOnDisplay(windows []historyWindow, displays []Display, primary, selected int) []historyWindow {
	eligible := make([]historyWindow, 0, len(windows))
	for _, window := range windows {
		if overlapArea(window.Frame(), displays[selected].Frame) > 0 && BestDisplay(window.Frame(), displays, primary) == selected {
			eligible = append(eligible, window)
		}
	}
	return eligible
}

// windowsOnAnyDisplay keeps the windows that overlap any display, preserving
// their order. Combined display mode uses it for tile-rows and tile-columns.
func windowsOnAnyDisplay(windows []historyWindow, displays []Display) []historyWindow {
	eligible := make([]historyWindow, 0, len(windows))
	for _, window := range windows {
		for _, d := range displays {
			if overlapArea(window.Frame(), d.Frame) > 0 {
				eligible = append(eligible, window)
				break
			}
		}
	}
	return eligible
}

// sortByPIDDescending stably orders items so that higher process IDs come first.
// Items with equal process IDs keep their relative order.
func sortByPIDDescending[T any](items []T, pid func(T) int) {
	sort.SliceStable(items, func(i, j int) bool { return pid(items[i]) > pid(items[j]) })
}

// arrangeApplicationWindows preserves native AX order while filtering to the
// selected display, then attempts every planned frame. It owns all handles.
// cascadeDelta is used only by the cascade actions.
func arrangeApplicationWindows(action string, windows []historyWindow, displays []Display, primary, selected int, bounds Rect, cascadeDelta float64, applied func(historyWindow, Rect)) error {
	defer closeHistoryWindows(windows)
	if len(displays) == 0 || selected < 0 || selected >= len(displays) {
		return errNoDisplays
	}
	eligible := eligibleWindowsOnDisplay(windows, displays, primary, selected)
	if len(eligible) == 0 {
		return skipped(skipNoEligibleWindow, fmt.Errorf("%s found no eligible windows on the focused display", action))
	}
	var frames []Rect
	var err error
	inputFrames := make([]Rect, len(eligible))
	for i, window := range eligible {
		inputFrames[i] = window.Frame()
	}
	switch action {
	case "tile-active-app", "tile-all":
		frames, err = PlanWindowFrames(bounds, len(eligible))
	case "cascade-active-app":
		frames, err = PlanCascadeActiveAppFrames(bounds, inputFrames, cascadeDelta)
	case "cascade-all":
		frames, err = PlanCascadeAllFrames(bounds, inputFrames, cascadeDelta)
	case "reverse-all":
		frames, err = PlanReverseAllFrames(bounds, inputFrames)
	default:
		return fmt.Errorf("unsupported active-app arrangement: %s", action)
	}
	if err != nil {
		return err
	}
	// Cascade rotates the first window to the end, matching Rectangle's stack
	// policy. Carry handles in that same planned order for per-window effects.
	if action == "cascade-active-app" && len(eligible) > 1 {
		eligible = append(append([]historyWindow{}, eligible[1:]...), eligible[0])
	}
	// Both cascades bring each window to the front after its write attempt, as
	// upstream's cascadeWindow does whether or not setFrame succeeded. The planned
	// order runs last, so the last window placed ends up frontmost.
	bringsToFront := action == "cascade-all" || action == "cascade-active-app"
	var failures []error
	for i, window := range eligible {
		err := window.Apply(frames[i])
		if bringsToFront {
			bringWindowToFront(window)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("window %d: %w", i+1, err))
			continue
		}
		if applied != nil {
			applied(window, frames[i])
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("%s placement failures: %w", action, errors.Join(failures...))
	}
	return nil
}

// bringWindowToFront brings a window that supports it to the front. Placement has
// already been attempted, so a bring-to-front failure is deliberately ignored.
func bringWindowToFront(window historyWindow) {
	if bringer, ok := window.(frontBringableWindow); ok {
		_ = bringer.BringToFront()
	}
}

func closeHistoryWindows(windows []historyWindow) {
	for _, window := range windows {
		if window != nil {
			window.Close()
		}
	}
}
