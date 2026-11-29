package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTodoSidebarWidthFor(t *testing.T) {
	tests := []struct {
		name    string
		width   float64
		unit    todoWidthUnit
		visible float64
		want    float64
	}{
		{"fraction in pixels mode", 0.25, todoWidthPixels, 1000, 250},
		{"width of one is still a fraction", 1, todoWidthPixels, 1000, 1000},
		{"width just above one is pixels", 1.5, todoWidthPixels, 1000, 1.5},
		{"pixel width is used as is", 400, todoWidthPixels, 1000, 400},
		{"zero is pixels, not a fraction", 0, todoWidthPixels, 1000, 0},
		{"percent width converts to pixels", 30, todoWidthPercent, 1000, 300},
		{"percent fraction is a fraction", 0.5, todoWidthPercent, 1000, 500},
		{"percent width of one is a fraction", 1, todoWidthPercent, 1000, 1000},
		{"percent conversion rounds", 33.33, todoWidthPercent, 1000, 333},
		{"zero percent is zero pixels", 0, todoWidthPercent, 1000, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := todoSidebarWidthFor(tt.width, tt.unit, tt.visible)
				assert.Equalf(t, tt.want, got, "todoSidebarWidthFor(%v, %v, %v) = %v, want %v", tt.width, tt.unit, tt.visible, got, tt.want)
			}
		})
	}
}

func TestTodoConvertWidth(t *testing.T) {
	tests := []struct {
		name    string
		width   float64
		toUnit  todoWidthUnit
		visible float64
		want    float64
	}{
		{"percent to pixels", 27, todoWidthPixels, 1500, 405},
		{"pixels to percent rounds up", 400, todoWidthPercent, 1500, 27},
		{"pixels to percent rounds down", 301, todoWidthPercent, 1500, 20},
		{"tie rounds away from zero", 5, todoWidthPercent, 8, 63},
		{"pixels to percent of a full width", 1000, todoWidthPercent, 1000, 100},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := todoConvertWidth(tt.width, tt.toUnit, tt.visible)
				assert.Equalf(t, tt.want, got, "todoConvertWidth(%v, %v, %v) = %v, want %v", tt.width, tt.toUnit, tt.visible, got, tt.want)
			}
		})
	}
}

