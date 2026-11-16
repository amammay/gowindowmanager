package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestCornerCycleAxisPlacementVertical(t *testing.T) {
	type want struct {
		action string
		rects  [3]Rect
	}
	for _, tc := range []struct {
		name   string
		bounds Rect
		wants  []want
	}{
		{
			name:   "odd negative origin",
			bounds: Rect{-501, -100, 801, 601},
			wants: []want{
				{"top-left", [3]Rect{{-501, -100, 400, 300}, {-501, -100, 400, 400}, {-501, -100, 400, 200}}},
				{"top-right", [3]Rect{{-100, -100, 400, 300}, {-100, -100, 400, 400}, {-100, -100, 400, 200}}},
				{"bottom-left", [3]Rect{{-501, 201, 400, 300}, {-501, 101, 400, 400}, {-501, 301, 400, 200}}},
				{"bottom-right", [3]Rect{{-100, 201, 400, 300}, {-100, 101, 400, 400}, {-100, 301, 400, 200}}},
			},
		},
		{
			name:   "even positive origin",
			bounds: Rect{10, 20, 1200, 900},
			wants: []want{
				{"top-left", [3]Rect{{10, 20, 600, 450}, {10, 20, 600, 600}, {10, 20, 600, 300}}},
				{"top-right", [3]Rect{{610, 20, 600, 450}, {610, 20, 600, 600}, {610, 20, 600, 300}}},
				{"bottom-left", [3]Rect{{10, 470, 600, 450}, {10, 320, 600, 600}, {10, 620, 600, 300}}},
				{"bottom-right", [3]Rect{{610, 470, 600, 450}, {610, 320, 600, 600}, {610, 620, 600, 300}}},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, w := range tc.wants {
				for i, f := range []float64{.5, 2.0 / 3, 1.0 / 3} {
					got := cornerCycleAxisPlacement(tc.bounds, w.action, f, cornerCycleExpansionVertical)
					if got != w.rects[i] {
						t.Fatalf("%s fraction %d = %+v; want %+v", w.action, i, got, w.rects[i])
					}
				}
			}
		})
	}
}

func TestCornerCycleAxisPlacementHorizontalMatchesExisting(t *testing.T) {
	for _, bounds := range []Rect{{-501, -100, 801, 601}, {10, 20, 1200, 900}} {
		for _, action := range []string{"top-left", "top-right", "bottom-left", "bottom-right"} {
			for _, f := range []float64{.5, 2.0 / 3, 1.0 / 3} {
				got := cornerCycleAxisPlacement(bounds, action, f, cornerCycleExpansionHorizontal)
				want := cornerCyclePlacement(bounds, action, f)
				if got != want {
					t.Fatalf("%s %+v fraction %v = %+v; want %+v", action, bounds, f, got, want)
				}
			}
		}
	}

	bounds := Rect{-501, -100, 801, 601}
	fractions := []float64{.5, 2.0 / 3, 1.0 / 3}
	for _, tc := range []struct {
		action string
		want   [3]Rect
	}{
		{"top-right", [3]Rect{{-100, -100, 400, 300}, {-234, -100, 534, 300}, {33, -100, 267, 300}}},
		{"bottom-left", [3]Rect{{-501, 201, 400, 300}, {-501, 201, 534, 300}, {-501, 201, 267, 300}}},
	} {
		for i, f := range fractions {
			if got := cornerCycleAxisPlacement(bounds, tc.action, f, cornerCycleExpansionHorizontal); got != tc.want[i] {
				t.Fatalf("%s fraction %d = %+v; want %+v", tc.action, i, got, tc.want[i])
			}
		}
	}
}

