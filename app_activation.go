package main

import "time"

// Frontmost application tracking for disabledApps (upstream issue #16,
// ApplicationToggle). Upstream observes NSWorkspace's didActivateApplication
// notification, and the listener does the same: each activation is applied on the
// next loop pass, with the bundle identifier the notification carries.
//
// A one-second read of the focused application remains as a fallback, for a
// notification that was not delivered. The read applies only when its own answer
// changes from the previous read. A read that keeps disagreeing with the last
// activation therefore does not undo it: the read names the owner of another
// application's window when the activated one has none and does not answer
// Accessibility requests.

// appActivationFallbackInterval is the spacing of the fallback reads when the
// activation observer could not be installed, so the reads are all there is.
const appActivationFallbackInterval = time.Second

// appActivationSafetyInterval is the spacing of the fallback reads while the
// observer runs. Upstream relies on the notifications alone; the rare read only
// recovers a missed one, and it keeps an idle listener asleep in between.
const appActivationSafetyInterval = time.Minute

// appIdentity is a frontmost application's bundle identifier, which an
// application may not have.
type appIdentity struct {
	bundleID  string
	available bool
}

// appActivationNative is the workspace activation observer. Tests substitute a fake.
type appActivationNative interface {
	// Start installs the observer. It fails where there is none.
	Start() error
	// Stop removes the observer and drops a pending activation. It is safe to call
	// when the observer is not installed.
	Stop()
	// Take returns the latest activation since the previous call, and false when
	// there was none. Earlier ones are superseded, since only the frontmost
	// application matters.
	Take() (appIdentity, bool)
}

// frontAppTracker holds the frontmost application of a running listener. The
// disabled-application shortcut suspension and the drag snapping pause read it.
type frontAppTracker struct {
	native appActivationNative
	// read asks for the focused application now. It is the initial value and the
	// fallback.
	read func() (string, bool)
	now  func() time.Time
	logf func(format string, args ...any)

	current  appIdentity
	lastRead appIdentity
	nextRead time.Time
	// readInterval is the spacing of the fallback reads that Start chose.
	readInterval time.Duration
	// activations counts the activations applied and the fallback reads that
	// changed the application. Activations returns it.
	activations uint64
}

func (t *frontAppTracker) clock() time.Time {
	if t.now != nil {
		return t.now()
	}
	return time.Now()
}

func (t *frontAppTracker) readNow() appIdentity {
	bundleID, available := t.read()
	if !available {
		return appIdentity{}
	}
	return appIdentity{bundleID: bundleID, available: true}
}

// Start installs the observer and then reads the application that is already
// frontmost, so that an activation between the two is not lost. Without an
// observer the fallback reads still follow the frontmost application.
func (t *frontAppTracker) Start() {
	t.readInterval = appActivationSafetyInterval
	if err := t.native.Start(); err != nil {
		t.readInterval = appActivationFallbackInterval
		if t.logf != nil {
			t.logf("application activation notifications unavailable, reading the frontmost application every %s: %v", appActivationFallbackInterval, err)
		}
	}
	t.current = t.readNow()
	t.lastRead = t.current
	t.nextRead = t.clock().Add(t.readInterval)
}

// Stop removes the observer.
func (t *frontAppTracker) Stop() { t.native.Stop() }

// Poll runs the fallback read when it is due and then applies a pending
// activation, which wins over a read made in the same pass. It must run before
// the consumers of Current in each listener pass.
func (t *frontAppTracker) Poll() {
	if now := t.clock(); !now.Before(t.nextRead) {
		interval := t.readInterval
		if interval <= 0 {
			interval = appActivationFallbackInterval
		}
		t.nextRead = now.Add(interval)
		if got := t.readNow(); got != t.lastRead {
			t.lastRead = got
			t.current = got
			t.activations++
		}
	}
	if activated, ok := t.native.Take(); ok {
		if !activated.available {
			activated = appIdentity{}
		}
		t.current = activated
		t.activations++
	}
}

// Activations returns a count that grows with each activation Poll applied, and
// with each fallback read that changed the application, the same application
// activated again included. A consumer that compares it with the count it last saw
// learns that the frontmost application may have changed, without a native call.
func (t *frontAppTracker) Activations() uint64 { return t.activations }

// Current returns the frontmost application as of the last Poll. It makes no
// native call.
func (t *frontAppTracker) Current() (string, bool) {
	return t.current.bundleID, t.current.available
}
