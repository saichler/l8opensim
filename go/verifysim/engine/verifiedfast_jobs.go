/*
 * © 2026 Sharon Aicler (saichler@gmail.com)
 *
 * Layer 8 Ecosystem is licensed under the Apache License, Version 2.0.
 */

package engine

import (
	"strings"
	"sync"
	"time"
)

// VerifiedFast job statuses.
const (
	JobPending   = "pending"
	JobCompleted = "completed"
	JobFailed    = "failed"
)

// verifyQuery is the normalized lookup key for VerifiedFast /v1/verify.
type verifyQuery struct {
	Type         string // "attorney"
	FirstName    string
	LastName     string
	Jurisdiction string
	LicenseID    string
}

// verifyResult is the payload VerifiedFast returns when a job completes.
type verifyResult struct {
	Match           bool              `json:"match"`
	Matches         []attorneyRecord  `json:"matches"`
	SourceTimestamp time.Time         `json:"source_timestamp"`
	RetrievedAt     time.Time         `json:"retrieved_at"`
	Confidence      string            `json:"confidence,omitempty"` // "exact", "ambiguous", "none"
	Attributes      map[string]string `json:"attributes,omitempty"`
}

// verifyJob is one asynchronous lookup.
type verifyJob struct {
	ID            string
	Query         verifyQuery
	Status        string
	CreatedAt     time.Time
	CompletesAt   time.Time
	Result        *verifyResult
	Err           *verifiedFastError
	ForceRefresh  bool
}

// jobStore is a concurrency-safe map of in-flight and completed jobs.
type jobStore struct {
	mu    sync.RWMutex
	items map[string]*verifyJob
	clock Clock
}

func newJobStore(c Clock) *jobStore {
	return &jobStore{items: map[string]*verifyJob{}, clock: c}
}

// put stores a new job.
func (s *jobStore) put(j *verifyJob) {
	s.mu.Lock()
	s.items[j.ID] = j
	s.mu.Unlock()
}

// get advances the status based on the clock and returns the current job.
func (s *jobStore) get(id string) (*verifyJob, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.items[id]
	if !ok {
		return nil, false
	}
	if j.Status == JobPending && !s.clock.Now().Before(j.CompletesAt) {
		j.Status = JobCompleted
	}
	return j, true
}

func (s *jobStore) reset() {
	s.mu.Lock()
	s.items = map[string]*verifyJob{}
	s.mu.Unlock()
}

// cacheEntry is one memoized verify outcome.
type cacheEntry struct {
	Query     verifyQuery
	Result    verifyResult
	StoredAt  time.Time
	ExpiresAt time.Time
}

// verifyCache memoizes verify outcomes.
type verifyCache struct {
	mu    sync.RWMutex
	items map[string]*cacheEntry
	clock Clock
	ttl   time.Duration
}

func newVerifyCache(c Clock, ttl time.Duration) *verifyCache {
	return &verifyCache{items: map[string]*cacheEntry{}, clock: c, ttl: ttl}
}

func cacheKey(q verifyQuery) string {
	b := strings.Builder{}
	b.WriteString(strings.ToLower(q.Type))
	b.WriteByte('|')
	b.WriteString(strings.ToUpper(q.Jurisdiction))
	b.WriteByte('|')
	b.WriteString(strings.ToUpper(q.LicenseID))
	b.WriteByte('|')
	b.WriteString(strings.ToLower(q.FirstName))
	b.WriteByte('|')
	b.WriteString(strings.ToLower(q.LastName))
	return b.String()
}

// get returns a non-expired result for q, or false.
func (c *verifyCache) get(q verifyQuery) (verifyResult, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	e, ok := c.items[cacheKey(q)]
	if !ok {
		return verifyResult{}, false
	}
	if c.clock.Now().After(e.ExpiresAt) {
		return verifyResult{}, false
	}
	return e.Result, true
}

// put stores a result for q with the configured TTL.
func (c *verifyCache) put(q verifyQuery, r verifyResult) {
	c.mu.Lock()
	now := c.clock.Now()
	c.items[cacheKey(q)] = &cacheEntry{Query: q, Result: r, StoredAt: now, ExpiresAt: now.Add(c.ttl)}
	c.mu.Unlock()
}

// invalidate drops a cache entry for q. Used by force=1 refresh.
func (c *verifyCache) invalidate(q verifyQuery) {
	c.mu.Lock()
	delete(c.items, cacheKey(q))
	c.mu.Unlock()
}

func (c *verifyCache) reset() {
	c.mu.Lock()
	c.items = map[string]*cacheEntry{}
	c.mu.Unlock()
}

// buildResult turns matches into a verifyResult. match=false when the
// slice is empty.
func buildResult(clock Clock, matches []attorneyRecord) verifyResult {
	now := clock.Now()
	r := verifyResult{
		Matches:         matches,
		SourceTimestamp: now.Add(-6 * time.Hour),
		RetrievedAt:     now,
	}
	switch {
	case len(matches) == 0:
		r.Match = false
		r.Confidence = "none"
	case len(matches) == 1:
		r.Match = true
		r.Confidence = "exact"
	default:
		r.Match = true
		r.Confidence = "ambiguous"
	}
	return r
}
