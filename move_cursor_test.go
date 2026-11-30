package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// warpRecorder is a fake cursor warp that records every call. ok is the
// result it reports; a failed warp must never change the action's outcome.
type warpRecorder struct {
	calls [][2]float64
	ok    bool
}

func (r *warpRecorder) warp(x, y float64) bool {
	r.calls = append(r.calls, [2]float64{x, y})
	return r.ok
}

func centerOf(r Rect) [2]float64 { return [2]float64{r.X + r.Width/2, r.Y + r.Height/2} }

// warpTestSession builds a fake listener session with one window "w" that
// starts at window on the given displays. The warp is the recorder's.
func warpTestSession(displays []Display, window Rect, moveCursor, acrossDisplays bool, rec *warpRecorder, presses int) (*actionSession, *fakeWindowState) {
	w := fakeState("w", window)
	b := windowBackend(w, presses, displays)
	s := newFakeSession(b, false)
	s.moveCursor = moveCursor
	s.moveCursorAcrossDisplays = acrossDisplays
	s.warpCursor = rec.warp
	return s, w
}

func decodeWarpSettings(t *testing.T, input string) SettingsSnapshot {
	t.Helper()
	got, err := DecodeSettings(strings.NewReader(input))
	require.NoErrorf(t, err, "DecodeSettings(%s): %v", input, err)
	return got
}

func TestCursorWarpPointTable(t *testing.T) {
	before := Rect{100, 100, 300, 300}       // on A
	sameAfter := Rect{0, 0, 500, 800}        // still on A
	otherAfter := Rect{1500, 0, 500, 800}    // on B
	fractional := Rect{10.5, 20.25, 301, 99} // center 161, 69.75, still on A

	for _, tc := range []struct {
		name           string
		after          Rect
		ds             []Display
		keyboard       bool
		moveCursor     bool
		acrossDisplays bool
		wantX, wantY   float64
		wantOK         bool
	}{
		{"neither setting", sameAfter, cursorTwoDisplays, true, false, false, 0, 0, false},
		{"neither setting across displays", otherAfter, cursorTwoDisplays, true, false, false, 0, 0, false},
		{"moveCursor keyboard same display", sameAfter, cursorTwoDisplays, true, true, false, 250, 400, true},
		{"moveCursor keyboard other display", otherAfter, cursorTwoDisplays, true, true, false, 1750, 400, true},
		{"moveCursor not keyboard", sameAfter, cursorTwoDisplays, false, true, false, 0, 0, false},
		{"across same display", sameAfter, cursorTwoDisplays, true, false, true, 0, 0, false},
		{"across other display keyboard", otherAfter, cursorTwoDisplays, true, false, true, 1750, 400, true},
		{"across other display not keyboard", otherAfter, cursorTwoDisplays, false, false, true, 1750, 400, true},
		{"both keyboard other display", otherAfter, cursorTwoDisplays, true, true, true, 1750, 400, true},
		{"both keyboard same display", sameAfter, cursorTwoDisplays, true, true, true, 250, 400, true},
		{"across with empty display list", otherAfter, nil, true, false, true, 0, 0, false},
		{"fractional center same display", fractional, cursorTwoDisplays, true, true, false, 161, 69.75, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x, y, ok := cursorWarpPoint(before, tc.after, tc.ds, 0, tc.keyboard, tc.moveCursor, tc.acrossDisplays)
			require.Falsef(t, ok != tc.wantOK || x != tc.wantX || y != tc.wantY, "cursorWarpPoint = (%v, %v, %v); want (%v, %v, %v)", x, y, ok, tc.wantX, tc.wantY, tc.wantOK)
		})
	}
}

func TestMoveCursorListenerWarpsToNewFrameCenter(t *testing.T) {
	rec := &warpRecorder{ok: true}
	s, w := warpTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, true, false, rec, 1)
	defer s.Close()
	performCursorAction(t, s, "left-half")
	wantFrame(t, w, Rect{0, 0, 500, 800}, "left-half")
	if len(rec.calls) != 1 || rec.calls[0] != centerOf(w.frame) {
		require.FailNowf(t, "test failure", "warp calls = %v; want one call at %v", rec.calls, centerOf(w.frame))
	}
}

