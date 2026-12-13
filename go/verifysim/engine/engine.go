/*
 * © 2026 Sharon Aicler (saichler@gmail.com)
 *
 * Layer 8 Ecosystem is licensed under the Apache License, Version 2.0.
 */

// Package engine implements verifysim, a Stripe Identity and VerifiedFast
// simulator for Layer 8 applications. It is a standalone HTTP server with
// no root privileges, no network namespaces and no business dependencies.
//
// Security contract: every verifysim secret is a test-only isolation
// safeguard and must never be used as a real credential. The /__sim/*
// control plane is gated by ControlKey, confined by WebhookAllowedHosts
// and must not be published to the public internet. verifysim never
// implements AAA and never accepts real identity documents.
package engine

import (
	"context"
	"sync"
)

// Engine owns the simulator state: Stripe sessions, VerifiedFast jobs and
// cache, fault table, stats, webhook deliverer and the injectable clock.
type Engine struct {
	opt      Options
	stats    *Stats
	faults   *faultTable
	sessions *sessionStore
	jobs     *jobStore
	cache    *verifyCache
	registry *attorneyRegistry
	hooks    *webhookDeliverer

	destMu sync.RWMutex
	dests  map[string]*webhookDestination // keyed by name

	wg sync.WaitGroup

	ctx    context.Context
	cancel context.CancelFunc
}

// New builds an engine with the given options and loads the default
// synthetic attorney fixtures.
func New(opt Options) *Engine {
	opt.defaults()
	ctx, cancel := context.WithCancel(context.Background())
	e := &Engine{
		opt:      opt,
		stats:    newStats(),
		faults:   newFaultTable(),
		sessions: newSessionStore(opt.Clock),
		jobs:     newJobStore(opt.Clock),
		cache:    newVerifyCache(opt.Clock, opt.VerifyDefaultTTL),
		registry: defaultRegistry(),
		dests:    map[string]*webhookDestination{},
		ctx:      ctx,
		cancel:   cancel,
	}
	e.hooks = newWebhookDeliverer(e)
	return e
}

// Close stops background work. Safe to call more than once.
func (e *Engine) Close() {
	e.cancel()
	e.wg.Wait()
}

// Clock returns the injected clock. Used by tests to advance deterministic
// time without reaching into the engine.
func (e *Engine) Clock() Clock { return e.opt.Clock }

// Stats returns the statistics counters.
func (e *Engine) Stats() *Stats { return e.stats }

// PublicBaseURL returns the URL embedded in hosted verification links.
func (e *Engine) PublicBaseURL() string { return e.opt.PublicBaseURL }

// Reset clears all mutable simulator state and resets fixtures to their
// defaults. Called by /__sim/reset and by tests between cases.
func (e *Engine) Reset() {
	e.sessions.reset()
	e.jobs.reset()
	e.cache.reset()
	e.registry.resetDefaults()
	e.faults.clear()
	e.destMu.Lock()
	e.dests = map[string]*webhookDestination{}
	e.destMu.Unlock()
}
