//go:build darwin && cgo

package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestSMAppServiceStatusReadOnly reads the SMAppService status of the main app. It
// never registers or unregisters, so the user's login items are not changed. The
// value is one of the SMAppServiceStatus raw values, or -1 before macOS 13.
func TestSMAppServiceStatusReadOnly(t *testing.T) {
	status := nativeSMAppServiceStatus()
	require.Falsef(t, status < -1 || status > 3, "nativeSMAppServiceStatus() = %d; want -1 through 3", status)
}
