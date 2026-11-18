package main

import "testing"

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
			if got := todoSidebarWidthFor(tt.width, tt.unit, tt.visible); got != tt.want {
				t.Errorf("todoSidebarWidthFor(%v, %v, %v) = %v, want %v", tt.width, tt.unit, tt.visible, got, tt.want)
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
			if got := todoConvertWidth(tt.width, tt.toUnit, tt.visible); got != tt.want {
				t.Errorf("todoConvertWidth(%v, %v, %v) = %v, want %v", tt.width, tt.toUnit, tt.visible, got, tt.want)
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
			if got := todoReservedVisible(visible, tt.sidebar, tt.side); got != tt.want {
				t.Errorf("todoReservedVisible = %+v, want %+v", got, tt.want)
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
			if got := todoWindowTarget(visible, tt.sidebar, tt.side, tt.gap); got != tt.want {
				t.Errorf("todoWindowTarget = %+v, want %+v", got, tt.want)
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
			if ok != tt.ok || got != tt.want {
				t.Errorf("todoShiftOffSidebar = (%+v, %v), want (%+v, %v)", got, ok, tt.want, tt.ok)
			}
		})
	}
}
