package winanim

import (
	"math"
	"sort"
)

// Port of upstream Rectangle/WindowAnimation/WindowAnimationPacing.swift. Times are
// seconds (TimeInterval) and rates are frames per second. No coordinates are involved.
//
// Deliberately not ported: WindowAnimationDisplayLinkTarget, which wraps CADisplayLink
// and is the runtime clock.

// Pacing ports WindowAnimationPacing. It chooses a playback rate that divides
// the display refresh rate, halving the rate after slow frames and restoring it after
// sustained fast ones.
type Pacing struct {
	maximumRate int
	divisor     int
	slow, fast  int
	costs       []float64
}

// newPacing ports WindowAnimationPacing.init(maximumRate:initialRate:). A
// non-positive maximumRate becomes 60. A nil initialRate prefers the maximum rate.
func newPacing(maximumRate int, initialRate *float64) Pacing {
	p := Pacing{divisor: 1}
	if maximumRate > 0 {
		p.maximumRate = maximumRate
	} else {
		p.maximumRate = 60
	}
	preferred := float64(p.maximumRate)
	if initialRate != nil {
		preferred = swiftMin(float64(p.maximumRate), *initialRate)
	}
	for p.rate() > 120 || (p.rate() > preferred && p.rate() > 30) {
		p.divisor *= 2
	}
	return p
}

// rate ports WindowAnimationPacing.rate.
func (p Pacing) rate() float64 { return float64(p.maximumRate) / float64(p.divisor) }

// interval ports WindowAnimationPacing.interval. Lower rates stay aligned to whole
// display refresh periods, including odd rates.
func (p Pacing) interval() float64 { return float64(p.divisor) / float64(p.maximumRate) }

// SampleTime ports WindowAnimationPacing.sampleTime. The sample time is the
// current time, or the deadline when it is sooner and finite, but never more than one
// display interval ahead and never before now.
func SampleTime(now float64, deadline *float64, displayInterval float64) float64 {
	if deadline == nil || !Finite(*deadline) {
		return now
	}
	return swiftMax(now, swiftMin(*deadline, now+displayInterval))
}

// observe ports WindowAnimationPacing.observe(cost:).
func (p *Pacing) observe(cost float64) {
	p.costs = append(p.costs, cost)
	if len(p.costs) > 8 {
		p.costs = p.costs[1:]
	}
	sorted := append([]float64(nil), p.costs...)
	sort.Float64s(sorted)
	tailIndex := int(float64(len(p.costs)-1) * 0.9)
	if tailIndex < 0 {
		tailIndex = 0
	}
	tail := sorted[tailIndex]
	if cost > p.interval() {
		p.slow++
		p.fast = 0
		if p.slow >= 3 && p.rate() > 30 {
			p.divisor *= 2
			p.slow = 0
			p.costs = p.costs[:0]
		}
		return
	}
	p.slow = 0
	if p.divisor > 1 && p.rate()*2 <= 120 && tail < 0.65*p.interval()/2 {
		p.fast++
	} else {
		p.fast = 0
	}
	if p.fast >= 12 {
		p.divisor /= 2
		p.fast = 0
		p.costs = p.costs[:0]
	}
}

// FrameBudget ports WindowAnimationFrameBudget. It estimates the cost of an
// Accessibility size read and of a position write, and decides whether a size read
// fits before the deadline.
type FrameBudget struct {
	deadline          *float64
	sizeReadCost      float64
	lastSizeRead      *float64
	positionWriteCost float64
}

// newFrameBudget returns the upstream initial state: a 0.5 ms size read and a
// 1 ms position write.
func newFrameBudget() FrameBudget {
	return FrameBudget{sizeReadCost: 0.0005, positionWriteCost: 0.001}
}

// observeSizeRead ports WindowAnimationFrameBudget.observeSizeRead.
func (b *FrameBudget) observeSizeRead(cost, at, frameInterval float64) {
	b.sizeReadCost = swiftMax(cost, b.estimatedSizeReadCost(at, frameInterval)*0.75)
	t := at
	b.lastSizeRead = &t
}

// estimatedSizeReadCost ports WindowAnimationFrameBudget.estimatedSizeReadCost. The
// estimate halves for every two frame intervals since the last read, so one slow read
// does not suppress feedback for the rest of the animation.
func (b *FrameBudget) estimatedSizeReadCost(at, frameInterval float64) float64 {
	if b.lastSizeRead == nil {
		return b.sizeReadCost
	}
	periods := swiftMax(0, at-*b.lastSizeRead) / (frameInterval * 2)
	return swiftMax(0.0002, b.sizeReadCost*math.Pow(0.5, periods))
}

// observePositionWrite ports WindowAnimationFrameBudget.observePositionWrite.
func (b *FrameBudget) observePositionWrite(cost float64) {
	b.positionWriteCost = b.positionWriteCost*0.75 + cost*0.25
}