func TestMoveCursorListenerUsesGappedFrame(t *testing.T) {
	rec := &warpRecorder{ok: true}
	s, w := warpTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, true, false, rec, 1)
	defer s.Close()
	s.gapSize = 10
	performCursorAction(t, s, "left-half")
	if w.frame == (Rect{0, 0, 500, 800}) {
		require.FailNowf(t, "test failure", "left-half with gaps left the window ungapped: %+v", w.frame)
	}
	if len(rec.calls) != 1 || rec.calls[0] != centerOf(w.frame) {
		require.FailNowf(t, "test failure", "warp calls = %v; want one call at the gapped center %v", rec.calls, centerOf(w.frame))
	}
}

func TestMoveCursorListenerNoWarpOnFailedApply(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"plain failure", errors.New("ax write rejected")},
		{"constrained placement", &constrainedPlacementError{Actual: Rect{0, 0, 640, 800}, msg: "constrained"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := &warpRecorder{ok: true}
			s, w := warpTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, true, true, rec, 1)
			defer s.Close()
			w.applyErr = tc.err
			{
				err := s.Perform("left-half")
				require.Error(t, err, "left-half succeeded; want the apply error")
			}
			if len(rec.calls) != 0 {
				require.FailNowf(t, "test failure", "failed apply warped the cursor: %v", rec.calls)
			}
		})
	}
}

func TestMoveCursorListenerRestoreWarpsToRestoredCenter(t *testing.T) {
	rec := &warpRecorder{ok: true}
	s, w := warpTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, true, false, rec, 2)
	defer s.Close()
	performCursorAction(t, s, "left-half")
	performCursorAction(t, s, "restore")
	wantFrame(t, w, Rect{100, 100, 300, 300}, "restore")
	if len(rec.calls) != 2 || rec.calls[1] != centerOf(Rect{100, 100, 300, 300}) {
		require.FailNowf(t, "test failure", "warp calls = %v; want the restored frame's center as the second call", rec.calls)
	}
}

func TestMoveCursorListenerRepeatedMaximizeRestoreWarps(t *testing.T) {
	rec := &warpRecorder{ok: true}
	s, w := warpTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, true, false, rec, 2)
	defer s.Close()
	s.repeatedMaximizeRestoresPrevious = true
	performCursorAction(t, s, "maximize")
	performCursorAction(t, s, "maximize")
	wantFrame(t, w, Rect{100, 100, 300, 300}, "repeated maximize")
	if len(rec.calls) != 2 || rec.calls[1] != centerOf(Rect{100, 100, 300, 300}) {
		require.FailNowf(t, "test failure", "warp calls = %v; want the restored frame's center on the repeat", rec.calls)
	}
}

func TestMoveCursorListenerMultiWindowDoesNotWarp(t *testing.T) {
	rec := &warpRecorder{ok: true}
	s, _ := warpTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, true, true, rec, 1)
	defer s.Close()
	s.activeAppArrangement = func(string, []string, float64, screenEdgeGaps) error { return nil }
	mustPerform(t, s, "tile-active-app")
	if len(rec.calls) != 0 {
		require.FailNowf(t, "test failure", "multi-window action warped the cursor: %v", rec.calls)
	}
}

func TestMoveCursorAcrossDisplaysListener(t *testing.T) {
	t.Run("next-display warps", func(t *testing.T) {
		rec := &warpRecorder{ok: true}
		s, w := warpTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, false, true, rec, 1)
		defer s.Close()
		performCursorAction(t, s, "next-display")
		if w.frame.X < 1000 {
			require.FailNowf(t, "test failure", "next-display frame = %+v; want B", w.frame)
		}
		if len(rec.calls) != 1 || rec.calls[0] != centerOf(w.frame) {
			require.FailNowf(t, "test failure", "warp calls = %v; want one call at %v", rec.calls, centerOf(w.frame))
		}
	})
	t.Run("left-half on same display does not warp", func(t *testing.T) {
		rec := &warpRecorder{ok: true}
		s, _ := warpTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, false, true, rec, 1)
		defer s.Close()
		performCursorAction(t, s, "left-half")
		if len(rec.calls) != 0 {
			require.FailNowf(t, "test failure", "same-display left-half warped: %v", rec.calls)
		}
	})
	t.Run("both settings warp exactly once", func(t *testing.T) {
		rec := &warpRecorder{ok: true}
		s, w := warpTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, true, true, rec, 1)
		defer s.Close()
		performCursorAction(t, s, "next-display")
		if len(rec.calls) != 1 || rec.calls[0] != centerOf(w.frame) {
			require.FailNowf(t, "test failure", "warp calls = %v; want exactly one call at %v", rec.calls, centerOf(w.frame))
		}
	})
	t.Run("restore across displays warps via lazily loaded displays", func(t *testing.T) {
		rec := &warpRecorder{ok: true}
		s, w := warpTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, false, true, rec, 2)
		defer s.Close()
		performCursorAction(t, s, "next-display")
		rec.calls = nil
		performCursorAction(t, s, "restore")
		wantFrame(t, w, Rect{100, 100, 300, 300}, "restore")
		if len(rec.calls) != 1 || rec.calls[0] != centerOf(w.frame) {
			require.FailNowf(t, "test failure", "restore warp calls = %v; want one call at %v", rec.calls, centerOf(w.frame))
		}
	})
}

