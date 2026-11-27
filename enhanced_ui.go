package main

import (
	"strings"
	"sync/atomic"
	"time"
)

// Values of the enhancedUI setting. They match Rectangle's EnhancedUI enum
// (General/AccessibilityElement.swift).
type enhancedUIMode int

const (
	enhancedUIDisableEnable    enhancedUIMode = 1 // restore Enhanced UI after each adjustment when it was enabled
	enhancedUIDisableOnly      enhancedUIMode = 2 // never re-enable Enhanced UI after it is disabled
	enhancedUIFrontmostDisable enhancedUIMode = 3 // disable Enhanced UI whenever an application becomes frontmost
	enhancedUIAutomatic        enhancedUIMode = 4 // as disableEnable, but Chromium browsers are not re-enabled
)

// enhancedUIChromiumFamilies lists the bundle identifiers upstream treats as
// Chromium browsers. A bundle identifier matches a family when it equals it or
// begins with it followed by a dot, so com.google.Chrome.canary matches and
// com.google.Chromey does not.
var enhancedUIChromiumFamilies = []string{
	"com.google.Chrome",
	"org.chromium.Chromium",
	"com.microsoft.edgemac",
	"com.brave.Browser",
	"com.vivaldi.Vivaldi",
	"com.operasoftware.Opera",
	"com.operasoftware.OperaNext",
	"com.operasoftware.OperaDeveloper",
	"com.operasoftware.OperaNightly",
	"com.operasoftware.OperaGX",
	"com.operasoftware.OperaGXNext",
	"com.operasoftware.OperaGXDeveloper",
	"com.operasoftware.OperaGXNightly",
	"company.thebrowser.Browser",
	"company.thebrowser.dia",
	"ai.perplexity.comet",
	"com.openai.atlas",
}

// isKnownChromiumBrowser reports whether bundleID belongs to a Chromium browser
// family. An empty bundle identifier, which stands for an unavailable one, never
// matches.
func isKnownChromiumBrowser(bundleID string) bool {
	if bundleID == "" {
		return false
	}
	for _, family := range enhancedUIChromiumFamilies {
		if bundleID == family || strings.HasPrefix(bundleID, family+".") {
			return true
		}
	}
	return false
}

// restoresEnhancedUI ports upstream restoresEnhancedUI: whether an adjustment
// that found Enhanced UI enabled re-enables it afterwards. assistive is the
// built-in assistive technology flag (VoiceOver or Switch Control). An unknown
// mode restores nothing.
func (m enhancedUIMode) restoresEnhancedUI(bundleID string, assistive bool) bool {
	switch m {
	case enhancedUIDisableEnable:
		return true
	case enhancedUIDisableOnly, enhancedUIFrontmostDisable:
		return false
	case enhancedUIAutomatic:
		return assistive || !isKnownChromiumBrowser(bundleID)
	}
	return false
}

// disablesEnhancedUIOnActivation ports upstream disablesEnhancedUIOnApplicationActivation:
// whether the application that becomes frontmost has Enhanced UI turned off. An
// unknown mode disables nothing.
func (m enhancedUIMode) disablesEnhancedUIOnActivation(bundleID string, assistive bool) bool {
	switch m {
	case enhancedUIFrontmostDisable:
		return true
	case enhancedUIAutomatic:
		return !assistive && isKnownChromiumBrowser(bundleID)
	}
	return false
}

// beginEnhancedUIAdjustment ports upstream beginWindowAdjustment over injected
// accessors. read returns the current AXEnhancedUserInterface value and whether
// it was readable as a boolean; an unreadable value is upstream's nil, which
// writes nothing and restores nothing. When the value was enabled it is written
// false before the adjustment, and the returned function writes true afterwards
// only when restoresEnhancedUI allows it. The native path does the same sequence
// in native_darwin.m (rgEnhancedUIBegin and rgEnhancedUIEnd).
func beginEnhancedUIAdjustment(m enhancedUIMode, bundleID string, assistive bool, read func() (enabled, ok bool), write func(enabled bool)) (restore func()) {
	enabled, ok := read()
	wasEnabled := ok && enabled
	if wasEnabled {
		write(false)
	}
	shouldRestore := wasEnabled && m.restoresEnhancedUI(bundleID, assistive)
	return func() {
		if shouldRestore {
			write(true)
		}
	}
}