func TestResizeModeCyclesCornerHeightsWithVerticalAxis(t *testing.T) {
	bounds := Rect{-501, -100, 801, 601}
	for _, tc := range []struct {
		action string
		want   [4]Rect
	}{
		{"top-left", [4]Rect{{-501, -100, 400, 300}, {-501, -100, 400, 400}, {-501, -100, 400, 200}, {-501, -100, 400, 300}}},
		{"top-right", [4]Rect{{-100, -100, 400, 300}, {-100, -100, 400, 400}, {-100, -100, 400, 200}, {-100, -100, 400, 300}}},
		{"bottom-left", [4]Rect{{-501, 201, 400, 300}, {-501, 101, 400, 400}, {-501, 301, 400, 200}, {-501, 201, 400, 300}}},
		{"bottom-right", [4]Rect{{-100, 201, 400, 300}, {-100, 101, 400, 400}, {-100, 301, 400, 200}, {-100, 201, 400, 300}}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			a := fakeState(tc.action, Rect{-400, -50, 100, 100})
			b := &fakeHistoryBackend{states: map[string]*fakeWindowState{tc.action: a}, next: []string{tc.action, tc.action, tc.action, tc.action}, displayList: []Display{{Visible: bounds}}}
			s := newFakeSession(b, false)
			s.subsequentExecutionMode = SubsequentResize
			s.cornerCycleExpansionAxis = cornerCycleExpansionVertical
			defer s.Close()
			for i, want := range tc.want {
				if err := s.Perform(tc.action); err != nil {
					t.Fatal(err)
				}
				if a.frame != want {
					t.Fatalf("press %d frame = %+v; want %+v", i+1, a.frame, want)
				}
			}
		})
	}
}

func TestCornerCycleExpansionAxisAcrossModes(t *testing.T) {
	bounds := Rect{0, 0, 800, 600}
	type step struct {
		action string
		want   Rect
	}
	for _, tc := range []struct {
		name  string
		mode  SubsequentExecutionMode
		axis  int
		setAx bool
		steps []step
	}{
		{
			name: "across-and-resize vertical top-right", mode: SubsequentAcrossAndResize, axis: cornerCycleExpansionVertical, setAx: true,
			steps: []step{
				{"top-right", Rect{400, 0, 400, 300}},
				{"top-right", Rect{400, 0, 400, 400}},
				{"top-right", Rect{400, 0, 400, 200}},
			},
		},
		{
			name: "across-and-resize vertical bottom-right", mode: SubsequentAcrossAndResize, axis: cornerCycleExpansionVertical, setAx: true,
			steps: []step{
				{"bottom-right", Rect{400, 300, 400, 300}},
				{"bottom-right", Rect{400, 200, 400, 400}},
			},
		},
		{
			name: "resize default axis top-left", mode: SubsequentResize,
			steps: []step{
				{"top-left", Rect{0, 0, 400, 300}},
				{"top-left", Rect{0, 0, 533, 300}},
				{"top-left", Rect{0, 0, 266, 300}},
			},
		},
		{
			name: "resize-and-cycle-quadrants ignores axis", mode: SubsequentResizeAndCycleQuadrants, axis: cornerCycleExpansionVertical, setAx: true,
			steps: []step{
				{"top-left", Rect{0, 0, 400, 300}},
				{"top-left", Rect{400, 0, 400, 300}},
			},
		},
		{
			name: "none ignores axis", mode: SubsequentNone, axis: cornerCycleExpansionVertical, setAx: true,
			steps: []step{
				{"top-left", Rect{0, 0, 400, 300}},
				{"top-left", Rect{0, 0, 400, 300}},
			},
		},
		{
			name: "across-monitor ignores axis", mode: SubsequentAcrossMonitor, axis: cornerCycleExpansionVertical, setAx: true,
			steps: []step{
				{"top-right", Rect{400, 0, 400, 300}},
				{"top-right", Rect{400, 0, 400, 300}},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := fakeState("a", Rect{20, 20, 100, 100})
			var next []string
			for range tc.steps {
				next = append(next, "a")
			}
			b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: next, displayList: []Display{{Visible: bounds}}}
			s := newFakeSession(b, false)
			s.subsequentExecutionMode = tc.mode
			if tc.setAx {
				s.cornerCycleExpansionAxis = tc.axis
			}
			defer s.Close()
			for i, st := range tc.steps {
				if err := s.Perform(st.action); err != nil {
					t.Fatal(err)
				}
				if a.frame != st.want {
					t.Fatalf("step %d frame = %+v; want %+v", i+1, a.frame, st.want)
				}
			}
		})
	}

	t.Run("resize external move resets cycle", func(t *testing.T) {
		a := fakeState("a", Rect{20, 20, 100, 100})
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a"}, displayList: []Display{{Visible: bounds}}}
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentResize
		s.cornerCycleExpansionAxis = cornerCycleExpansionVertical
		defer s.Close()
		if err := s.Perform("top-left"); err != nil {
			t.Fatal(err)
		}
		if err := s.Perform("top-left"); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{0, 0, 400, 400}); a.frame != want {
			t.Fatalf("frame after two presses = %+v; want %+v", a.frame, want)
		}
		a.frame = Rect{50, 60, 123, 111}
		if err := s.Perform("top-left"); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{0, 0, 400, 300}); a.frame != want {
			t.Fatalf("frame after external move = %+v; want %+v", a.frame, want)
		}
		if err := s.Perform("top-left"); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{0, 0, 400, 400}); a.frame != want {
			t.Fatalf("frame after retry = %+v; want %+v", a.frame, want)
		}
	})
}

