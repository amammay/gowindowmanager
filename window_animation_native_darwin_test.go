//go:build darwin && cgo

package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// These tests call the window animation natives with no window, so they touch no live
// Accessibility state. They check that a released or nil handle reports an AXError, as the
// element expects, rather than reaching Accessibility with a dangling reference.
func TestWindowAnimationRawNilHandleReportsAnAXError(t *testing.T) {
	r := &darwinWindowRaw{}
	{
		_, res := r.position()
		require.NotEqual(t, winAnimAXResult(winAnimAXSuccess), res, "position of a nil handle reported success")
	}
	{
		_, res := r.size()
		require.NotEqual(t, winAnimAXResult(winAnimAXSuccess), res, "size of a nil handle reported success")
	}
	{
		_, res := r.geometry()
		require.NotEqual(t, winAnimAXResult(winAnimAXSuccess), res, "geometry of a nil handle reported success")
	}
	{
		res := r.writePosition(winAnimPoint{X: 1, Y: 1})
		require.NotEqual(t, winAnimAXResult(winAnimAXSuccess), res, "writing the position of a nil handle reported success")
	}
	{
		res := r.writeSize(winAnimSize{Width: 1, Height: 1})
		require.NotEqual(t, winAnimAXResult(winAnimAXSuccess), res, "writing the size of a nil handle reported success")
	}
	{
		_, ok := r.fullScreen()
		require.False(t, ok, "full-screen state of a nil handle was readable")
	}
	{
		_, ok := r.minimumSize()
		require.False(t, ok, "minimum size of a nil handle was readable")
	}
	r.release()
	r.release()
}

func TestWindowAnimationServerFrameOfNoWindowIsAbsent(t *testing.T) {
	{
		_, ok := windowServerFrame(0)
		require.False(t, ok, "window 0 is listed by the window server")
	}
}
