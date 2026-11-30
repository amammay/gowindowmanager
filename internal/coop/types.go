// Package coop is the pure planner and geometry of cooperative corner resize: the
// classification of actions, the configured and cycle frames, the cleanup source
// and target selection, and the planner that decides which neighbouring windows
// give up or take room. Frames are geometry.Rect in the caller's coordinate space,
// and nothing here touches a window, a history or a display: the caller passes in
// what the planner reads and applies what it returns.
package coop

import "github.com/amammay/gowindowmanager/internal/geometry"

// Rect is the rectangle the planner computes with. It is geometry.Rect itself,
// so callers in the main package convert their own Rect at the boundary.
type Rect = geometry.Rect

// Split is the leading-side fraction of the horizontal and vertical splits of a
// screen. A value of .5 is the even split.
type Split struct{ Horizontal, Vertical float64 }

// Corner cycle expansion axes and modes. The horizontal and vertical values are
// also the axis an expansion runs along; display orientation is a mode only, and
// CornerCycleAxisFor resolves it to an axis. These match Rectangle's
// CornerCycleExpansionMode enum.
const (
	ExpansionHorizontal         = 0
	ExpansionVertical           = 1
	ExpansionDisplayOrientation = 2
)

// CornerCycleAxisFor ports CornerCycleExpansionMode.axis(for:): the display
// orientation mode expands horizontally on a landscape screen frame (wider than
// tall) and vertically otherwise; the other modes are their own axis.
func CornerCycleAxisFor(mode int, screen Rect) int {
	switch mode {
	case ExpansionVertical:
		return ExpansionVertical
	case ExpansionDisplayOrientation:
		if screen.Width > screen.Height {
			return ExpansionHorizontal
		}
		return ExpansionVertical
	default:
		return ExpansionHorizontal
	}
}

// GapEdges records which edges of a frame are shared with a neighbouring window,
// so a gap is not applied there.
type GapEdges struct {
	Top, Bottom, Left, Right bool
}

// WindowTraits is what the coordinator reads from a window's Accessibility
// attributes. A nil MinimumSize is a window that reports none.
type WindowTraits struct {
	Resizable    bool
	MinimumSize  *Size
	SystemDialog bool
}