func TestMoveCursorOneShot(t *testing.T) {
	window := Rect{100, 100, 300, 300}
	run := func(t *testing.T, settings SettingsSnapshot, action string, rec *warpRecorder) *fakeWindowState {
		t.Helper()
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": fakeState("w", window)}, next: []string{"w"}, displayList: cursorTwoDisplays}
		{
			err := performOneShotPlacement(action, settings, oneShotPlacementDeps{
				open:       b.open,
				displays:   b.displays,
				warpCursor: rec.warp,
			}, nil)
			require.NoErrorf(t, err, "%s: %v", action, err)
		}
		return b.states["w"]
	}

	t.Run("config enables across displays and next-display warps", func(t *testing.T) {
		rec := &warpRecorder{ok: true}
		w := run(t, decodeWarpSettings(t, `{"version":1,"moveCursorAcrossDisplays":true}`), "next-display", rec)
		if len(rec.calls) != 1 || rec.calls[0] != centerOf(w.frame) {
			require.FailNowf(t, "test failure", "one-shot warp calls = %v; want one call at %v", rec.calls, centerOf(w.frame))
		}
	})
	t.Run("across displays does not warp for same-display placement", func(t *testing.T) {
		rec := &warpRecorder{ok: true}
		run(t, decodeWarpSettings(t, `{"version":1,"moveCursorAcrossDisplays":true}`), "left-half", rec)
		if len(rec.calls) != 0 {
			require.FailNowf(t, "test failure", "same-display one-shot warped: %v", rec.calls)
		}
	})
	t.Run("moveCursor alone never warps", func(t *testing.T) {
		rec := &warpRecorder{ok: true}
		run(t, decodeWarpSettings(t, `{"version":1,"moveCursor":true}`), "next-display", rec)
		run(t, decodeWarpSettings(t, `{"version":1,"moveCursor":true}`), "left-half", rec)
		if len(rec.calls) != 0 {
			require.FailNowf(t, "test failure", "moveCursor one-shot warped: %v", rec.calls)
		}
	})
	t.Run("defaults never call the warp", func(t *testing.T) {
		rec := &warpRecorder{ok: true}
		run(t, DefaultSettings(), "next-display", rec)
		if len(rec.calls) != 0 {
			require.FailNowf(t, "test failure", "default one-shot warped: %v", rec.calls)
		}
	})
	t.Run("failed one-shot apply does not warp", func(t *testing.T) {
		rec := &warpRecorder{ok: true}
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": fakeState("w", window)}, next: []string{"w"}, displayList: cursorTwoDisplays}
		b.states["w"].applyErr = errors.New("rejected")
		settings := decodeWarpSettings(t, `{"version":1,"moveCursorAcrossDisplays":true}`)
		{
			err := performOneShotPlacement("next-display", settings, oneShotPlacementDeps{
				open:       b.open,
				displays:   b.displays,
				warpCursor: rec.warp,
			}, nil)
			require.Error(t, err, "one-shot succeeded; want the apply error")
		}
		if len(rec.calls) != 0 {
			require.FailNowf(t, "test failure", "failed one-shot warped: %v", rec.calls)
		}
	})
}

func TestMoveCursorWarpFailureIsIgnored(t *testing.T) {
	rec := &warpRecorder{ok: false}
	s, w := warpTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, true, true, rec, 1)
	defer s.Close()
	{
		err := s.Perform("next-display")
		require.NoErrorf(t, err, "next-display with failing warp: %v", err)
	}
	if w.frame.X < 1000 {
		require.FailNowf(t, "test failure", "next-display frame = %+v; want B", w.frame)
	}
	if len(rec.calls) != 1 {
		require.FailNowf(t, "test failure", "warp calls = %d; want 1", len(rec.calls))
	}

	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": fakeState("w", Rect{100, 100, 300, 300})}, next: []string{"w"}, displayList: cursorTwoDisplays}
	settings := decodeWarpSettings(t, `{"version":1,"moveCursorAcrossDisplays":true}`)
	{
		err := performOneShotPlacement("next-display", settings, oneShotPlacementDeps{
			open:       b.open,
			displays:   b.displays,
			warpCursor: rec.warp,
		}, nil)
		require.NoErrorf(t, err, "one-shot with failing warp: %v", err)
	}
}

