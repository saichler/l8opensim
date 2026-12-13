/*
 * © 2026 Sharon Aicler (saichler@gmail.com)
 *
 * Layer 8 Ecosystem is licensed under the Apache License, Version 2.0.
 */

package engine

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Stats are the simulator counters, lock-free on the hot path.
type Stats struct {
	start      time.Time
	total      atomic.Int64
	inflight   atomic.Int64
	webhooksOK atomic.Int64
	webhooksKO atomic.Int64
	jobs       atomic.Int64

	byAPI    counterMap
	byStatus counterMap
	byFault  counterMap
	byEvent  counterMap
}

type counterMap struct{ m sync.Map }

func (c *counterMap) inc(key string) {
	if key == "" {
		return
	}
	if v, ok := c.m.Load(key); ok {
		v.(*atomic.Int64).Add(1)
		return
	}
	v, _ := c.m.LoadOrStore(key, &atomic.Int64{})
	v.(*atomic.Int64).Add(1)
}

func (c *counterMap) snapshot() map[string]int64 {
	out := map[string]int64{}
	c.m.Range(func(k, v interface{}) bool {
		out[k.(string)] = v.(*atomic.Int64).Load()
		return true
	})
	return out
}

func newStats() *Stats { return &Stats{start: time.Now()} }

// Snapshot returns the statistics as a JSON-friendly map.
func (s *Stats) Snapshot() map[string]interface{} {
	return map[string]interface{}{
		"uptime_seconds":      int64(time.Since(s.start).Seconds()),
		"requests_total":      s.total.Load(),
		"in_flight":           s.inflight.Load(),
		"webhooks_delivered":  s.webhooksOK.Load(),
		"webhooks_failed":     s.webhooksKO.Load(),
		"verifiedfast_jobs":   s.jobs.Load(),
		"by_api":              s.byAPI.snapshot(),
		"by_status":           s.byStatus.snapshot(),
		"by_fault":            s.byFault.snapshot(),
		"by_event":            s.byEvent.snapshot(),
	}
}

// Prometheus renders the counters in the Prometheus text format.
func (s *Stats) Prometheus() string {
	b := strings.Builder{}
	counter := func(name, help string, v int64) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s counter\n%s %d\n", name, help, name, name, v)
	}
	gauge := func(name, help string, v int64) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s gauge\n%s %d\n", name, help, name, name, v)
	}
	labeled := func(name, help, label string, m map[string]int64) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s counter\n", name, help, name)
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "%s{%s=%q} %d\n", name, label, k, m[k])
		}
	}
	counter("verifysim_requests_total", "Requests served", s.total.Load())
	gauge("verifysim_in_flight", "Requests in flight", s.inflight.Load())
	counter("verifysim_webhooks_delivered_total", "Webhooks delivered successfully", s.webhooksOK.Load())
	counter("verifysim_webhooks_failed_total", "Webhook deliveries that failed", s.webhooksKO.Load())
	counter("verifysim_verifiedfast_jobs_total", "VerifiedFast async jobs created", s.jobs.Load())
	labeled("verifysim_requests_by_api_total", "Requests per API", "api", s.byAPI.snapshot())
	labeled("verifysim_responses_by_status_total", "Responses per HTTP status", "status", s.byStatus.snapshot())
	labeled("verifysim_faults_total", "Injected faults", "fault", s.byFault.snapshot())
	labeled("verifysim_events_total", "Emitted webhook events", "event", s.byEvent.snapshot())
	return b.String()
}
