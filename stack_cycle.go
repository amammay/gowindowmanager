package main

import (
	"errors"
	"fmt"
)

// Stacked-window cycling (upstream issue #12, StackCycleManager.swift). The
// planner in stack_cycle_plan.go decides which window to raise; this file reads
// the focused window and the window list through stackCycleNative, keeps the
// walk between presses, and raises the chosen window.
//
// Upstream raises on a background queue and drops raises that a newer press has
// overtaken. This port raises synchronously on the calling thread, bounded by
// the Accessibility timeouts, so a raise is never still in flight when the next
// press arrives and the planner is always given raiseInFlight false.

// errNoStackedWindows is returned when the focused window has nothing stacked
// with it, which upstream reports with a beep.
var errNoStackedWindows = errors.New("no stacked windows to cycle")

// errStackCycleUnavailable is returned when a session has no stack source.
var errStackCycleUnavailable = errors.New("stacked-window cycling is unavailable in this session")

// stackCycleNative is the window list and raise source of the cycle. Tests
// substitute a fake.
type stackCycleNative interface {
	// Windows lists the windows a cycle may raise, front to back.
	Windows() ([]stackCycleWindow, error)
	// WindowID returns the window identifier of w, which the caller still owns.
	WindowID(w historyWindow) (stackWindowID, error)
	// Raise brings the window id of process pid to the front of its application.
	// It activates pid only when the frontmost application is one of cyclePIDs.
	Raise(pid int, id stackWindowID, cyclePIDs []int) error
}

// cycleStackedWindows cycles the stack of the focused window. The walk
// continues from the previous press while the focus stays on one of its windows.
func (s *actionSession) cycleStackedWindows(forward bool) error {
	if s.stack.native == nil {
		return errStackCycleUnavailable
	}
	w, err := s.open()
	if err != nil {
		return err
	}
	return s.cycleStackedFrom(w, forward)
}

// cycleStackedFrom cycles the stack of w, which the session takes ownership of.
// w is the focused window, as the title bar and listener sources guarantee.
func (s *actionSession) cycleStackedFrom(w historyWindow, forward bool) error {
	return s.cycleStackedWindowFrom(w, forward, true)
}

// cycleStackedWindowFrom is cycleStackedFrom for a window that is not
// necessarily the focused one. With isFocused false, as for the window under the
// pointer, the front window of w's stack counts as the focused one, as upstream's
// windowIsFocused: false (preservesFocus) does.
func (s *actionSession) cycleStackedWindowFrom(w historyWindow, forward, isFocused bool) error {
	if s.stack.native == nil {
		w.Close()
		return errStackCycleUnavailable
	}
	if err := checkApplicationAllowed(w, s.disabledApps); err != nil {
		w.Close()
		return err
	}
	focused, err := s.stack.native.WindowID(w)
	w.Close()
	if err != nil {
		s.stack.walk = nil
		return err
	}
	windows, err := s.stack.native.Windows()
	if err != nil {
		s.stack.walk = nil
		return err
	}
	// The Todo window is never part of a stack while the todo setting is on. A
	// focused Todo window is then missing from the list, so it has no stack.
	windows = s.withoutTodoStackWindow(windows)
	shape := stackCycleShape{OffsetSize: s.stackOffsetSize, MaxCascade: s.stackMaxCascade, SameSizeOnly: s.stackSameSizeOnly}
	return s.stack.raiseNext(focused, windows, forward, isFocused, shape)
}

// stackCycler keeps the stacked-window walk between presses. A walk continues
// only while the focus stays on one of its windows and it was planned with the
// current same-size setting; any failure drops it.
type stackCycler struct {
	native stackCycleNative
	// walk is the planned walk, or nil to start a new one on the next press.
	walk *stackCycleSession
	// walkSameSizeOnly is the same-size setting walk was planned with.
	walkSameSizeOnly bool
}

// reset drops the planned walk, as a settings reload does.
func (c *stackCycler) reset() {
	c.walk = nil
	c.walkSameSizeOnly = false
}

// raiseNext plans the next window of focused's stack among windows, front to
// back, and raises it. isFocused is false when focused stands in for the front
// window of its stack, as for the window under the pointer.
func (c *stackCycler) raiseNext(focused stackWindowID, windows []stackCycleWindow, forward, isFocused bool, shape stackCycleShape) error {
	// A changed same-size setting starts a new walk, as upstream's
	// sessionSameSizeOnly reset does.
	if c.walkSameSizeOnly != shape.SameSizeOnly {
		c.walk = nil
	}
	next, target, ringPIDs, ok := planStackCycle(stackCyclePlanRequest{
		Forward:         forward,
		Windows:         windows,
		Focused:         focused,
		WindowIsFocused: isFocused,
		Shape:           shape,
		Previous:        c.walk,
	})
	if !ok {
		c.walk = nil
		return errNoStackedWindows
	}
	c.walk = next
	c.walkSameSizeOnly = shape.SameSizeOnly
	if err := c.native.Raise(target.PID, target.ID, ringPIDs); err != nil {
		c.walk = nil
		return fmt.Errorf("raise stacked window: %w", err)
	}
	return nil
}

// performStackCycleOneShot runs a stacked-window cycle as a one-shot command.
// It has no earlier press, so the walk starts fresh.
func performStackCycleOneShot(forward bool, settings SettingsSnapshot, open func() (historyWindow, error), native stackCycleNative) error {
	return performStackCycleOneShotWithTodo(forward, settings, open, native, nil)
}

// performStackCycleOneShotWithTodo is performStackCycleOneShot with the Todo
// source supplied, so the Todo window is kept out of the stack when the todo
// setting is on. A nil todo source keeps it in.
func performStackCycleOneShotWithTodo(forward bool, settings SettingsSnapshot, open func() (historyWindow, error), native stackCycleNative, todo todoNative) error {
	session := newActionSession(settings)
	session.open = open
	session.stack.native = native
	session.todoWindow.native = todo
	return session.cycleStackedWindows(forward)
}
