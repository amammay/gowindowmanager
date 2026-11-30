package displaylayout

import "github.com/amammay/gowindowmanager/internal/geometry"

// Transfer ports Rectangle's edge-preserving per-axis display transfer:
// touching both edges spans the destination; one edge preserves its inset;
// otherwise size and relative center are retained. Oversize windows are clamped.
func Transfer(window, source, destination geometry.Rect, tolerance float64) geometry.Rect {
	if source.Width <= 0 || source.Height <= 0 || destination.Width <= 0 || destination.Height <= 0 {
		return window
	}
	x := transferAxis(window.X, window.Width, source.X, source.Width, destination.X, destination.Width, tolerance)
	y := transferAxis(window.Y, window.Height, source.Y, source.Height, destination.Y, destination.Height, tolerance)
	if (source.Width > source.Height && destination.Height > destination.Width) || (source.Height > source.Width && destination.Width > destination.Height) {
		if x.both && y.oneEdge {
			if window.Width < x.length {
				x = axisSpan{origin: destination.X + (destination.Width-window.Width)/2, length: window.Width, both: true}
			}
		}
		if y.both && x.oneEdge {
			if window.Height < y.length {
				y = axisSpan{origin: destination.Y + (destination.Height-window.Height)/2, length: window.Height, both: true}
			}
		}
	}
	return geometry.Rect{X: x.origin, Y: y.origin, Width: x.length, Height: y.length}
}

type axisSpan struct {
	origin, length float64
	both, oneEdge  bool
}

func transferAxis(pos, size, src, srcSize, dst, dstSize, tol float64) axisSpan {
	if srcSize <= 0 || dstSize <= 0 {
		return axisSpan{origin: pos, length: size}
	}
	start := pos - src
	end := src + srcSize - (pos + size)
	atStart, atEnd := start <= tol, end <= tol
	if atStart && atEnd {
		s := clamp(start, 0, dstSize/2)
		e := clamp(end, 0, dstSize/2)
		return axisSpan{dst + s, dstSize - s - e, true, false}
	}
	length := min(size, dstSize)
	slack := dstSize - length
	if atStart {
		return axisSpan{dst + clamp(start, 0, slack), length, false, true}
	}
	if atEnd {
		return axisSpan{dst + dstSize - length - clamp(end, 0, slack), length, false, true}
	}
	center := (pos + size/2 - src) / srcSize
	origin := dst + center*dstSize - length/2
	return axisSpan{clamp(origin, dst, dst+slack), length, false, false}
}

func clamp(v, lo, hi float64) float64 { return min(max(v, lo), hi) }