func TestMoveCursorSurvivesSettingsReload(t *testing.T) {
	rec := &warpRecorder{ok: true}
	s, w := warpTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, false, false, rec, 3)
	defer s.Close()

	performCursorAction(t, s, "left-half")
	if len(rec.calls) != 0 {
		require.FailNowf(t, "test failure", "setting off warped: %v", rec.calls)
	}

	on := DefaultSettings()
	on.MoveCursor = true
	s.UpdateSettings(on)
	require.NotNil(t, s.warpCursor, "UpdateSettings dropped the warp function")
	performCursorAction(t, s, "right-half")
	if len(rec.calls) != 1 || rec.calls[0] != centerOf(w.frame) {
		require.FailNowf(t, "test failure", "after enabling warp calls = %v; want one call at %v", rec.calls, centerOf(w.frame))
	}

	s.UpdateSettings(DefaultSettings())
	require.NotNil(t, s.warpCursor, "UpdateSettings dropped the warp function on disable")
	performCursorAction(t, s, "left-half")
	if len(rec.calls) != 1 {
		require.FailNowf(t, "test failure", "after disabling warp calls = %d; want 1", len(rec.calls))
	}
}

func TestMoveCursorSettingDecoding(t *testing.T) {
	for _, key := range []string{"moveCursor", "moveCursorAcrossDisplays"} {
		t.Run(key, func(t *testing.T) {
			get := func(s SettingsSnapshot) bool {
				if key == "moveCursor" {
					return s.MoveCursor
				}
				return s.MoveCursorAcrossDisplays
			}
			set := func(s *SettingsSnapshot, v bool) {
				if key == "moveCursor" {
					s.MoveCursor = v
				} else {
					s.MoveCursorAcrossDisplays = v
				}
			}

			t.Run("omitted defaults to false", func(t *testing.T) {
				got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
				if err != nil || get(got) {
					require.FailNowf(t, "test failure", "omitted %s = %v, err %v; want false", key, get(got), err)
				}
				require.Falsef(t, get(DefaultSettings()), "DefaultSettings %s = true; want false", key)
			})
			t.Run("booleans accepted", func(t *testing.T) {
				got, err := DecodeSettings(strings.NewReader(`{"version":1,"` + key + `":true}`))
				if err != nil || !get(got) {
					require.FailNowf(t, "test failure", "true decoded as %v, err %v", get(got), err)
				}
				got, err = DecodeSettings(strings.NewReader(`{"version":1,"` + key + `":false}`))
				if err != nil || get(got) {
					require.FailNowf(t, "test failure", "false decoded as %v, err %v", get(got), err)
				}
			})
			t.Run("null and non-boolean rejected", func(t *testing.T) {
				for _, input := range []string{`{"version":1,"` + key + `":null}`, `{"version":1,"` + key + `":"yes"}`, `{"version":1,"` + key + `":1}`} {
					_, err := DecodeSettings(strings.NewReader(input))
					require.Falsef(t, err == nil || !strings.Contains(err.Error(), key), "DecodeSettings(%s) error = %v; want error mentioning %s", input, err, key)
				}
			})
			t.Run("legacy document rejected", func(t *testing.T) {
				{
					_, err := DecodeSettings(strings.NewReader(`{"` + key + `":true}`))
					require.Errorf(t, err, "legacy %s succeeded; want legacy rejection", key)
				}
			})
			t.Run("encode round trip", func(t *testing.T) {
				on := DefaultSettings()
				set(&on, true)
				data := mustEncode(t, on)
				require.Containsf(t, string(data), `"`+key+`": true`, "encoded settings omit the enabled key: %s", data)
				got, err := DecodeSettings(strings.NewReader(string(data)))
				if err != nil || !get(got) {
					require.FailNowf(t, "test failure", "round trip = %v, err %v; want true", get(got), err)
				}
			})
		})
	}
	t.Run("session receives both settings", func(t *testing.T) {
		on := DefaultSettings()
		on.MoveCursor = true
		on.MoveCursorAcrossDisplays = true
		s := newActionSession(on)
		if !s.moveCursor || !s.moveCursorAcrossDisplays {
			require.FailNowf(t, "test failure", "newActionSession moveCursor=%v moveCursorAcrossDisplays=%v; want both true", s.moveCursor, s.moveCursorAcrossDisplays)
		}
	})
}