// enhancedUISetting holds the enhancedUI mode the native window writes use. The
// session sets it from its settings, and automatic is the default.
var enhancedUISetting atomic.Int32

func init() { enhancedUISetting.Store(int32(enhancedUIAutomatic)) }

// setEnhancedUIMode stores the mode. Zero is unset, and selects the default.
func setEnhancedUIMode(m int) {
	if m == 0 {
		m = int(enhancedUIAutomatic)
	}
	enhancedUISetting.Store(int32(m))
}

func currentEnhancedUIMode() enhancedUIMode { return enhancedUIMode(enhancedUISetting.Load()) }

// enhancedUIActivationDelay is how long after an activation the application's
// Enhanced UI is turned off, as upstream's applyEnhancedUIActivationPolicy.
const enhancedUIActivationDelay = 50 * time.Millisecond

// enhancedUIActivationNative is the native surface of the activation policy.
type enhancedUIActivationNative interface {
	// FrontmostProcess returns the frontmost application's process identifier and
	// bundle identifier, and false when there is no frontmost application.
	FrontmostProcess() (processID int, bundleID string, ok bool)
	// AssistiveTechnologyEnabled reports whether VoiceOver or Switch Control is on.
	AssistiveTechnologyEnabled() bool
	// SetEnhancedUI writes AXEnhancedUserInterface of the application.
	SetEnhancedUI(processID int, enabled bool) error
}

// enhancedUIActivation turns Enhanced UI off for an application shortly after it
// becomes frontmost, when the mode asks for that. The listener calls Poll each
// loop. Upstream applies the policy from its activation notification and writes to
// the activated application when it still has the same process and bundle
// identifier; here the write also needs that application to still be frontmost.
//
// With activations set, the frontmost application is read only after the count it
// returns changes (frontAppTracker.Activations), and for enhancedUIActivationReads
// after that, since the Accessibility answer can trail the notification. An idle
// listener then makes no native call here. Without it, every Poll reads.
type enhancedUIActivation struct {
	native      enhancedUIActivationNative
	mode        func() enhancedUIMode
	now         func() time.Time
	logf        func(format string, args ...any)
	activations func() uint64
	last        int
	pending     *enhancedUIPendingWrite
	// primed is set once a read was made in an active mode, seen is the activation
	// count at the latest change, and readUntil ends the reads that follow it.
	primed    bool
	seen      uint64
	readUntil time.Time
}

// enhancedUIActivationReads is how long after an activation the frontmost
// application is still read on every pass, for an Accessibility answer that names
// the previous application at first.
const enhancedUIActivationReads = 250 * time.Millisecond

type enhancedUIPendingWrite struct {
	processID int
	bundleID  string
	due       time.Time
}

func newEnhancedUIActivation(native enhancedUIActivationNative, logf func(format string, args ...any)) *enhancedUIActivation {
	return &enhancedUIActivation{native: native, mode: currentEnhancedUIMode, now: time.Now, logf: logf}
}

// Poll schedules or performs the Enhanced UI write for the frontmost application.
// It makes no native call in a mode that never disables Enhanced UI on activation.
func (c *enhancedUIActivation) Poll() {
	m := c.mode()
	if m != enhancedUIFrontmostDisable && m != enhancedUIAutomatic {
		c.last, c.pending, c.primed = 0, nil, false
		return
	}
	now := c.now()
	if c.activations != nil {
		if count := c.activations(); !c.primed || count != c.seen {
			c.primed, c.seen = true, count
			c.readUntil = now.Add(enhancedUIActivationReads)
		} else if c.pending == nil && !now.Before(c.readUntil) {
			return
		}
	}
	pid, bundleID, ok := c.native.FrontmostProcess()
	if !ok {
		return
	}
	if p := c.pending; p != nil && !now.Before(p.due) {
		c.pending = nil
		if pid == p.processID && bundleID == p.bundleID {
			if err := c.native.SetEnhancedUI(pid, false); err != nil && c.logf != nil {
				c.logf("could not turn off AXEnhancedUserInterface for process %d: %v", pid, err)
			}
		}
	}
	if pid == c.last {
		return
	}
	c.last, c.pending = pid, nil
	if m.disablesEnhancedUIOnActivation(bundleID, c.native.AssistiveTechnologyEnabled()) {
		c.pending = &enhancedUIPendingWrite{processID: pid, bundleID: bundleID, due: now.Add(enhancedUIActivationDelay)}
	}
}
