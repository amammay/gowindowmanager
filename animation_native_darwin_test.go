//go:build darwin && cgo

package main

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/amammay/gowindowmanager/internal/winanim"
)

// These tests call the window animation natives with no window, so they touch no live
// Accessibility state. They check that a released or nil handle reports an AXError, as the
// element expects, rather than reaching Accessibility with a dangling reference.
func TestWindowAnimationRawNilHandleReportsAnAXError(t *testing.T) {
	r := &darwinWindowRaw{}
	{
		_, res := r.Position()
		require.NotEqual(t, winanim.AXResult(winanim.AXSuccess), res, "position of a nil handle reported success")
	}
	{
		_, res := r.Size()
		require.NotEqual(t, winanim.AXResult(winanim.AXSuccess), res, "size of a nil handle reported success")
	}
	{
		_, res := r.Geometry()
		require.NotEqual(t, winanim.AXResult(winanim.AXSuccess), res, "geometry of a nil handle reported success")
	}
	{
		res := r.WritePosition(winanim.Point{X: 1, Y: 1})
		require.NotEqual(t, winanim.AXResult(winanim.AXSuccess), res, "writing the position of a nil handle reported success")
	}
	{
		res := r.WriteSize(winanim.Size{Width: 1, Height: 1})
		require.NotEqual(t, winanim.AXResult(winanim.AXSuccess), res, "writing the size of a nil handle reported success")
	}
	{
		_, ok := r.FullScreen()
		require.False(t, ok, "full-screen state of a nil handle was readable")
	}
	{
		_, ok := r.MinimumSize()
		require.False(t, ok, "minimum size of a nil handle was readable")
	}
	r.Release()
	r.Release()
}

func TestWindowAnimationServerFrameOfNoWindowIsAbsent(t *testing.T) {
	{
		_, ok := windowServerFrame(0)
		require.False(t, ok, "window 0 is listed by the window server")
	}
}
