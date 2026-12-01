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
	s.stack.walk = &stackCycleSession{}
	s.stack.walkSameSizeOnly = true
	s.display = placementDisplay{cursor: displayIndexOf(2), forced: displayIndexOf(3)}

	s.UpdateSettings(DefaultSettings())

	assert.Same(t, warning, s.sizeWarning)
	assert.Equal(t, uint64(42), s.sizeWarningGeneration)
	assert.Nil(t, s.stack.walk)
	assert.False(t, s.stack.walkSameSizeOnly)
	assert.Zero(t, s.display)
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
