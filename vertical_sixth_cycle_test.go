package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sixthFrames runs presses of the named actions in a fresh session on one
// display whose visible frame is bounds and returns the frame after each.
func sixthFrames(t *testing.T, bounds Rect, cycle bool, mode SubsequentExecutionMode, actions ...string) []Rect {
	t.Helper()
	ds := []Display{{Frame: bounds, Visible: bounds}}
	a := fakeState("a", Rect{bounds.X + 5, bounds.Y + 5, 50, 50})
	backend := windowBackend(a, len(actions), ds)
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = mode
	s.verticalSixthsCycleTwelfths = cycle
	defer s.Close()
	frames := make([]Rect, 0, len(actions))
	for i, action := range actions {
		{
			err := s.Perform(action)
			require.NoErrorf(t, err, "%s step %d: %v", action, i+1, err)
		}
		frames = append(frames, a.frame)
	}
	return frames
}

func repeatAction(action string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = action
	}
	return out
}

// The tests below port upstream's VerticalSixthActionTests for #1968. Their
// Cocoa frames are converted to top-left coordinates: upstream's top half of a
// column has the larger y, here the smaller.
func TestVerticalSixthRepeatsCycleThroughWholeTopAndBottomHalfOfTheColumn(t *testing.T) {
	got := sixthFrames(t, Rect{20, 40, 600, 400}, true, SubsequentResize, repeatAction("third-vertical-sixth", 4)...)
	expectRects(t, "third sixth", got, []Rect{
		{220, 40, 100, 400}, {220, 40, 100, 200}, {220, 240, 100, 200}, {220, 40, 100, 400},
	})
}

func TestEveryVerticalSixthActionCyclesWithinItsOwnColumn(t *testing.T) {
	columnMinXs := []float64{20, 187, 354, 521, 688, 855}
	for i, action := range verticalSixthRepeatOrder {
		got := sixthFrames(t, Rect{20, 40, 1003, 800}, true, SubsequentResize, repeatAction(action, 3)...)
		for j, r := range got {
			assert.Equalf(t, columnMinXs[i], r.X, "%s step %d drifted out of its column: %+v", action, j+1, r)
			{
				want := []float64{800, 400, 400}[j]
				assert.Equalf(t, want, r.Height, "%s step %d height = %v; want %v (whole, top half, bottom half)", action, j+1, r.Height, want)
			}
		}
	}
}

func TestVerticalSixthRepeatsSplitPortraitRowsLeftAndRight(t *testing.T) {
	got := sixthFrames(t, Rect{20, 40, 800, 1003}, true, SubsequentResize, repeatAction("second-vertical-sixth", 4)...)
	expectRects(t, "second sixth portrait", got, []Rect{
		{20, 207, 800, 167}, {20, 207, 400, 167}, {420, 207, 400, 167}, {20, 207, 800, 167},
	})
}

func TestOddSizedSixthsGiveTheTrailingHalfTheExtraPixel(t *testing.T) {
	got := sixthFrames(t, Rect{0, 0, 1001, 401}, true, SubsequentResize, repeatAction("first-vertical-sixth", 3)...)
	expectRects(t, "odd height column", got, []Rect{
		{0, 0, 166, 401}, {0, 0, 166, 200}, {0, 200, 166, 201},
	})
	got = sixthFrames(t, Rect{0, 0, 401, 1001}, true, SubsequentResize, repeatAction("first-vertical-sixth", 3)...)
	expectRects(t, "odd width row", got, []Rect{
		{0, 0, 401, 166}, {0, 0, 200, 166}, {200, 0, 201, 166},
	})
}

// TestHalfPlacementsReportOnlyTheEdgesTheyShareWithNeighbours checks the gap
// edges of upstream's new sub-actions: a half shares the edges of its sixth
// plus the one between the two halves. Here shared edges come from the
// geometry, so the check is on sharedGapEdges of each placement.
func TestHalfPlacementsReportOnlyTheEdgesTheyShareWithNeighbours(t *testing.T) {
	landscape := Rect{20, 40, 600, 400}
	portrait := Rect{20, 40, 600, 803}
	for i, action := range verticalSixthRepeatOrder {
		first, last := i == 0, i == len(verticalSixthRepeatOrder)-1
		column := gapEdges{Left: !first, Right: !last}
		top, bottom := column, column
		top.Bottom, bottom.Top = true, true
		for j, r := range sixthFrames(t, landscape, true, SubsequentResize, repeatAction(action, 3)...) {
			{
				got, want := sharedGapEdges(r, landscape), []gapEdges{column, top, bottom}[j]
				assert.Equalf(t, want, got, "%s column step %d shared edges = %+v; want %+v", action, j+1, got, want)
			}
		}
		row := gapEdges{Top: !first, Bottom: !last}
		left, right := row, row
		left.Right, right.Left = true, true
		for j, r := range sixthFrames(t, portrait, true, SubsequentResize, repeatAction(action, 3)...) {
			{
				got, want := sharedGapEdges(r, portrait), []gapEdges{row, left, right}[j]
				assert.Equalf(t, want, got, "%s row step %d shared edges = %+v; want %+v", action, j+1, got, want)
			}
		}
	}
}

func TestAnotherVerticalSixthChordRestartsAtTheWholeSixth(t *testing.T) {
	got := sixthFrames(t, Rect{20, 40, 600, 400}, true, SubsequentResize, "first-vertical-sixth", "first-vertical-sixth", "fifth-vertical-sixth")
	expectRects(t, "fifth after first", got, []Rect{
		{20, 40, 100, 400}, {20, 40, 100, 200}, {420, 40, 100, 400},
	})
}

