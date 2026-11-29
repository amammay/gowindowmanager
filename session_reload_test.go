package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUpdateSettingsPreservesWarningAndResetsPlacementState(t *testing.T) {
	s := newActionSession(DefaultSettings())
	warning := &sizeWarningFake{}
	s.sizeWarning = warning
	s.sizeWarningGeneration = 42
	s.stackSession = &stackCycleSession{}
	s.stackSessionSameSizeOnly = true
	s.cursorIndex, s.cursorResolved = 2, true
	s.forcedDisplay, s.forcedDisplaySet = 3, true

	s.UpdateSettings(DefaultSettings())

	assert.Same(t, warning, s.sizeWarning)
	assert.Equal(t, uint64(42), s.sizeWarningGeneration)
	assert.Nil(t, s.stackSession)
	assert.False(t, s.stackSessionSameSizeOnly)
	assert.Zero(t, s.cursorIndex)
	assert.False(t, s.cursorResolved)
	assert.Zero(t, s.forcedDisplay)
	assert.False(t, s.forcedDisplaySet)
}

func TestUpdateSettingsPublishesEnhancedUIMode(t *testing.T) {
	previous := currentEnhancedUIMode()
	t.Cleanup(func() { setEnhancedUIMode(int(previous)) })
	settings := DefaultSettings()
	s := newActionSession(settings)
	settings.EnhancedUI = int(enhancedUIDisableOnly)

	s.UpdateSettings(settings)

	assert.Equal(t, enhancedUIDisableOnly, currentEnhancedUIMode())
}