// allowsSizeRead ports WindowAnimationFrameBudget.allowsSizeRead. With no deadline every
// read is allowed. A cheap read is allowed shortly after the deadline, so a late display
// callback does not block resizing. Otherwise the read must fit before the deadline with
// room for the motion reserve when motion is being written.
func (b *FrameBudget) allowsSizeRead(at, frameInterval, resizeCost float64, reservingMotion bool) bool {
	if b.deadline == nil {
		return true
	}
	deadline := *b.deadline
	readCost := b.estimatedSizeReadCost(at, frameInterval)
	if readCost <= frameInterval*0.25 && at <= deadline+frameInterval {
		return true
	}
	reserve := 0.001
	if reservingMotion {
		reserve = swiftMax(0.002, b.positionWriteCost+swiftMin(resizeCost, frameInterval/2))
	}
	return deadline-at >= readCost+reserve
}

// ResizeCadence ports WindowAnimationResizeCadence. It chooses how many display
// frames to wait between resize writes, so a slow resize call is not repeated every
// frame. The count rises after two slow observations and falls after six fast ones.
type ResizeCadence struct {
	frameInterval float64
	frames        int
	slow, fast    int
}

// newResizeCadence ports WindowAnimationResizeCadence.init(frameInterval:cost:).
// The initial count is the one required by cost, which defaults to zero upstream.
func newResizeCadence(frameInterval, cost float64) ResizeCadence {
	c := ResizeCadence{frameInterval: frameInterval, frames: 1}
	c.frames = c.requiredFrames(cost)
	return c
}

// requiredFrames is the frame count that a resize costing cost requires. It is capped
// at 50 ms worth of frames.
func (c ResizeCadence) requiredFrames(cost float64) int {
	limit := int(math.Ceil(0.05 / c.frameInterval))
	if limit < 1 {
		limit = 1
	}
	required := int(math.Ceil(cost / (c.frameInterval * 0.8)))
	if required < 1 {
		required = 1
	}
	return min(limit, required)
}

// interval ports WindowAnimationResizeCadence.interval. It is zero when every frame
// is used.
func (c ResizeCadence) interval() float64 {
	if c.frames > 1 {
		return float64(c.frames) * c.frameInterval
	}
	return 0
}

// observe ports WindowAnimationResizeCadence.observe(cost:).
func (c *ResizeCadence) observe(cost float64) {
	required := c.requiredFrames(cost)
	if required > c.frames {
		c.slow++
		c.fast = 0
		if c.slow >= 2 {
			c.frames = required
			c.slow = 0
		}
		return
	}
	c.slow = 0
	if required < c.frames {
		c.fast++
	} else {
		c.fast = 0
	}
	if c.fast >= 6 {
		c.frames--
		c.fast = 0
	}
}

// ResponseKey ports WindowAnimationResponseKey: a process, a WindowServer window
// and the process launch time, which together identify a window across PID reuse.
type ResponseKey struct {
	pid    int32
	window uint32
	launch float64
}

// ResponseEntry is one remembered pacing and resize cost for a window.
type ResponseEntry struct {
	pacing     Pacing
	resizeCost float64
	updatedAt  float64
}

// ResponseHistory ports WindowAnimationResponseHistory. Entries expire after
// 30 seconds, and at most 32 are kept, evicting the least recently updated.
type ResponseHistory struct {
	entries map[ResponseKey]ResponseEntry
}

// entry ports WindowAnimationResponseHistory.entry(for:at:).
func (h ResponseHistory) entry(key ResponseKey, at float64) (ResponseEntry, bool) {
	e, ok := h.entries[key]
	if !ok || !(at-e.updatedAt < 30) {
		return ResponseEntry{}, false
	}
	return e, true
}

// record ports WindowAnimationResponseHistory.record. Ties in updatedAt are broken by
// the smaller key so that eviction is deterministic; upstream's dictionary order is
// unspecified there.
func (h *ResponseHistory) record(key ResponseKey, pacing Pacing, resizeCost, at float64) {
	if h.entries == nil {
		h.entries = map[ResponseKey]ResponseEntry{}
	}
	for k, e := range h.entries {
		if !(at-e.updatedAt < 30) {
			delete(h.entries, k)
		}
	}
	if _, present := h.entries[key]; !present && len(h.entries) >= 32 {
		var oldest ResponseKey
		found := false
		for k, e := range h.entries {
			if !found || e.updatedAt < h.entries[oldest].updatedAt ||
				(e.updatedAt == h.entries[oldest].updatedAt && ResponseKeyLess(k, oldest)) {
				oldest = k
				found = true
			}
		}
		delete(h.entries, oldest)
	}
	h.entries[key] = ResponseEntry{pacing: pacing, resizeCost: resizeCost, updatedAt: at}
}

func ResponseKeyLess(a, b ResponseKey) bool {
	if a.pid != b.pid {
		return a.pid < b.pid
	}
	if a.window != b.window {
		return a.window < b.window
	}
	return a.launch < b.launch
}
