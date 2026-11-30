package main

import "github.com/amammay/gowindowmanager/internal/geometry"

// Pure drag-snap area resolver (snap_areas*.go), ported from Rectangle at commit adbc8a0:
//   Rectangle/Snapping/SnapEdgeDetection.swift       (direction at point)
//   Rectangle/Snapping/SnapAreaModel.swift           (default maps, Directional,
//                                                     SnapAreaOption, migrate)
//   Rectangle/Snapping/CompoundSnapArea/*.swift      (CompoundSnapArea and its 11
//                                                     calculations)
//   Rectangle/Snapping/SnappingManager.swift         (snapAreaContainingCursor,
//                                                     directionalLocationOfCursor,
//                                                     and the Todo exception)
//
// Coordinates are upstream's Cocoa space: origin bottom-left, y increasing
// upward. The comparisons, floor() of widths and heights, and midX match the
// Swift line for line. Conversion to this project's top-left Accessibility
// coordinates is left to a later slice. Nothing here reads settings or native
// state; every input arrives through snapAreaOptions and the screen frames.
//
//   snap_areas.go          geometry, directions, options and areas
//   snap_areas_actions.go  the action names the resolver returns
//   snap_areas_options.go  default maps, options from settings and migration
//   snap_areas_compound.go compound areas: halves, thirds and fourths
//   snap_areas_grid.go     compound areas: sixths and eighths
//   snap_areas_resolve.go  edge detection and the lookup under the cursor

// snapFrame is an NSRect in Cocoa coordinates: X and Y are the bottom-left corner.
type snapFrame struct{ X, Y, W, H float64 }

// snapPoint is a geometry.Point as a local defined type, so its positional literals
// stay local and vet's composite-literal check does not apply to them, as with Rect.
type snapPoint geometry.Point

func (f snapFrame) minX() float64 { return f.X }

func (f snapFrame) maxX() float64 { return f.X + f.W }

func (f snapFrame) minY() float64 { return f.Y }

func (f snapFrame) maxY() float64 { return f.Y + f.H }

func (f snapFrame) midX() float64 { return f.X + f.W/2 }

// isLandscape is upstream's CGRect.isLandscape: width strictly greater than height.
func (f snapFrame) isLandscape() bool { return f.W > f.H }

// directional is upstream's Directional. The raw values match upstream; zero
// is not a direction and is used only as "none".
type directional int

const (
	dirTopLeft directional = iota + 1
	dirTop
	dirTopRight
	dirLeft
	dirRight
	dirBottomLeft
	dirBottom
	dirBottomRight
	dirCenter
)

// snapAreaOption is upstream's SnapAreaOption bitmask, with the same bit values.
type snapAreaOption int

const (
	snapOptTop snapAreaOption = 1 << iota
	snapOptBottom
	snapOptLeft
	snapOptRight
	snapOptTopLeft
	snapOptTopRight
	snapOptBottomLeft
	snapOptBottomRight
	snapOptTopLeftShort
	snapOptTopRightShort
	snapOptBottomLeftShort
	snapOptBottomRightShort
)

// allSnapAreaOptions is every bit defined by snapAreaOption: the twelve snap areas.
const allSnapAreaOptions = snapOptBottomRightShort<<1 - 1

// contains reports whether every bit of x is set in o, as OptionSet.contains does.
func (o snapAreaOption) contains(x snapAreaOption) bool { return o&x == x }

// displayOrientation is upstream's DisplayOrientation.
type displayOrientation int

const (
	orientationLandscape displayOrientation = iota + 1
	orientationPortrait
)

// snapAreaConfig is upstream's SnapAreaConfig. Exactly one of compound or action
// is normally set; action wins when both are, as in SnappingManager.
type snapAreaConfig struct {
	compound compoundSnapArea
	action   string
}

// snapArea is upstream's SnapArea. Screen indexes the screens slice that was
// passed to snapAreaContainingCursor, and Action is this project's action name.
type snapArea struct {
	Screen      int
	Directional directional
	Action      string
}

// snapInsets are the snap-edge margins, upstream's NSEdgeInsets.
type snapInsets struct{ Top, Bottom, Left, Right float64 }

// snapAreaOptions carries every input upstream reads from Defaults and from the
// window being dragged. Defaults returns upstream's values.
type snapAreaOptions struct {
	MarginTop, MarginBottom, MarginLeft, MarginRight float64
	CornerSize, ShortEdgeSize, EarlyDistance         float64
	Ignored                                          snapAreaOption
	Landscape, Portrait                              map[directional]snapAreaConfig
	// TodoActive is todo && todoMode && the dragged window is the Todo window.
	TodoActive bool
	TodoSide   todoSide
}
