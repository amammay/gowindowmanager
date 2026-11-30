package snapdrag

import "github.com/amammay/gowindowmanager/internal/geometry"

// ScreenFramesToCocoa converts display frames from the flipped, top-left space
// to Cocoa's bottom-left space, and returns the flipped top edge that the
// conversion uses. The primary display is the one at the origin of Cocoa space,
// which rg_displays reports as NSScreen.screens[0]; an out-of-range primary is
// treated as the first display. Its flipped maxY is the top edge, so a Cocoa Y
// is top minus a flipped maxY. The frames keep the order of the input.
func ScreenFramesToCocoa(frames []geometry.Rect, primary int) ([]geometry.Rect, float64) {
	if primary < 0 || primary >= len(frames) {
		primary = 0
	}
	top := frames[primary].EndY()
	out := make([]geometry.Rect, len(frames))
	for i, f := range frames {
		out[i] = geometry.Rect{X: f.X, Y: top - f.EndY(), Width: f.Width, Height: f.Height}
	}
	return out, top
}