func TestCornerCycleExpansionAxisSessionSettings(t *testing.T) {
	if got := newActionSession(DefaultSettings()).cornerCycleExpansionAxis; got != cornerCycleExpansionHorizontal {
		t.Fatalf("default session axis = %d; want %d", got, cornerCycleExpansionHorizontal)
	}
	settings := DefaultSettings()
	settings.CornerCycleExpansionAxis = cornerCycleExpansionVertical
	if got := newActionSession(settings).cornerCycleExpansionAxis; got != cornerCycleExpansionVertical {
		t.Fatalf("vertical session axis = %d; want %d", got, cornerCycleExpansionVertical)
	}
	s := newActionSession(DefaultSettings())
	s.UpdateSettings(settings)
	if got := s.cornerCycleExpansionAxis; got != cornerCycleExpansionVertical {
		t.Fatalf("UpdateSettings axis = %d; want %d", got, cornerCycleExpansionVertical)
	}
}

func TestCornerCycleExpansionAxisSettingDecoding(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  int
	}{
		{`{"version":1,"cornerCycleExpansionAxis":0}`, 0},
		{`{"version":1,"cornerCycleExpansionAxis":1}`, 1},
		{`{"version":1}`, 0},
	} {
		got, err := DecodeSettings(strings.NewReader(tc.input))
		if err != nil {
			t.Fatalf("DecodeSettings(%s) error = %v", tc.input, err)
		}
		if got.CornerCycleExpansionAxis != tc.want {
			t.Fatalf("DecodeSettings(%s) axis = %d; want %d", tc.input, got.CornerCycleExpansionAxis, tc.want)
		}
	}

	if DefaultSettings().CornerCycleExpansionAxis != 0 {
		t.Fatal("DefaultSettings cornerCycleExpansionAxis is not 0")
	}

	for _, input := range []string{
		`{"version":1,"cornerCycleExpansionAxis":null}`,
		`{"version":1,"cornerCycleExpansionAxis":2}`,
		`{"version":1,"cornerCycleExpansionAxis":-1}`,
		`{"version":1,"cornerCycleExpansionAxis":1.5}`,
		`{"version":1,"cornerCycleExpansionAxis":"vertical"}`,
		`{"version":1,"cornerCycleExpansionAxis":true}`,
	} {
		_, err := DecodeSettings(strings.NewReader(input))
		if err == nil || !strings.Contains(err.Error(), "cornerCycleExpansionAxis") {
			t.Fatalf("DecodeSettings(%s) error = %v; want error mentioning cornerCycleExpansionAxis", input, err)
		}
	}

	if _, err := DecodeSettings(strings.NewReader(`{"cornerCycleExpansionAxis":1}`)); err == nil {
		t.Fatal("legacy cornerCycleExpansionAxis succeeded; want legacy rejection")
	}
}

func TestCornerCycleExpansionAxisSettingEncodeDecode(t *testing.T) {
	data, err := EncodeSettings(DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeSettings(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if got.CornerCycleExpansionAxis != 0 {
		t.Fatalf("default round trip axis = %d; want 0", got.CornerCycleExpansionAxis)
	}

	custom := DefaultSettings()
	custom.CornerCycleExpansionAxis = cornerCycleExpansionVertical
	data, err = EncodeSettings(custom)
	if err != nil {
		t.Fatal(err)
	}
	got, err = DecodeSettings(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if got.CornerCycleExpansionAxis != 1 {
		t.Fatalf("custom round trip axis = %d; want 1", got.CornerCycleExpansionAxis)
	}

	invalid := DefaultSettings()
	invalid.CornerCycleExpansionAxis = 2
	if _, err := EncodeSettings(invalid); err == nil {
		t.Fatal("EncodeSettings with axis 2 succeeded; want error")
	}
}
