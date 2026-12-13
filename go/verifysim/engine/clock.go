/*
 * © 2026 Sharon Aicler (saichler@gmail.com)
 *
 * Layer 8 Ecosystem is licensed under the Apache License, Version 2.0.
 */

package engine

import (
	"sync"
	"time"
)

// Clock is an injectable time source so the simulator can age sessions,
// cache entries and webhook retries deterministically in tests.
type Clock interface {
	Now() time.Time
	Advance(time.Duration)
}

// RealClock returns wall time and ignores Advance.
type RealClock struct{}

func (RealClock) Now() time.Time     { return time.Now() }
func (RealClock) Advance(time.Duration) {}

// FakeClock is a monotonic-only clock controlled by Advance. The initial
// time comes from the real clock so timestamps remain plausible.
type FakeClock struct {
	mu  sync.Mutex
	now time.Time
}

// NewFakeClock starts the fake clock at base. If base is zero, it starts at
// the current wall-clock time.
func NewFakeClock(base time.Time) *FakeClock {
	if base.IsZero() {
		base = time.Now()
	}
	return &FakeClock{now: base}
}

func (c *FakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *FakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}
