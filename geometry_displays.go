package main

import (
	"errors"
	"fmt"

	"github.com/amammay/gowindowmanager/internal/displaylayout"
	"github.com/amammay/gowindowmanager/internal/geometry"
)

// Application adapters keep display records and action/error handling here while
// internal/displaylayout owns the pure selection, ordering and transfer rules.
const (
	screenOrderingMidX      = int(displaylayout.OrderMidX)
	screenOrderingMinX      = int(displaylayout.OrderMinX)
	screenOrderingYThenMinX = int(displaylayout.OrderYThenMinX)
)

func displayFrame(d Display) geometry.Rect { return geometry.Rect(d.Frame) }

// BestDisplay uses the default vertical-band ordering.
func BestDisplay(window Rect, displays []Display, primary int) int {
	return BestDisplayOrdered(window, displays, primary, screenOrderingYThenMinX)
}

func BestDisplayOrdered(window Rect, displays []Display, primary, ordering int) int {
	return displaylayout.Best(geometry.Rect(window), displays, primary, displaylayout.Ordering(ordering), displayFrame)
}

func OrderedDisplays(displays []Display) []Display {
	return OrderedDisplaysByX(displays, screenOrderingYThenMinX)
}

func OrderedDisplaysByX(displays []Display, ordering int) []Display {
	return displaylayout.Ordered(displays, displaylayout.Ordering(ordering), displayFrame)
}

func orderedDisplayIndex(displays, ordered []Display, index int) int {
	return displaylayout.OrderedIndex(displays, ordered, index)
}

// transferPlacementWithTolerance moves window from displays[current] to the
// display d names, keeping its edges within tolerance of the source edges.
func transferPlacementWithTolerance(window Rect, displays []Display, current int, d ActionDefinition, tolerance float64) (Rect, error) {
	if current < 0 || current >= len(displays) {
		return Rect{}, errNoDisplays
	}
	index := current
	switch d.kind {
	case kindDisplayNext:
		index = (current + 1) % len(displays)
	case kindDisplayPrev:
		index = (current + len(displays) - 1) % len(displays)
	case kindDisplayIndex:
		index = d.index
		if index >= len(displays) {
			return Rect{}, fmt.Errorf("%s requested, but only %d displays are available", d.Name, len(displays))
		}
	}
	if d.kind == kindDisplayIndex && index == current {
		return window, nil
	}
	if len(displays) < 2 {
		return Rect{}, errors.New("display transfer requires at least two displays")
	}
	return transferRect(window, displays[current].Visible, displays[index].Visible, tolerance), nil
}

// transferRect applies the pure edge-preserving transfer to application frames.
func transferRect(window, source, destination Rect, tolerance float64) Rect {
	return Rect(displaylayout.Transfer(geometry.Rect(window), geometry.Rect(source), geometry.Rect(destination), tolerance))
}
