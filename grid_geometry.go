package main

// gridPlacement locates one grid action in a cols x rows grid of its
// orientation, as the pinned Rectangle calculations place it. col and row count
// from the left and the top. A cell is anchored to one edge on each axis, and
// the anchor decides where the division remainder falls: xRight anchors the cell
// to the right edge (its x is maxX - width) where it would otherwise sit at
// col * width from the left, and yBottom anchors it to the bottom edge, where
// its y is maxY - (rows - row) * height rather than row * height from the top.
// Upstream mixes the anchors per action and per orientation (for example the
// middle row of the ninths and of the portrait sixths is bottom-anchored), so
// the table reproduces them; TestGridGeometryMatchesUpstreamFormulas checks every
// entry against the upstream statements.
type gridPlacement struct {
	col, row        int
	xRight, yBottom bool
}

// gridPlacements maps an action to its landscape and portrait placement.
var gridPlacements = map[string][2]gridPlacement{
	"top-left-sixth":                      {{0, 0, false, false}, {0, 0, false, false}},
	"top-center-sixth":                    {{1, 0, false, false}, {0, 1, false, true}},
	"top-right-sixth":                     {{0, 0, true, false}, {1, 0, false, false}},
	"bottom-left-sixth":                   {{0, 1, false, true}, {0, 2, false, true}},
	"bottom-center-sixth":                 {{1, 1, false, true}, {1, 1, false, true}},
	"bottom-right-sixth":                  {{0, 1, true, true}, {0, 2, true, true}},
	"top-left-eighth":                     {{0, 0, false, false}, {0, 0, false, false}},
	"top-center-left-eighth":              {{1, 0, false, false}, {1, 0, false, false}},
	"top-center-right-eighth":             {{2, 0, false, false}, {0, 1, false, false}},
	"top-right-eighth":                    {{3, 0, false, false}, {1, 1, false, false}},
	"bottom-left-eighth":                  {{0, 1, false, true}, {0, 2, false, false}},
	"bottom-center-left-eighth":           {{1, 1, false, true}, {1, 2, false, false}},
	"bottom-center-right-eighth":          {{2, 1, false, true}, {0, 3, false, true}},
	"bottom-right-eighth":                 {{3, 1, false, true}, {1, 3, false, true}},
	"top-left-ninth":                      {{0, 0, false, false}, {0, 0, false, false}},
	"top-center-ninth":                    {{1, 0, false, false}, {1, 0, false, false}},
	"top-right-ninth":                     {{0, 0, true, false}, {0, 0, true, false}},
	"middle-left-ninth":                   {{0, 1, false, true}, {0, 1, false, true}},
	"middle-center-ninth":                 {{1, 1, false, true}, {1, 1, false, true}},
	"middle-right-ninth":                  {{0, 1, true, true}, {0, 1, true, true}},
	"bottom-left-ninth":                   {{0, 2, false, true}, {0, 2, false, true}},
	"bottom-center-ninth":                 {{1, 2, false, true}, {1, 2, false, true}},
	"bottom-right-ninth":                  {{0, 2, true, true}, {0, 2, true, true}},
	"top-left-twelfth":                    {{0, 0, false, false}, {0, 0, false, false}},
	"top-center-left-twelfth":             {{1, 0, false, false}, {1, 0, false, false}},
	"top-center-right-twelfth":            {{2, 0, false, false}, {2, 0, false, false}},
	"top-right-twelfth":                   {{3, 0, false, false}, {0, 1, false, false}},
	"middle-left-twelfth":                 {{0, 1, false, true}, {1, 1, false, false}},
	"middle-center-left-twelfth":          {{1, 1, false, true}, {2, 1, false, false}},
	"middle-center-right-twelfth":         {{2, 1, false, true}, {0, 2, false, false}},
	"middle-right-twelfth":                {{3, 1, false, true}, {1, 2, false, false}},
	"bottom-left-twelfth":                 {{0, 2, false, true}, {2, 2, false, false}},
	"bottom-center-left-twelfth":          {{1, 2, false, true}, {0, 3, false, true}},
	"bottom-center-right-twelfth":         {{2, 2, false, true}, {1, 3, false, true}},
	"bottom-right-twelfth":                {{3, 2, false, true}, {2, 3, false, true}},
	"top-left-sixteenth":                  {{0, 0, false, false}, {0, 0, false, false}},
	"top-center-left-sixteenth":           {{1, 0, false, false}, {1, 0, false, false}},
	"top-center-right-sixteenth":          {{2, 0, false, false}, {2, 0, false, false}},
	"top-right-sixteenth":                 {{3, 0, false, false}, {3, 0, false, false}},
	"upper-middle-left-sixteenth":         {{0, 1, false, false}, {0, 1, false, false}},
	"upper-middle-center-left-sixteenth":  {{1, 1, false, false}, {1, 1, false, false}},
	"upper-middle-center-right-sixteenth": {{2, 1, false, false}, {2, 1, false, false}},
	"upper-middle-right-sixteenth":        {{3, 1, false, false}, {3, 1, false, false}},
	"lower-middle-left-sixteenth":         {{0, 2, false, true}, {0, 2, false, true}},
	"lower-middle-center-left-sixteenth":  {{1, 2, false, true}, {1, 2, false, true}},
	"lower-middle-center-right-sixteenth": {{2, 2, false, true}, {2, 2, false, true}},
	"lower-middle-right-sixteenth":        {{3, 2, false, true}, {3, 2, false, true}},
	"bottom-left-sixteenth":               {{0, 3, false, true}, {0, 3, false, true}},
	"bottom-center-left-sixteenth":        {{1, 3, false, true}, {1, 3, false, true}},
	"bottom-center-right-sixteenth":       {{2, 3, false, true}, {2, 3, false, true}},
	"bottom-right-sixteenth":              {{3, 3, false, true}, {3, 3, false, true}},
}
