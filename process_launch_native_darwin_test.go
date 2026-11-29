//go:build darwin && cgo

package main

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestProcessLaunchTimeOfThisProcess reads the launch time of the test process through the
// native layer: it must be readable, stable across reads, and in the past.
func TestProcessLaunchTimeOfThisProcess(t *testing.T) {
	first, ok := processLaunchTime(os.Getpid())
	require.Falsef(t, !ok || first <= 0, "launch time of this process = %v, readable %v", first, ok)
	second, ok := processLaunchTime(os.Getpid())
	require.Falsef(t, !ok || second != first, "second read = %v, readable %v; want %v", second, ok, first)
	{
		now := float64(time.Now().UnixNano()) / 1e9
		require.Falsef(t, first >= now, "launch time %v is not before now %v", first, now)
	}
}