func TestTodoReservedVisible(t *testing.T) {
	visible := Rect{X: 0, Y: 0, Width: 1000, Height: 800}
	tests := []struct {
		name    string
		sidebar float64
		side    todoSide
		want    Rect
	}{
		{"right side keeps the left edge", 300, todoSideRight, Rect{X: 0, Y: 0, Width: 700, Height: 800}},
		{"left side moves the left edge", 300, todoSideLeft, Rect{X: 300, Y: 0, Width: 700, Height: 800}},
		{"zero sidebar leaves the frame", 0, todoSideLeft, visible},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := todoReservedVisible(visible, tt.sidebar, tt.side)
				assert.Equalf(t, tt.want, got, "todoReservedVisible = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestTodoWindowTarget(t *testing.T) {
	visible := Rect{X: 0, Y: 0, Width: 1000, Height: 800}
	tests := []struct {
		name    string
		side    todoSide
		gap     float64
		sidebar float64
		want    Rect
	}{
		{"right side without gaps", todoSideRight, 0, 300, Rect{X: 700, Y: 0, Width: 300, Height: 800}},
		{"left side without gaps", todoSideLeft, 0, 300, Rect{X: 0, Y: 0, Width: 300, Height: 800}},
		{"right side inner edge shared", todoSideRight, 10, 300, Rect{X: 705, Y: 10, Width: 285, Height: 780}},
		{"left side inner edge shared", todoSideLeft, 10, 300, Rect{X: 10, Y: 10, Width: 285, Height: 780}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := todoWindowTarget(visible, tt.sidebar, tt.side, tt.gap)
				assert.Equalf(t, tt.want, got, "todoWindowTarget = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestTodoShiftOffSidebar(t *testing.T) {
	rightReserved := Rect{X: 0, Y: 0, Width: 700, Height: 800}
	leftReserved := Rect{X: 300, Y: 0, Width: 700, Height: 800}
	tests := []struct {
		name     string
		frame    Rect
		reserved Rect
		side     todoSide
		gap      float64
		want     Rect
		ok       bool
	}{
		{"right: no overlap", Rect{X: 100, Y: 0, Width: 300, Height: 800}, rightReserved, todoSideRight, 0, Rect{X: 100, Y: 0, Width: 300, Height: 800}, false},
		{"right: touching the sidebar is no overlap", Rect{X: 500, Y: 0, Width: 200, Height: 800}, rightReserved, todoSideRight, 0, Rect{X: 500, Y: 0, Width: 200, Height: 800}, false},
		{"right: overlap that fits after shifting", Rect{X: 600, Y: 0, Width: 200, Height: 800}, rightReserved, todoSideRight, 0, Rect{X: 500, Y: 0, Width: 200, Height: 800}, true},
		{"right: too wide is scaled down", Rect{X: 100, Y: 0, Width: 900, Height: 800}, rightReserved, todoSideRight, 0, Rect{X: 0, Y: 0, Width: 700, Height: 800}, true},
		{"right: overlap with gaps", Rect{X: 600, Y: 0, Width: 200, Height: 800}, rightReserved, todoSideRight, 20, Rect{X: 490, Y: 0, Width: 200, Height: 800}, true},
		{"left: no overlap", Rect{X: 400, Y: 0, Width: 200, Height: 800}, leftReserved, todoSideLeft, 0, Rect{X: 400, Y: 0, Width: 200, Height: 800}, false},
		{"left: overlap that fits after shifting", Rect{X: 0, Y: 0, Width: 200, Height: 800}, leftReserved, todoSideLeft, 0, Rect{X: 300, Y: 0, Width: 200, Height: 800}, true},
		{"left: too wide is scaled down", Rect{X: 0, Y: 0, Width: 900, Height: 800}, leftReserved, todoSideLeft, 0, Rect{X: 300, Y: 0, Width: 700, Height: 800}, true},
		{"left: overlap with gaps", Rect{X: 0, Y: 0, Width: 200, Height: 800}, leftReserved, todoSideLeft, 20, Rect{X: 310, Y: 0, Width: 200, Height: 800}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := todoShiftOffSidebar(tt.frame, tt.reserved, tt.side, tt.gap)
			assert.Falsef(t, ok != tt.ok || got != tt.want, "todoShiftOffSidebar = (%+v, %v), want (%+v, %v)", got, ok, tt.want, tt.ok)
		})
	}
}

func TestTodoKeepOnScreen(t *testing.T) {
	visible := Rect{X: 0, Y: 0, Width: 1000, Height: 800}
	rightZone := Rect{X: 700, Y: 0, Width: 300, Height: 800}
	leftZone := Rect{X: 0, Y: 0, Width: 300, Height: 800}
	tests := []struct {
		name     string
		achieved Rect
		zone     Rect
		isRight  bool
		gap      float64
		want     Rect
		ok       bool
	}{
		{"fits the zone", Rect{X: 700, Y: 0, Width: 300, Height: 800}, rightZone, true, 0, Rect{X: 700, Y: 0, Width: 300, Height: 800}, false},
		{"too wide on the right aligns to the zone's right edge", Rect{X: 650, Y: 0, Width: 400, Height: 800}, rightZone, true, 0, Rect{X: 600, Y: 0, Width: 400, Height: 800}, true},
		{"too wide on the left keeps the zone's left edge", Rect{X: 100, Y: 0, Width: 500, Height: 800}, leftZone, false, 0, Rect{X: 0, Y: 0, Width: 500, Height: 800}, true},
		{"too tall is clamped and keeps the top on screen", Rect{X: 700, Y: 100, Width: 300, Height: 900}, rightZone, true, 0, Rect{X: 700, Y: 0, Width: 300, Height: 900}, true},
		{"wider than the visible frame keeps the leading edge on screen", Rect{X: 700, Y: 0, Width: 1200, Height: 800}, rightZone, true, 0, Rect{X: 0, Y: 0, Width: 1200, Height: 800}, true},
		{"wider than the visible frame on the left keeps the leading edge", Rect{X: 0, Y: 0, Width: 1200, Height: 800}, leftZone, false, 0, Rect{X: 0, Y: 0, Width: 1200, Height: 800}, false},
		{"width within tolerance is left alone", Rect{X: 700, Y: 0, Width: 300.9, Height: 800}, rightZone, true, 0, Rect{X: 700, Y: 0, Width: 300.9, Height: 800}, false},
		{"height within tolerance is left alone", Rect{X: 700, Y: 0, Width: 300, Height: 800.5}, rightZone, true, 0, Rect{X: 700, Y: 0, Width: 300, Height: 800.5}, false},
		{"already at the corrected origin", Rect{X: 600, Y: 0, Width: 400, Height: 800}, rightZone, true, 0, Rect{X: 600, Y: 0, Width: 400, Height: 800}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := todoKeepOnScreen(tt.achieved, tt.zone, visible, tt.isRight, tt.gap)
			assert.Falsef(t, ok != tt.ok || got != tt.want, "todoKeepOnScreen = (%+v, %v), want (%+v, %v)", got, ok, tt.want, tt.ok)
		})
	}
}
