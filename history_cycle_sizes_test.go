package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfiguredOneShotPlacementUsesSharedSettings(t *testing.T) {
	settings := DefaultSettings()
	settings.SpecifiedWidth = 900
	settings.SpecifiedHeight = 700
	displays := []Display{{Frame: Rect{Width: 2000, Height: 1200}, Visible: Rect{Width: 2000, Height: 1100}}}
	got, err := newActionSession(settings).staticPlacement(Rect{Width: 100, Height: 100}, displays, 0, "specified")
	require.NoError(t, err)
	want := Rect{X: 550, Y: 200, Width: 900, Height: 700}
	require.Equalf(t, want, got, "configured one-shot specified = %+v, want %+v", got, want)
}

func TestConfiguredOneShotPlacementUsesDecodedPreferences(t *testing.T) {
	settings, err := DecodeSettings(strings.NewReader(`{"version":1,"almostMaximizeWidth":0.5,"almostMaximizeHeight":0.5,"sizeOffset":50,"widthStepSize":10,"minimumWindowWidth":0,"minimumWindowHeight":0,"curtainChangeSize":false,"centeredDirectionalMove":false,"resizeOnDirectionalMove":true,"subsequentExecutionMode":"resize"}`))
	require.NoError(t, err)
	displays := []Display{{Frame: Rect{Width: 1000, Height: 800}, Visible: Rect{Width: 1000, Height: 800}}}
	window := Rect{X: 100, Y: 100, Width: 400, Height: 300}
	for _, tc := range []struct {
		action string
		want   Rect
	}{
		{"almost-maximize", Rect{250, 200, 500, 400}},
		{"larger", Rect{75, 75, 450, 350}},
		{"larger-width", Rect{95, 100, 410, 300}},
		{"move-left", Rect{0, 100, 500, 300}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			got, err := newActionSession(settings).staticPlacement(window, displays, 0, tc.action)
			assert.Falsef(t, err != nil || got != tc.want, "%s: got %+v, err %v; want %+v", tc.action, got, err, tc.want)
		})
	}
}

func TestSelectedCycleSizesFollowUpstreamOrderAndAllowNoHalf(t *testing.T) {
	{
		got, want := cycleSizeFractions(validCycleSizeBits), []float64{.5, 2.0 / 3, 3.0 / 4, 1.0 / 4, 1.0 / 3}
		require.Truef(t, equalFractions(got, want), "all selected fractions = %v; want %v", got, want)
	}
	withoutHalf := cycleSizeFractions(cycleTwoThirds | cycleOneThird)
	{
		got, want := withoutHalf, []float64{2.0 / 3, 1.0 / 3}
		require.Truef(t, equalFractions(got, want), "selection without half = %v; want %v", got, want)
	}
	{
		value, next, ok := nextCycleSize(withoutHalf, firstCycleSizeIndex(withoutHalf))
		require.Falsef(t, !ok || value != 2.0/3 || next != 0, "first repeat without half = (%v, %d, %v); want (2/3, 0, true)", value, next, ok)
	}
}

func equalFractions(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSelectedCycleSizesRepeatAndReloadSafely(t *testing.T) {
	window := fakeState("a", Rect{X: 10, Y: 10, Width: 30, Height: 20})
	backend := windowBackend(window, 11, nil)
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentResize
	s.selectedCycleSizes = validCycleSizeBits
	for i, want := range []Rect{{0, 0, 50, 100}, {0, 0, 66, 100}, {0, 0, 75, 100}, {0, 0, 25, 100}, {0, 0, 33, 100}, {0, 0, 50, 100}} {
		mustPerform(t, s, "left-half")
		if window.frame != want {
			require.FailNowf(t, "test failure", "step %d frame=%+v; want %+v; state=%+v", i, window.frame, want, *s.states[0])
		}
	}
	updated := DefaultSettings()
	updated.SubsequentExecutionMode = SubsequentResize
	updated.SelectedCycleSizes = cycleOneThird | cycleTwoThirds
	s.UpdateSettings(updated)
	mustPerform(t, s, "left-half")
	wantFrame(t, window, Rect{0, 0, 66, 100}, "first repeat after reload")
	mustPerform(t, s, "left-half")
	wantFrame(t, window, Rect{0, 0, 33, 100}, "second repeat after reload")
	updated.SelectedCycleSizes = 0
	s.UpdateSettings(updated)
	for i := 0; i < 3; i++ {
		mustPerform(t, s, "left-half")
		wantFrame(t, window, Rect{0, 0, 50, 100}, "explicit empty selection")
	}
}

func TestSelectedCycleSizesApplyToCenterCornerAndDirectionalResizes(t *testing.T) {
	selected := cycleTwoThirds | cycleOneThird // No half: first repeat starts at two-thirds.
	for _, tc := range []struct {
		name      string
		action    string
		configure func(*actionSession)
		want      Rect
	}{
		{"center-half", "center-half", func(s *actionSession) { s.centerHalfCycles = true }, Rect{X: 34, Y: 0, Width: 133, Height: 100}},
		{"corner-half", "top-left", func(s *actionSession) { s.subsequentExecutionMode = SubsequentResize }, Rect{X: 0, Y: 0, Width: 133, Height: 50}},
		{"directional", "move-right", func(s *actionSession) { s.resizeOnDirectionalMove = true }, Rect{X: 67, Y: 40, Width: 133, Height: 20}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			window := fakeState("a", Rect{X: 10, Y: 10, Width: 30, Height: 20})
			backend := windowBackend(window, 2, []Display{{Visible: Rect{Width: 200, Height: 100}}})
			s := newFakeSession(backend, false)
			s.selectedCycleSizes = selected
			tc.configure(s)
			mustPerform(t, s, tc.action, tc.action)
			wantFrame(t, window, tc.want)
		})
	}
}

