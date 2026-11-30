package main

import "math"

// The fixed-shape calculations: centering, almost maximize, specified size,
// thirds/fourths bands, corner thirds, grid cells and directional moves.

// centerOffsetY is the distance from the top of a span of the given height to
// the top of a window of height size centered in it. Upstream centers in
// bottom-origin coordinates, y = round((span-size)/2) above the bottom, and
// flips the result; in this package's top-origin coordinates that is
// (span-size) - round((span-size)/2), which differs from round((span-size)/2)
// by one point whenever span-size is an odd number of points (or any
// half-point). Horizontal centering needs no flip.
func centerOffsetY(span, size float64) float64 {
	d := span - size
	return d - math.Round(d/2)
}

// almostMaximizeRect is a port of Rectangle's AlmostMaximizeCalculation. Each
// fraction applies to the visible frame; a value that is not in (0, 1] selects
// upstream's 0.9 fallback. The result is centered on frame.
func almostMaximizeRect(frame Rect, widthFraction, heightFraction float64) Rect {
	if !(widthFraction > 0 && widthFraction <= 1) {
		widthFraction = .9
	}
	if !(heightFraction > 0 && heightFraction <= 1) {
		heightFraction = .9
	}
	w := math.Round(frame.Width * widthFraction)
	h := math.Round(frame.Height * heightFraction)
	return Rect{math.Round((frame.Width-w)/2) + frame.X, frame.Y + centerOffsetY(frame.Height, h), w, h}
}

// specifiedRect is a port of Rectangle's SpecifiedCalculation. A value <= 1 is a
// fraction of the visible frame; a larger width is rounded and capped to the
// visible width. A larger height is rounded but NOT capped to the visible
// height, matching upstream: an oversized height extends above and below the
// display as the centering formula gives. The result is centered on f.
func specifiedRect(frame Rect, width, height float64) Rect {
	h := frame.Height * height
	if height > 1 {
		h = math.Round(height)
	}
	w := frame.Width * width
	if width > 1 {
		w = min(frame.Width, math.Round(width))
	}
	x := math.Round((frame.Width-w)/2) + frame.X
	y := frame.Y + centerOffsetY(frame.Height, h)
	return Rect{x, y, w, h}
}

func centeredBand(f Rect, axis int, fraction float64) Rect {
	if axis == 0 {
		w := math.Round(f.Width * fraction)
		return Rect{f.X + math.Round((f.Width-w)/2), f.Y, w, f.Height}
	}
	h := math.Round(f.Height * fraction)
	// Upstream centers in bottom-origin coordinates, so the top offset mirrors the rounding.
	return Rect{f.X, f.Y + centerOffsetY(f.Height, h), f.Width, h}
}

// centerHalfCycleRect is Rectangle's CenterHalfCalculation for one cycle
// size: a centered band covering fraction of the visible frame, along the
// width on a landscape frame and along the height otherwise.
func centerHalfCycleRect(f Rect, fraction float64) Rect {
	return centeredBand(f, orientationAxis(f), fraction)
}

func axisBand(f Rect, axis, count, index int) Rect {
	length := sideLength(f, axis)
	start := math.Floor(length * float64(index) / float64(count))
	end := math.Floor(length * float64(index+1) / float64(count))
	if axis == 0 {
		return Rect{f.X + start, f.Y, end - start, f.Height}
	}
	return Rect{f.X, f.Y + start, f.Width, end - start}
}

// bandSpan places the band of a third, two-thirds, fourth or three-fourths
// action along a side of the given length, measured from the leading (left or
// top) edge as the landscape statements of the pinned calculations measure it.
// The centered bands are measured from the bottom edge in Cocoa coordinates, so
// a vertical band mirrors its start (mirrored); the division remainders fall
// where upstream's floor and unfloored terms put them.
func bandSpan(length float64, d ActionDefinition) (start, size float64, mirrored bool) {
	switch d.count {
	case 3:
		switch {
		case d.span < .5 && d.index == 1:
			// The center third fills what the first and last thirds leave.
			third := math.Floor(length / 3)
			return third, length - third*2, true
		case d.span < .5:
			size = math.Floor(length / 3)
		case d.index == 1:
			size = math.Floor(length/3) * 2
			return math.Floor((length - size) / 2), size, true
		default:
			size = math.Floor(length * 2 / 3)
		}
	case 4:
		switch {
		case d.span < .5:
			size = math.Floor(length / 4)
			if d.index > 0 && d.index < 3 {
				return size * float64(d.index), size, false
			}
		case d.index == 1:
			return math.Floor(length/4) / 2, length / 4 * 3, true
		default:
			size = math.Floor(length * 3 / 4)
		}
	}
	if d.index == d.count-1 {
		return length - size, size, false
	}
	return 0, size, false
}

