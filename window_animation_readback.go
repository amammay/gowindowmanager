package main

// The core's reads of the window it drives, and what they confirm about its writes.

// serverFrame ports the private DirectWindowAnimator.serverFrame. It reuses a reading
// from the current advance, and returns nil when the window has no WindowServer entry.
func (c *winAnimDirect) serverFrame(element winAnimElement) *Rect {
	st := element.state()
	if st.reads != nil && st.reads.server != nil {
		return st.reads.server
	}
	if c.readServerFrame == nil {
		return nil
	}
	frame, ok := c.readServerFrame(element)
	if !ok {
		return nil
	}
	if st.reads != nil {
		st.reads.server = &frame
	}
	return &frame
}

// serverFrameNear reports whether the WindowServer frame is near target.
func (c *winAnimDirect) serverFrameNear(element winAnimElement, target Rect, tolerance float64) bool {
	server := c.serverFrame(element)
	return server != nil && winAnimNear(*server, target, tolerance)
}

// acknowledgeResize ports DirectWindowAnimator.acknowledgeResize. The resize stays
// pending until WindowServer confirms it, even after AX accepts the write.
func (c *winAnimDirect) acknowledgeResize(element winAnimElement, at float64) {
	size, ok := element.size()
	if !ok {
		return
	}
	st := element.state()
	if !st.resizeResponse.acknowledge(size, at) {
		return
	}
	st.resizeNotified = false
}
