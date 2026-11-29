package main

import "math"

// This file ports upstream StageUtil and the Stage Manager reservation of
// NSScreen.adjustedVisibleFrame. The rules are upstream's and are pure here: the
// strip's side, the reserved width, the strip's visibility per display and the
// group that holds a window. The reads of the system are behind stageSource, which
// native_system_darwin.go implements with rg_stage_state, rg_stage_groups and the window
// server's list, and which tests replace with a fake.
//
// Frames are in the flipped, top-left-origin space of the display frames. Upstream
// compares frames in Cocoa's bottom-left space; containment and the distances used
// here are the same in either space.

// stageStripSide is the side of the display the Stage Manager strip sits on.
type stageStripSide int

const (
	stageStripLeft stageStripSide = iota
	stageStripRight
)

// stageState is what the Stage Manager preferences say.
type stageState struct {
	// Enabled is com.apple.WindowManager's GloballyEnabled, false before macOS 13.
	Enabled bool
	// StripShow is the negation of AutoHide, false when AutoHide is absent.
	StripShow bool
	// Orientation is the Dock's orientation: 0 bottom or unset, 1 left, 2 right.
	Orientation int
	// RTL is set when the current locale reads right to left.
	RTL bool
}

// stageSource is the native surface of Stage Manager. Tests replace stageNative.
type stageSource interface {
	// State reads the preferences.
	State() stageState
	// StripWindowFrames are the frames of the on-screen windows owned by WindowManager.
	StripWindowFrames() []Rect
	// Groups are the window identifiers of each strip group on the display, or on any
	// display when display is nil.
	Groups(display *Rect) [][]uint32
}

// systemStage reads the system.
type systemStage struct{}

func (systemStage) State() stageState               { return nativeStageState() }
func (systemStage) StripWindowFrames() []Rect       { return nativeStageStripWindowFrames() }
func (systemStage) Groups(display *Rect) [][]uint32 { return nativeStageGroups(display) }

// defaultStageSize is upstream's stageSize default: the strip's width in points.
const defaultStageSize = 190

// stageNative is the source of every Stage Manager read.
var stageNative stageSource = systemStage{}

// stageStripSideFor is upstream's stageStripPosition: a Dock on the left puts the
// strip on the right, a Dock on the right puts it on the left, and the bottom, or no
// setting, puts it on the left unless the locale reads right to left.
func stageStripSideFor(orientation int, rtl bool) stageStripSide {
	switch orientation {
	case 1:
		return stageStripRight
	case 2:
		return stageStripLeft
	}
	if rtl {
		return stageStripRight
	}
	return stageStripLeft
}

// stageStripVisibility reports, for each display, whether its strip is visible. As
// upstream's isStageStripVisible does, each strip window belongs to the one display
// whose vertical extent contains it and whose edge on the strip's side is nearest; a
// display is visible when at least two strip windows belong to it, since a single
// window may be the one being dragged.
func stageStripVisibility(strip []Rect, displays []Display, side stageStripSide) []bool {
	counts := make([]int, len(displays))
	for _, w := range strip {
		best := -1
		bestDistance := 0.0
		for i, d := range displays {
			f := d.Frame
			if !(f.Y <= w.Y && w.Y+w.Height <= f.Y+f.Height) {
				continue
			}
			var distance float64
			if side == stageStripLeft {
				distance = math.Abs(w.X - f.X)
			} else {
				distance = math.Abs(f.X + f.Width - (w.X + w.Width))
			}
			if best < 0 || distance < bestDistance {
				best, bestDistance = i, distance
			}
		}
		if best >= 0 {
			counts[best]++
		}
	}
	visible := make([]bool, len(displays))
	for i, n := range counts {
		visible[i] = n >= 2
	}
	return visible
}

// stageReservedWidth is the strip's width on a usable frame of the given width: a
// stageSize below 1 is a fraction of that width, and any other value is points.
func stageReservedWidth(width, stageSize float64) float64 {
	if stageSize < 1 {
		return width * stageSize
	}
	return stageSize
}

// stageReservedVisible narrows a usable frame by the strip, as upstream's
// adjustedVisibleFrame does: a strip on the left moves the origin right by the
// reserved width, and either side narrows the width by it.
func stageReservedVisible(v Rect, stageSize float64, side stageStripSide) Rect {
	size := stageReservedWidth(v.Width, stageSize)
	if side == stageStripLeft {
		v.X += size
	}
	v.Width -= size
	return v
}

// stageGroupContaining returns the group that holds the window identifier.
func stageGroupContaining(groups [][]uint32, id uint32) ([]uint32, bool) {
	for _, group := range groups {
		if containsWindowID(group, id) {
			return group, true
		}
	}
	return nil, false
}

// stageStripState returns the strip's side and the visibility of each display, when
// Stage Manager shows its strip; otherwise it reports false, and nothing is reserved.
// A strip needs at least two windows, so the window list is read only then.
func stageStripState(displays []Display) (stageStripSide, []bool, bool) {
	state := stageNative.State()
	if !state.Enabled || !state.StripShow {
		return 0, nil, false
	}
	strip := stageNative.StripWindowFrames()
	if len(strip) < 2 {
		return 0, nil, false
	}
	side := stageStripSideFor(state.Orientation, state.RTL)
	return side, stageStripVisibility(strip, displays, side), true
}

// stageStripContains reports whether the window identifier is in a Stage Manager
// strip group, as upstream's canSnap checks with getStageStripWindowGroup. A window
// in a group cannot be snapped.
func stageStripContains(id uint32) bool {
	if !stageNative.State().Enabled {
		return false
	}
	_, ok := stageGroupContaining(stageNative.Groups(nil), id)
	return ok
}