func orientedBand(f Rect, axis int, d ActionDefinition) Rect {
	length := sideLength(f, axis)
	start, size, mirrored := bandSpan(length, d)
	if axis == 0 {
		return Rect{f.X + start, f.Y, size, f.Height}
	}
	if mirrored {
		start = length - start - size
	}
	return Rect{f.X, f.Y + start, f.Width, size}
}

// cornerThirdRect is Rectangle's top/bottom left/right third: two thirds of the
// width by half the height on a landscape frame, half the width by two thirds
// of the height otherwise. The right cells start at an unfloored third (or
// half) of the width. Only the landscape top-left cell starts at the remainder
// of half the height, as upstream's maxY - height / 2 does. A portrait top cell
// stays in the visible frame; upstream's maxY - height / 3 puts it above the
// display.
func cornerThirdRect(f Rect, xside, yside int) Rect {
	var w, h, right float64
	top := f.Y
	if f.Width > f.Height {
		w, h, right = math.Floor(2.0*f.Width/3.0), math.Floor(f.Height/2.0), f.Width/3.0
		if xside < 0 {
			top = f.Y + f.Height/2.0 - h
		}
	} else {
		w, h, right = math.Floor(f.Width/2.0), math.Floor(2.0*f.Height/3.0), f.Width/2.0
	}
	x, y := f.X, top
	if xside > 0 {
		x = f.X + right
	}
	if yside > 0 {
		y = f.EndY() - h
	}
	return Rect{x, y, w, h}
}

func gridCell(f Rect, d ActionDefinition) Rect {
	cols, rows, orientation := d.colsLandscape, d.rowsLandscape, 0
	if f.Width <= f.Height {
		cols, rows, orientation = d.colsPortrait, d.rowsPortrait, 1
	}
	p := gridPlacements[d.Name][orientation]
	cellW, cellH := math.Floor(f.Width/float64(cols)), math.Floor(f.Height/float64(rows))
	x := f.X + cellW*float64(p.col)
	if p.xRight {
		x = f.EndX() - cellW
	}
	y := f.Y + cellH*float64(p.row)
	if p.yBottom {
		y = f.EndY() - cellH*float64(rows-p.row)
	}
	return Rect{x, y, cellW, cellH}
}

func centerExisting(w, f Rect) Rect {
	wid, hei := sizeWithin(w, f)
	return Rect{f.X + math.Round((f.Width-wid)/2), f.Y + centerOffsetY(f.Height, hei), wid, hei}
}

// moveWindow is Rectangle's directional move with the default centering on
// the other axis.
func moveWindow(w, f Rect, direction string) Rect {
	return moveWindowWithCentering(w, f, direction, true)
}

// moveWindowWithCentering is Rectangle's MoveLeftRightCalculation and
// MoveUpDownCalculation with the centeredDirectionalMove preference. When
// centered is false the window keeps its position on the other axis, unless
// it is at least as large as the bounds on that axis, in which case it is
// pinned to the start of the bounds as upstream does.
func moveWindowWithCentering(w, f Rect, direction string, centered bool) Rect {
	wid, hei := sizeWithin(w, f)
	x, y := w.X, w.Y
	switch direction {
	case "left", "right":
		if direction == "left" {
			x = f.X
		} else {
			x = f.EndX() - wid
		}
		if centered {
			y = f.Y + centerOffsetY(f.Height, hei)
		} else if w.Height >= f.Height {
			y = f.Y
		}
	case "up", "down":
		if direction == "up" {
			y = f.Y
		} else {
			y = f.EndY() - hei
		}
		if centered {
			x = f.X + math.Round((f.Width-wid)/2)
		} else if w.Width >= f.Width {
			x = f.X
		}
	}
	return Rect{x, y, wid, hei}
}

// moveWindowResized is Rectangle's directional move with the
// resizeOnDirectionalMove preference: the window is first resized along the
// move axis to floor(fraction * bounds) and then moved like
// moveWindowWithCentering. The other-axis size and the "at least as large as
// the bounds" pinning use the window's original size, as upstream does.
func moveWindowResized(w, f Rect, direction string, fraction float64, centered bool) Rect {
	switch direction {
	case "left", "right":
		w.Width = math.Floor(f.Width * fraction)
	case "up", "down":
		w.Height = math.Floor(f.Height * fraction)
	}
	return moveWindowWithCentering(w, f, direction, centered)
}