func TestVerticalSixthsWalkAcrossTheScreenByDefault(t *testing.T) {
	bounds := Rect{20, 40, 600, 400}
	for _, tc := range []struct {
		action string
		minXs  []float64
	}{
		{"first-vertical-sixth", []float64{20, 120, 220, 320, 420, 520, 20}},
		{"last-vertical-sixth", []float64{520, 420, 320, 220, 120, 20, 520}},
		{"third-vertical-sixth", []float64{220, 220, 220}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			got := sixthFrames(t, bounds, false, SubsequentResize, repeatAction(tc.action, len(tc.minXs))...)
			for i, r := range got {
				if r.X != tc.minXs[i] || r.Width != 100 || r.Height != 400 {
					assert.Failf(t, "test failure", "%s step %d = %+v; want a whole sixth at x %v", tc.action, i+1, r, tc.minXs[i])
				}
			}
		})
	}
}

// TestVerticalSixthCycleIsDisabledWhenSubsequentExecutionModeIsNone: with the
// flag on and repeats off, every press places the whole sixth.
func TestVerticalSixthCycleIsDisabledWhenSubsequentExecutionModeIsNone(t *testing.T) {
	for _, action := range []string{"first-vertical-sixth", "third-vertical-sixth"} {
		got := sixthFrames(t, Rect{20, 40, 600, 400}, true, SubsequentNone, repeatAction(action, 3)...)
		for i := 1; i < len(got); i++ {
			if got[i] != got[0] || got[i].Height != 400 {
				assert.Failf(t, "test failure", "%s step %d = %+v; want the whole sixth %+v", action, i+1, got[i], got[0])
			}
		}
	}
}

// TestVerticalSixthWalkResumesFromAHalf: turning the flag off while a window
// sits in a half walks on from that half's sixth, as upstream's walkedRect
// reads the ordinal of any vertical sixth sub-action.
func TestVerticalSixthWalkResumesFromAHalf(t *testing.T) {
	bounds := Rect{20, 40, 600, 400}
	ds := []Display{{Frame: bounds, Visible: bounds}}
	a := fakeState("a", Rect{30, 50, 50, 50})
	backend := windowBackend(a, 3, ds)
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentResize
	s.verticalSixthsCycleTwelfths = true
	defer s.Close()
	for i, want := range []Rect{{20, 40, 100, 400}, {20, 40, 100, 200}} {
		if err := s.Perform("first-vertical-sixth"); err != nil || a.frame != want {
			require.FailNowf(t, "test failure", "step %d = %+v err=%v; want %+v", i+1, a.frame, err, want)
		}
	}
	s.verticalSixthsCycleTwelfths = false
	if err := s.Perform("first-vertical-sixth"); err != nil || a.frame != (Rect{120, 40, 100, 400}) {
		require.FailNowf(t, "test failure", "walk from the top half = %+v err=%v; want the second sixth", a.frame, err)
	}
}

func TestVerticalSixthSubPosition(t *testing.T) {
	for _, tc := range []struct {
		sub     string
		ordinal int
		suffix  string
		ok      bool
	}{
		{"first-vertical-sixth", 0, "", true},
		{"third-vertical-sixth:leading", 2, verticalSixthLeadingSuffix, true},
		{"last-vertical-sixth:trailing", 5, verticalSixthTrailingSuffix, true},
		{"first-vertical-eighth", -1, "", false},
		{"", -1, "", false},
		{":leading", -1, verticalSixthLeadingSuffix, false},
	} {
		t.Run(tc.sub, func(t *testing.T) {
			ordinal, suffix, ok := verticalSixthSubPosition(tc.sub)
			assert.Falsef(t, ordinal != tc.ordinal || suffix != tc.suffix || ok != tc.ok, "verticalSixthSubPosition(%q) = %d, %q, %v; want %d, %q, %v", tc.sub, ordinal, suffix, ok, tc.ordinal, tc.suffix, tc.ok)
		})
	}
}

func TestVerticalSixthsCycleTwelfthsSettingDecoding(t *testing.T) {
	require.False(t, DefaultSettings().VerticalSixthsCycleTwelfths, "default verticalSixthsCycleTwelfths = true; want false")
	got, err := decodeSettingsString(`{"version":1,"verticalSixthsCycleTwelfths":true}`)
	require.Falsef(t, err != nil || !got.VerticalSixthsCycleTwelfths, "enabled setting = %v err=%v", got.VerticalSixthsCycleTwelfths, err)
	require.True(t, newActionSession(got).verticalSixthsCycleTwelfths, "session did not take verticalSixthsCycleTwelfths")
	for _, input := range []string{
		`{"version":1,"verticalSixthsCycleTwelfths":null}`,
		`{"version":1,"verticalSixthsCycleTwelfths":"yes"}`,
		`{"version":1,"verticalSixthsCycleTwelfths":1}`,
		`{"verticalSixthsCycleTwelfths":true}`,
	} {
		{
			_, err := decodeSettingsString(input)
			require.Errorf(t, err, "DecodeSettings(%s) succeeded; want an error", input)
		}
	}
	data, err := EncodeSettings(got)
	require.NoError(t, err)
	{
		decoded, err := decodeSettingsString(string(data))
		require.Falsef(t, err != nil || !decoded.VerticalSixthsCycleTwelfths, "round trip = %v err=%v", decoded.VerticalSixthsCycleTwelfths, err)
	}
}

func decodeSettingsString(input string) (SettingsSnapshot, error) {
	return DecodeSettings(strings.NewReader(input))
}
