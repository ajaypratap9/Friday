// Package clock provides an injectable millisecond clock for deterministic tests and drills.
package clock

import (
	"sync/atomic"
	"time"
)

// Clock supplies UTC timestamps in Unix milliseconds.
type Clock interface {
	NowUnixMS() int64
}

// RealClock reads the operating system wall clock.
type RealClock struct{}

// NowUnixMS returns the current UTC Unix timestamp in milliseconds.
func (RealClock) NowUnixMS() int64 {
	return time.Now().UTC().UnixMilli()
}

// FakeClock is a thread-safe injectable clock for tests and drills.
type FakeClock struct {
	nowMS atomic.Int64
}

// NewFakeClock initializes a FakeClock at initialMS.
func NewFakeClock(initialMS int64) *FakeClock {
	c := &FakeClock{}
	c.nowMS.Store(initialMS)
	return c
}

// NowUnixMS returns the current simulated Unix timestamp in milliseconds.
func (c *FakeClock) NowUnixMS() int64 {
	return c.nowMS.Load()
}

// AdvanceMS advances the simulated clock forward by deltaMS.
func (c *FakeClock) AdvanceMS(deltaMS int64) int64 {
	return c.nowMS.Add(deltaMS)
}

// SetUnixMS sets the simulated clock to tsMS.
func (c *FakeClock) SetUnixMS(tsMS int64) {
	c.nowMS.Store(tsMS)
}