func TestFailedSelectedSizeApplyDoesNotAdvance(t *testing.T) {
	window := fakeState("a", Rect{Width: 20, Height: 20})
	backend := windowBackend(window, 3, nil)
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentResize
	s.selectedCycleSizes = cycleTwoThirds | cycleOneThird
	mustPerform(t, s, "left-half")
	wantFirst := Rect{0, 0, 66, 100}
	mustFail(t, s, window, "left-half")
	mustPerform(t, s, "left-half")
	wantFrame(t, window, wantFirst, "retry")
}

func TestCycleSizeReloadPreservesUnrelatedAndUnchangedCycles(t *testing.T) {
	t.Run("changed mask leaves vertical third repeat intact", func(t *testing.T) {
		window := fakeState("a", Rect{Width: 20, Height: 20})
		backend := windowBackend(window, 2, nil)
		s := newFakeSession(backend, false)
		s.subsequentExecutionMode = SubsequentResize
		defer s.Close()
		mustPerform(t, s, "top-vertical-third")
		settings := DefaultSettings()
		settings.SubsequentExecutionMode = SubsequentResize
		settings.SelectedCycleSizes = cycleOneQuarter
		s.UpdateSettings(settings)
		mustPerform(t, s, "top-vertical-third")
		assertRectNear(t, window.frame, Rect{X: 0, Y: 33, Width: 100, Height: 34})
	})
	t.Run("unchanged mask keeps half cycle cursor", func(t *testing.T) {
		window := fakeState("a", Rect{Width: 20, Height: 20})
		backend := windowBackend(window, 3, nil)
		s := newFakeSession(backend, false)
		s.subsequentExecutionMode = SubsequentResize
		defer s.Close()
		mustPerform(t, s, "left-half", "left-half")
		settings := DefaultSettings()
		settings.SubsequentExecutionMode = SubsequentResize
		s.UpdateSettings(settings)
		mustPerform(t, s, "left-half")
		wantFrame(t, window, Rect{0, 0, 33, 100}, "half repeat after unchanged reload")
	})
}

func TestSelectedSizesAtDisplayBoundaryAndMonitorPrecedence(t *testing.T) {
	primary := Display{Frame: Rect{Width: 200, Height: 100}, Visible: Rect{Width: 200, Height: 100}}
	secondary := Display{Frame: Rect{X: 200, Width: 200, Height: 100}, Visible: Rect{X: 200, Width: 200, Height: 100}}
	for _, tc := range []struct {
		name     string
		mode     SubsequentExecutionMode
		displays []Display
		want     Rect
	}{
		{"single display boundary resizes", SubsequentAcrossAndResize, []Display{primary}, Rect{0, 0, 50, 100}},
		{"monitor traversal takes precedence", SubsequentCycleMonitor, []Display{primary, secondary}, Rect{200, 0, 100, 100}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			window := fakeState("a", Rect{X: 10, Y: 10, Width: 20, Height: 20})
			backend := windowBackend(window, 2, tc.displays)
			s := newFakeSession(backend, false)
			s.subsequentExecutionMode = tc.mode
			s.selectedCycleSizes = cycleOneQuarter
			defer s.Close()
			mustPerform(t, s, "left-half", "left-half")
			wantFrame(t, window, tc.want)
		})
	}
}
