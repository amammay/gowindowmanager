package main

import (
	"github.com/amammay/gowindowmanager/internal/geometry"
	"github.com/amammay/gowindowmanager/internal/snapdrag"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSettingsDefaultsForWindowAnimation(t *testing.T) {
	s := DefaultSettings()
	require.False(t, s.ExperimentalWindowAnimations, "experimentalWindowAnimations defaults on")
	require.Equalf(t, float64(0), s.FootprintAnimationDurationMultiplier, "footprintAnimationDurationMultiplier = %v, want 0", s.FootprintAnimationDurationMultiplier)
	{
		want := []string{"com.colliderli.iina"}
		require.Equalf(t, want, s.DirectAnimationNativeResizeApps, "directAnimationNativeResizeApps = %v, want %v", s.DirectAnimationNativeResizeApps, want)
	}
}

func TestSettingsWindowAnimationRoundTrip(t *testing.T) {
	s := DefaultSettings()
	s.ExperimentalWindowAnimations = true
	s.FootprintAnimationDurationMultiplier = 1.5
	s.DirectAnimationNativeResizeApps = []string{"com.example.resizer", "com.example.other"}
	data, err := EncodeSettings(s)
	require.NoError(t, err)
	got, err := DecodeSettings(strings.NewReader(string(data)))
	require.NoErrorf(t, err, "decode: %v\n%s", err, data)
	require.Falsef(t, !got.ExperimentalWindowAnimations || got.FootprintAnimationDurationMultiplier != 1.5 ||
		!reflect.DeepEqual(got.DirectAnimationNativeResizeApps, s.DirectAnimationNativeResizeApps), "round trip lost a window animation setting: %+v", got)
}

func TestSettingsWindowAnimationValidation(t *testing.T) {
	cases := map[string]string{
		`{"version":1,"footprintAnimationDurationMultiplier":-1}`:            "footprintAnimationDurationMultiplier must not be negative",
		`{"version":1,"directAnimationNativeResizeApps":[" com.example.x"]}`: "directAnimationNativeResizeApps entries",
		`{"version":1,"directAnimationNativeResizeApps":["a.b","a.b"]}`:      "duplicate bundle identifier",
		`{"version":1,"experimentalWindowAnimations":"yes"}`:                 "invalid experimentalWindowAnimations",
	}
	for doc, want := range cases {
		_, err := DecodeSettings(strings.NewReader(doc))
		assert.Falsef(t, err == nil || !strings.Contains(err.Error(), want), "%s: error %v, want it to mention %q", doc, err, want)
	}
}

func TestSnapMouseDownForwardsToTheAnimator(t *testing.T) {
	tap := &fakeSnapTap{}
	backend := singleScreenBackend()
	c, _ := newSnapTestController(t, tap, backend, func() (string, bool) { return "", false })
	noErr(t, c.Sync(DefaultSettings()))
	downs := 0
	c.onMouseDown = func(float64) { downs++ }
	tap.events = []snapdrag.Event{{Kind: snapdrag.KindDown, Location: geometry.Point{X: 5, Y: 5}, HasLocation: true}}
	c.Poll()
	require.Equalf(t, 1, downs, "mouse-down forwarded %d times, want 1", downs)
	tap.events = []snapdrag.Event{{Kind: snapdrag.KindDragged, Location: geometry.Point{X: 6, Y: 6}, HasLocation: true}}
	c.Poll()
	require.Equalf(t, 1, downs, "a drag was forwarded as a mouse-down: %d", downs)
}
