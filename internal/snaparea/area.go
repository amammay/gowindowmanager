// Package snaparea is the pure drag-snap area model: the area definitions, the
// compound and grid areas, the options and the default and migrated maps, and
// the resolution of the area under a point. It is ported from Rectangle at commit
// adbc8a0:
//
//	Rectangle/Snapping/SnapEdgeDetection.swift       (direction at point)
//	Rectangle/Snapping/SnapAreaModel.swift           (default maps, Directional,
//	                                                  SnapAreaOption, migrate)
//	Rectangle/Snapping/CompoundSnapArea/*.swift      (CompoundSnapArea and its 11
//	                                                  calculations)
//	Rectangle/Snapping/SnappingManager.swift         (ResolveAt,
//	                                                  DirectionalAt,
//	                                                  and the Todo exception)
//
// Coordinates are upstream's Cocoa space: origin bottom-left, y increasing
// upward. The comparisons, floor() of widths and heights, and MidX match the
// Swift line for line. Conversion to this project's top-left Accessibility
// coordinates is left to the caller. Nothing here calls native code or reads settings;
// every input arrives through Options and the screen frames, and the caller in
// package main builds Options from the settings snapshot and supplies the Todo state.
//
//	area.go     geometry, directions, options and areas
//	actions.go  the action names the resolver returns
//	options.go  default maps, options and migration
//	compound.go compound areas: halves, thirds and fourths
//	grid.go     compound areas: sixths and eighths
//	resolve.go  edge detection and the lookup under the cursor
package snaparea

import "github.com/amammay/gowindowmanager/internal/geometry"

// Frame is an NSRect in Cocoa coordinates: X and Y are the bottom-left corner.
type Frame struct{ X, Y, W, H float64 }

// Point is a geometry.Point as a local defined type, so its positional literals
// stay local and vet's composite-literal check does not apply to them, as with Rect.
type Point geometry.Point

// MinX returns the smallest x coordinate, as CGRect.minX.
func (f Frame) MinX() float64 { return f.X }

// MaxX returns the largest x coordinate, as CGRect.maxX.
func (f Frame) MaxX() float64 { return f.X + f.W }

// MinY returns the smallest y coordinate, as CGRect.minY.
func (f Frame) MinY() float64 { return f.Y }

// MaxY returns the largest y coordinate, as CGRect.maxY.
func (f Frame) MaxY() float64 { return f.Y + f.H }

// MidX returns the x coordinate of the center, as CGRect.midX.
func (f Frame) MidX() float64 { return f.X + f.W/2 }

// IsLandscape is upstream's CGRect.IsLandscape: width strictly greater than height.
func (f Frame) IsLandscape() bool { return f.W > f.H }

// Directional is upstream's Directional. The raw values match upstream; zero
// is not a direction and is used only as "none".
type Directional int

const (
	DirTopLeft Directional = iota + 1
	DirTop
	DirTopRight
	DirLeft
	DirRight
	DirBottomLeft
	DirBottom
	DirBottomRight
	DirCenter
)

// Option is upstream's SnapAreaOption bitmask, with the same bit values.
type Option int

const (
	OptTop Option = 1 << iota
	OptBottom
	OptLeft
	OptRight
	OptTopLeft
	OptTopRight
	OptBottomLeft
	OptBottomRight
	OptTopLeftShort
	OptTopRightShort
	OptBottomLeftShort
	OptBottomRightShort
)

// AllOptions is every bit defined by Option: the twelve snap areas.
const AllOptions = OptBottomRightShort<<1 - 1

// contains reports whether every bit of x is set in o, as OptionSet.contains does.
func (o Option) contains(x Option) bool { return o&x == x }

// Orientation is upstream's DisplayOrientation.
type Orientation int

const (
	OrientationLandscape Orientation = iota + 1
	OrientationPortrait
)

// Config is upstream's SnapAreaConfig. Exactly one of compound or action
// is normally set; action wins when both are, as in SnappingManager.
type Config struct {
	Compound CompoundArea
	Action   string
}

// Area is upstream's SnapArea. Screen indexes the screens slice that was
// passed to ResolveAt, and Action is this project's action name.
type Area struct {
	Screen      int
	Directional Directional
	Action      string
}

// Insets are the snap-edge margins, upstream's NSEdgeInsets.
type Insets struct{ Top, Bottom, Left, Right float64 }

// TodoSide is upstream's TodoSidebarSide. The raw values match upstream:
// TodoSideRight (1, the default) and TodoSideLeft (2).
type TodoSide int

const (
	TodoSideRight TodoSide = 1
	TodoSideLeft  TodoSide = 2
)

// Options carries every input upstream reads from Defaults and from the
// window being dragged. Defaults returns upstream's values.
type Options struct {
	MarginTop, MarginBottom, MarginLeft, MarginRight float64
	CornerSize, ShortEdgeSize, EarlyDistance         float64
	Ignored                                          Option
	Landscape, Portrait                              map[Directional]Config
	// TodoActive is todo && todoMode && the dragged window is the Todo window.
	TodoActive bool
	TodoSide   TodoSide
}
