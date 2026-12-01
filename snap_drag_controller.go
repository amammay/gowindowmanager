package main

import "github.com/amammay/gowindowmanager/internal/snaparea"

// snapDragController runs drag snapping for one listener session. It starts the
// native tap while windowSnapping is on, and it feeds the queued events to the
// machine on every Poll.
type snapDragController struct {
	native  snapTapNative
	session *actionSession
	machine *snapDragMachine
	started bool
	// mc is the Mission Control configuration the started tap was installed with,
	// so that a settings change to it restarts the tap.
	mc        snapMissionControl
	frontmost func() (string, bool)
	logf      func(format string, args ...any)

	// opts are the resolver inputs from the settings, and ignoreDragSnapToo is
	// the setting that pauses listening for a disabled frontmost application.
	opts              snaparea.Options
	ignoreDragSnapToo bool
	// fullIgnoreBundleIDs are the prefixes that pause listening for a disabled
	// frontmost application when ignoreDragSnapToo is off.
	fullIgnoreBundleIDs []string
	// haptic plays the alignment haptic. It is the native call, or a fake in tests.
	haptic func()
	// cursor are the window-under-cursor settings, from the latest Sync.
	cursor cursorLookupOptions
	// draggedTodo is true when the window under the latest lookup is the Todo
	// window, which the Todo exception of the resolver needs.
	draggedTodo bool
	// live holds the handles handed out since the last release pass.
	live []*snapDragWindowAdapter
	// footprint is the preview overlay, and footprintShown is true while it is
	// ordered in, so that a hide with nothing shown makes no native call.
	footprint           snapFootprintNative
	footprintShown      bool
	footprintArea       snaparea.Area
	footprintBlurred    bool
	footprintHeld       bool
	footprintGeneration uint64
	// footprintSettings are the footprint settings of the latest Sync. Each show
	// builds its presentation from them and the display's accessibility flags.
	footprintSettings SettingsSnapshot
	snapping          bool
	// onMouseDown, when set, is called for each left mouse-down the tap delivers, so the
	// window animator can cancel a motion the user grabs.
	onMouseDown func(timestamp float64)
	// onRelease, when set, finishes the running window animation at a release into a zone.
	onRelease func()
}

// newSnapDragController builds the controller. frontmost reports the bundle
// identifier of the frontmost application, and it may be nil.
func newSnapDragController(native snapTapNative, session *actionSession, frontmost func() (string, bool), logf func(format string, args ...any)) *snapDragController {
	c := &snapDragController{
		native:            native,
		session:           session,
		frontmost:         frontmost,
		logf:              logf,
		opts:              snaparea.DefaultOptions(),
		footprint:         newSnapFootprintNative(),
		footprintSettings: DefaultSettings(),
		haptic:            hapticAlignment,
		cursor:            cursorLookupOptionsFor(DefaultSettings()),
	}
	c.machine = newSnapDragMachine(snapDragConfigFrom(DefaultSettings()), snapDragDeps{
		Native:  snapDragEnv{c: c},
		History: snapDragHistoryEnv{c: c},
		Sink:    c,
		Resolve: c.resolve,
		Screens: c.screenList,
	})
	c.machine.finishMotion = func() {
		if c.onRelease != nil {
			c.onRelease()
		}
	}
	return c
}

// Sync applies settings. The tap serves drag snapping and animation cancellation. The machine keeps any gesture in progress, and only its config
// changes. A start failure is returned and leaves the tap stopped.
func (c *snapDragController) Sync(s SettingsSnapshot) error {
	if c.footprintHeld {
		c.HidePreview()
	}
	c.applySettings(s)
	snapping := s.WindowSnapping
	if !snapping && !(s.ExperimentalWindowAnimations && c.onMouseDown != nil) {
		c.Stop()
		return nil
	}
	mc := snapMissionControl{}
	if snapping {
		mc = snapMissionControlFor(s)
	}
	return c.syncTap(snapping, mc)
}

// applySettings stores the settings that the machine, the resolver, the window
// lookup and the footprint read.
func (c *snapDragController) applySettings(s SettingsSnapshot) {
	c.machine.SetConfig(snapDragConfigFrom(s))
	c.opts = snapAreaOptionsFor(s)
	c.ignoreDragSnapToo = s.IgnoreDragSnapToo
	c.fullIgnoreBundleIDs = s.FullIgnoreBundleIDs
	c.footprintSettings = s
	c.cursor = cursorLookupOptionsFor(s)
}

// syncTap installs the tap in the wanted mode, or updates the running one.
func (c *snapDragController) syncTap(snapping bool, mc snapMissionControl) error {
	if c.started {
		if mc == c.mc && snapping == c.snapping {
			return nil
		}
		// Upstream reads the filter's distance and duration on every event and
		// restarts its monitor only when the kind changes, so a change to the two
		// numbers alone is applied to the running tap.
		if snapping == c.snapping && mc.Filter == c.mc.Filter {
			c.native.SetMissionControl(mc)
			c.mc = mc
			return nil
		}
		// The tap's mode changed, so it is installed again.
		// The gesture in progress ends, as Stop ends it.
		c.Stop()
	}
	if err := c.native.Start(mc); err != nil {
		return err
	}
	c.started = true
	c.snapping = snapping
	c.mc = mc
	return nil
}

// Stop removes the tap, ends any gesture in progress, and releases every handle
// the controller holds.
func (c *snapDragController) Stop() {
	if c.started {
		c.native.Stop()
		c.started = false
		c.mc = snapMissionControl{}
	}
	c.machine.Reset()
	c.releaseUnreferenced()
	c.closeFootprint()
}

// Haptic plays the alignment haptic. It is the snapDragHaptics method that the
// machine calls when a drag enters a new zone.
func (c *snapDragController) Haptic() {
	if c.haptic != nil {
		c.haptic()
	}
}
