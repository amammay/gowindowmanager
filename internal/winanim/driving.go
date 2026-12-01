package winanim

// The core's frame loop: starting and stopping the injected driver, and the timer entry.

// driverFrameRate returns the rate the driver runs at: the display's maximum
// frame rate capped at 120, or 60 when it is unknown. Upstream startDriving.
func driverFrameRate(maximum int) int {
	if maximum <= 0 {
		return 60
	}
	return min(120, maximum)
}

// drive ports DirectWindowAnimator.drive(targetTimestamp:). The runtime's timer calls it
// with the deadline already converted to this clock, or nil. It skips a call within
// 90% of the drive interval.
func (c *direct) drive(deadline *float64) { //nolint:unparam // keeps upstream's targetTimestamp; the runtime timer has none yet
	now := c.clock()
	if c.lastDrivenAt != nil && now-*c.lastDrivenAt < c.drivingInterval*0.9 {
		return
	}
	last := now
	c.lastDrivenAt = &last
	if c.activity.window != nil {
		c.activity.window.state().resizeResponse.frameInterval = c.drivingInterval
	}
	presentation := sampleTime(now, deadline, c.drivingInterval)
	c.advance(now, &presentation)
}

// stopDriving ports the private DirectWindowAnimator.stopDriving. It does nothing when
// the core does not advance itself.
func (c *direct) stopDriving() {
	if !c.automaticallyAdvances {
		return
	}
	c.lastDrivenAt = nil
	if c.driver != nil {
		c.driver.stop()
	}
}

// startDriving ports the private DirectWindowAnimator.startDriving. It stops the loop,
// then starts it for the destination of the active motion, and drives at the rate the
// driver reports. It does nothing when the core does not advance itself.
func (c *direct) startDriving() {
	if !c.automaticallyAdvances {
		return
	}
	c.stopDriving()
	if c.driver == nil {
		return
	}
	destination, active := c.activity.destination()
	if !active {
		destination = nullFrame
	}
	c.drivingInterval = 1.0 / float64(driverFrameRate(c.driver.start(destination)))
}
