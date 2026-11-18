package main

import (
	"math"
	"testing"
)

func TestWinAnimPacingChoosesADivisorOfTheRefreshRate(t *testing.T) {
	cases := []struct {
		name     string
		maxRate  int
		initial  *float64
		wantRate float64
	}{
		{"60 Hz stays at 60", 60, nil, 60},
		{"120 Hz stays at 120", 120, nil, 120},
		{"240 Hz halves to 120", 240, nil, 120},
		{"144 Hz halves to 72", 144, nil, 72},
		{"a preferred 30 halves 60 to 30", 60, winAnimPtr(30), 30},
		{"zero means 60", 0, nil, 60},
	}
	for _, c := range cases {
		p := newWinAnimPacing(c.maxRate, c.initial)
		if p.rate() != c.wantRate {
			t.Errorf("%s: rate = %v, want %v", c.name, p.rate(), c.wantRate)
		}
	}
	p := newWinAnimPacing(240, nil)
	if want := 2.0 / 240; p.interval() != want {
		t.Errorf("interval = %v, want %v", p.interval(), want)
	}
}

func TestWinAnimPacingSampleTime(t *testing.T) {
	interval := 1.0 / 60
	inf := winAnimPtr(math.Inf(1))
	cases := []struct {
		name     string
		deadline *float64
		want     float64
	}{
		{"no deadline", nil, 1},
		{"infinite deadline", inf, 1},
		{"deadline in the past", winAnimPtr(0.5), 1},
		{"deadline within one interval", winAnimPtr(1.005), 1.005},
		{"deadline beyond one interval", winAnimPtr(1.5), 1 + interval},
	}
	for _, c := range cases {
		if got := winAnimSampleTime(1, c.deadline, interval); got != c.want {
			t.Errorf("%s: sample = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestWinAnimPacingSlowFramesHalveAndFastFramesRestore(t *testing.T) {
	p := newWinAnimPacing(60, nil)
	slow := 0.02 // above one 60 Hz interval
	for i := 0; i < 3; i++ {
		p.observe(slow)
	}
	if p.rate() != 30 {
		t.Fatalf("after three slow frames rate = %v, want 30", p.rate())
	}
	// At 30 Hz there is no further halving.
	for i := 0; i < 3; i++ {
		p.observe(0.04)
	}
	if p.rate() != 30 {
		t.Fatalf("rate fell below 30: %v", p.rate())
	}

	q := newWinAnimPacing(60, winAnimPtr(30))
	for i := 1; i <= 12; i++ {
		q.observe(0.001)
		want := 30.0
		if i == 12 {
			want = 60
		}
		if q.rate() != want {
			t.Fatalf("after %d fast frames rate = %v, want %v", i, q.rate(), want)
		}
	}
}

func TestWinAnimFrameBudgetInitialCostsAndDeadline(t *testing.T) {
	b := newWinAnimFrameBudget()
	if !b.allowsSizeRead(0, 1.0/60, 0, true) {
		t.Errorf("no deadline must allow every read")
	}
	b.deadline = winAnimPtr(0.01)
	if !b.allowsSizeRead(0, 1.0/60, 0, false) {
		t.Errorf("a cheap read before the deadline must be allowed")
	}
}

func TestWinAnimFrameBudgetSlowReadBlocksNearTheDeadline(t *testing.T) {
	fi := 1.0 / 60
	b := newWinAnimFrameBudget()
	b.observeSizeRead(0.02, 0, fi)
	if b.sizeReadCost != 0.02 {
		t.Fatalf("sizeReadCost = %v, want 0.02", b.sizeReadCost)
	}
	b.deadline = winAnimPtr(0.01)
	if b.allowsSizeRead(0, fi, 0, false) {
		t.Errorf("a 20 ms read cannot fit in 10 ms")
	}
	b.deadline = winAnimPtr(0.025)
	if !b.allowsSizeRead(0, fi, 0, false) {
		t.Errorf("a 20 ms read fits in 25 ms without motion reserve")
	}
	// The motion reserve is positionWriteCost + min(resizeCost, fi/2) = 0.001 + fi/2 when resize costs 20 ms.
	if b.allowsSizeRead(0, fi, 0.02, true) {
		t.Errorf("the motion reserve of about 9.3 ms should block the read")
	}
}

func TestWinAnimFrameBudgetCostEstimatesDecayAndPositionWritesBlend(t *testing.T) {
	fi := 1.0 / 60
	b := newWinAnimFrameBudget()
	b.observeSizeRead(0.02, 0, fi)
	// Four frame intervals is two periods of two frame intervals, so the estimate halves twice: 0.02 * 0.25.
	if got := b.estimatedSizeReadCost(2*fi*2, fi); got != 0.005 {
		t.Errorf("decayed estimate = %v, want 0.005", got)
	}
	b.observePositionWrite(0.005)
	if want := 0.001*0.75 + 0.005*0.25; b.positionWriteCost != want {
		t.Errorf("positionWriteCost = %v, want %v", b.positionWriteCost, want)
	}
}

func TestWinAnimResizeCadenceRaisesAfterTwoSlowFramesAndLowersAfterSix(t *testing.T) {
	fi := 1.0 / 60
	c := newWinAnimResizeCadence(fi, 0)
	if c.frames != 1 || c.interval() != 0 {
		t.Fatalf("initial frames = %d, interval = %v", c.frames, c.interval())
	}
	// 50 ms of cost needs ceil(0.05 / (fi * 0.8)) = 4 frames, capped at 3 (50 ms).
	c.observe(0.05)
	if c.frames != 1 {
		t.Fatalf("one slow observation changed frames to %d", c.frames)
	}
	c.observe(0.05)
	if c.frames != 3 {
		t.Fatalf("frames = %d, want 3", c.frames)
	}
	if want := 3 * fi; c.interval() != want {
		t.Errorf("interval = %v, want %v", c.interval(), want)
	}
	for i := 0; i < 5; i++ {
		c.observe(0)
	}
	if c.frames != 3 {
		t.Fatalf("five fast observations changed frames to %d", c.frames)
	}
	c.observe(0)
	if c.frames != 2 {
		t.Errorf("frames after six fast observations = %d, want 2", c.frames)
	}
}

func TestWinAnimResponseHistoryExpiresAndEvictsDeterministically(t *testing.T) {
	var h winAnimResponseHistory
	key := winAnimResponseKey{pid: 1, window: 10, launch: 5}
	pacing := newWinAnimPacing(60, nil)
	h.record(key, pacing, 0.01, 100)
	if e, ok := h.entry(key, 129.9); !ok || e.resizeCost != 0.01 {
		t.Errorf("entry at 29.9 s = %v, %v", e, ok)
	}
	if _, ok := h.entry(key, 130); ok {
		t.Errorf("entry at exactly 30 s must expire")
	}

	var full winAnimResponseHistory
	for pid := int32(0); pid < 32; pid++ {
		full.record(winAnimResponseKey{pid: pid, window: 1, launch: 1}, pacing, 0, 100)
	}
	full.record(winAnimResponseKey{pid: 99, window: 1, launch: 1}, pacing, 0, 100)
	if len(full.entries) != 32 {
		t.Fatalf("entries = %d, want 32", len(full.entries))
	}
	if _, ok := full.entry(winAnimResponseKey{pid: 0, window: 1, launch: 1}, 100); ok {
		t.Errorf("the smallest key among equal ages should be evicted")
	}
	if _, ok := full.entry(winAnimResponseKey{pid: 99, window: 1, launch: 1}, 100); !ok {
		t.Errorf("the new entry must be kept")
	}
}
