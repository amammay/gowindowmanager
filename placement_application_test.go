package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPlacementSettlementBeforeAndAfterHistoryCommit(t *testing.T) {
	for _, settleFirst := range []bool{true, false} {
		name := "after history commit"
		if settleFirst {
			name = "before history commit"
		}
		t.Run(name, func(t *testing.T) {
			s := newActionSession(DefaultSettings())
			original := Rect{100, 100, 200, 200}
			target := Rect{0, 0, 500, 800}
			actual := Rect{0, 0, 600, 800}
			state := &historyState{restoreFrame: original, lastFrame: original}
			p := &placementPlan{
				context: placementContext{action: "left-half", displays: singleDisplay},
				history: placementHistory{state: state},
				target:  placementTarget{frame: target, action: "left-half"},
			}
			settlement := s.newPlacementSettlement(p, target)

			if settleFirst {
				settlement.onSettlement(actual)
				assert.Equal(t, original, state.lastFrame, "settlement must wait for the history commit")
			}
			s.recordPlacementHistory(p, settlement)
			if !settleFirst {
				assert.Equal(t, target, state.lastFrame, "pending animation records its destination")
				settlement.onSettlement(actual)
			}

			assert.Equal(t, actual, state.lastFrame)
			assert.Equal(t, original, state.restoreFrame)
			assert.Equal(t, "left-half", state.lastAction)
		})
	}
}

func TestPlacementSettlementIgnoresUnverifiedFrame(t *testing.T) {
	s := newActionSession(DefaultSettings())
	target := Rect{0, 0, 500, 800}
	state := &historyState{}
	p := &placementPlan{
		context: placementContext{action: "left-half"},
		history: placementHistory{state: state},
		target:  placementTarget{frame: target, action: "left-half"},
	}
	settlement := s.newPlacementSettlement(p, target)
	settlement.onSettlement(coopNullRect())
	s.recordPlacementHistory(p, settlement)
	settlement.onSettlement(coopNullRect())

	assert.Equal(t, target, state.lastFrame)
	assert.Nil(t, settlement.frame)
}
