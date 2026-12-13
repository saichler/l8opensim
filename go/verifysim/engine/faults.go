/*
 * © 2026 Sharon Aicler (saichler@gmail.com)
 *
 * Layer 8 Ecosystem is licensed under the Apache License, Version 2.0.
 */

package engine

import (
	"math/rand/v2"
	"sync"
	"time"
)

// Fault names. Each fault has a scope ("stripe", "verifiedfast" or "all")
// and may carry a rate, count and latency. Faults with a positive count
// fire that many times and then disappear; faults with a zero count and
// rate 1 fire until explicitly cleared.
const (
	FaultHTTP401        = "http_401"          // auth failure
	FaultHTTP400        = "http_400"          // bad request
	FaultHTTP429        = "http_429"          // rate limit (Retry-After honored)
	FaultHTTP500        = "http_500"          // server error
	FaultHTTP503        = "http_503"          // service unavailable
	FaultTimeout        = "timeout"           // client-visible timeout (slow reply beyond caller budget)
	FaultDropConnection = "drop_connection"   // hijack + close
	FaultMalformedBody  = "malformed_body"    // reply with truncated JSON
	FaultLatency        = "latency"           // slow reply only; no error
	FaultWebhookDrop    = "webhook_drop"      // signed callback not delivered
	FaultWebhookReplay  = "webhook_replay"    // deliver the same signed event twice
	FaultWebhookOutOfOrder = "webhook_order"  // deliver callbacks in reverse of emission
	FaultBadSignature   = "bad_signature"     // deliver with an invalid HMAC
)

// knownFaults are the fault names the control plane accepts.
var knownFaults = map[string]bool{
	FaultHTTP401: true, FaultHTTP400: true, FaultHTTP429: true,
	FaultHTTP500: true, FaultHTTP503: true, FaultTimeout: true,
	FaultDropConnection: true, FaultMalformedBody: true, FaultLatency: true,
	FaultWebhookDrop: true, FaultWebhookReplay: true, FaultWebhookOutOfOrder: true,
	FaultBadSignature: true,
}

// faultRule is one configured fault.
type faultRule struct {
	Name    string        `json:"name"`
	Scope   string        `json:"scope"` // "stripe", "verifiedfast", "all"
	Path    string        `json:"path,omitempty"` // optional path prefix match
	Rate    float64       `json:"rate"`           // 0..1 probability
	Count   int           `json:"count,omitempty"`// if >0, fire that many times then clear
	Latency time.Duration `json:"latency,omitempty"`
	remaining int // mutable counter
}

// faultTable is a concurrency-safe set of configured faults.
type faultTable struct {
	mu    sync.Mutex
	rules []*faultRule
}

func newFaultTable() *faultTable { return &faultTable{} }

// add installs one rule; previous rules for the same (scope, path, name)
// tuple are replaced.
func (t *faultTable) add(r faultRule) {
	t.mu.Lock()
	defer t.mu.Unlock()
	r.remaining = r.Count
	for i, ex := range t.rules {
		if ex.Name == r.Name && ex.Scope == r.Scope && ex.Path == r.Path {
			t.rules[i] = &r
			return
		}
	}
	t.rules = append(t.rules, &r)
}

// clear removes all rules.
func (t *faultTable) clear() {
	t.mu.Lock()
	t.rules = nil
	t.mu.Unlock()
}

// snapshot returns a copy of the configured rules for /__sim/state.
func (t *faultTable) snapshot() []faultRule {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]faultRule, 0, len(t.rules))
	for _, r := range t.rules {
		out = append(out, *r)
	}
	return out
}

// isWebhookFault reports whether name is a webhook-delivery fault
// consumed by webhookBehavior rather than by regular HTTP pick().
func isWebhookFault(name string) bool {
	switch name {
	case FaultWebhookDrop, FaultWebhookReplay, FaultWebhookOutOfOrder, FaultBadSignature:
		return true
	}
	return false
}

// pick returns the first matching fault for scope/path that fires on this
// draw, or empty name and zero latency when none apply. Latency rules do
// not consume a count by themselves — they contribute delay to whatever
// fault (or no fault) is finally selected. Webhook-only faults are
// skipped here; webhookBehavior consumes them.
func (t *faultTable) pick(scope, path string) (name string, latency time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	draw := rand.Float64()
	for _, r := range t.rules {
		if isWebhookFault(r.Name) {
			continue
		}
		if !r.scopeMatches(scope) || !r.pathMatches(path) {
			continue
		}
		if r.Count > 0 && r.remaining <= 0 {
			continue
		}
		if r.Name == FaultLatency {
			latency += r.Latency
			continue
		}
		if r.Rate <= 0 || draw >= r.Rate {
			continue
		}
		if r.Count > 0 {
			r.remaining--
		}
		latency += r.Latency
		return r.Name, latency
	}
	return "", latency
}

// webhookBehavior returns whether the next webhook delivery should be
// dropped, replayed, reordered or sent with a bad signature. Webhook rules
// have no rate and fire once per remaining count.
func (t *faultTable) webhookBehavior() (drop, replay, outOfOrder, badSig bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, r := range t.rules {
		if r.Scope != "stripe" && r.Scope != "all" {
			continue
		}
		if r.Count > 0 && r.remaining <= 0 {
			continue
		}
		switch r.Name {
		case FaultWebhookDrop:
			drop = true
		case FaultWebhookReplay:
			replay = true
		case FaultWebhookOutOfOrder:
			outOfOrder = true
		case FaultBadSignature:
			badSig = true
		default:
			continue
		}
		if r.Count > 0 {
			r.remaining--
		}
	}
	return
}

func (r *faultRule) scopeMatches(s string) bool {
	return r.Scope == "" || r.Scope == "all" || r.Scope == s
}

func (r *faultRule) pathMatches(p string) bool {
	if r.Path == "" {
		return true
	}
	return len(p) >= len(r.Path) && p[:len(r.Path)] == r.Path
}
