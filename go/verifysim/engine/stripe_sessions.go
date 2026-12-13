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

// Stripe VerificationSession statuses (documented set).
const (
	SessionRequiresInput = "requires_input"
	SessionProcessing    = "processing"
	SessionVerified      = "verified"
	SessionCanceled      = "canceled"
	SessionRequiresAction = "requires_action"
)

// Scenarios drive session outcomes. A session's Scenario is seeded from
// metadata.sim_scenario (if present) or defaults to "success".
const (
	ScenarioSuccess        = "success"
	ScenarioDocInvalid     = "document_unverified_other"
	ScenarioSelfieMismatch = "selfie_unverified_other"
	ScenarioNameMismatch   = "consent_declined"
	ScenarioDelayed        = "delayed"
	ScenarioAbandoned      = "abandoned"
)

// stripeSession is a Stripe Identity VerificationSession plus the fields
// the simulator uses to drive its state machine. Only the JSON-tagged
// fields are serialized.
type stripeSession struct {
	ID              string                 `json:"id"`
	Object          string                 `json:"object"`
	ClientSecret    string                 `json:"client_secret"`
	ClientReference string                 `json:"client_reference_id,omitempty"`
	Created         int64                  `json:"created"`
	LastError       *stripeLastError       `json:"last_error"`
	Livemode        bool                   `json:"livemode"`
	Metadata        map[string]string      `json:"metadata"`
	Options         map[string]interface{} `json:"options"`
	Status          string                 `json:"status"`
	Type            string                 `json:"type"`
	URL             string                 `json:"url,omitempty"`
	VerifiedOutputs map[string]interface{} `json:"verified_outputs,omitempty"`

	// Simulator state. Not serialized.
	Scenario   string    `json:"-"`
	UpdatedAt  time.Time `json:"-"`
	IdemKey    string    `json:"-"`
	IdemHash   string    `json:"-"`
}

// stripeLastError mirrors Stripe's documented error object.
type stripeLastError struct {
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// sessionStore is a concurrency-safe set of sessions plus an idempotency
// index.
type sessionStore struct {
	mu    sync.RWMutex
	items map[string]*stripeSession
	idem  map[string]string // idempotency key -> session id
	clock Clock
}

func newSessionStore(c Clock) *sessionStore {
	return &sessionStore{items: map[string]*stripeSession{}, idem: map[string]string{}, clock: c}
}

func (s *sessionStore) create(sess *stripeSession) {
	s.mu.Lock()
	s.items[sess.ID] = sess
	if sess.IdemKey != "" {
		s.idem[sess.IdemKey] = sess.ID
	}
	s.mu.Unlock()
}

func (s *sessionStore) get(id string) (*stripeSession, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.items[id]
	return v, ok
}

// idempotent returns an existing session for the given idempotency key
// when the parameter hash matches, or (nil, true) when the key exists
// with a different hash (a conflict), or (nil, false) when the key is
// unknown.
func (s *sessionStore) idempotent(key, hash string) (*stripeSession, bool) {
	if key == "" {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.idem[key]
	if !ok {
		return nil, false
	}
	sess := s.items[id]
	if sess != nil && sess.IdemHash == hash {
		return sess, false
	}
	return nil, true
}

// list returns a snapshot of all sessions, newest first.
func (s *sessionStore) list(limit int) []*stripeSession {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*stripeSession, 0, len(s.items))
	for _, v := range s.items {
		out = append(out, v)
	}
	// Newest first by Created.
	for i := 0; i < len(out)-1; i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].Created > out[i].Created {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	if limit > 0 && limit < len(out) {
		out = out[:limit]
	}
	return out
}

// cancel transitions a session to canceled. Already-verified sessions
// cannot be canceled; the caller receives an error.
func (s *sessionStore) cancel(id string) (*stripeSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.items[id]
	if !ok {
		return nil, errSessionNotFound
	}
	if sess.Status == SessionVerified {
		return sess, errCannotCancelVerified
	}
	if sess.Status == SessionCanceled {
		return sess, nil
	}
	sess.Status = SessionCanceled
	sess.UpdatedAt = s.clock.Now()
	return sess, nil
}

// advance moves a session to the next documented state for its scenario.
// Called by the hosted page when the user submits and by the control
// plane /__sim/event.
func (s *sessionStore) advance(id, outcome string) (*stripeSession, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.items[id]
	if !ok {
		return nil, false
	}
	switch outcome {
	case "submit":
		if sess.Status == SessionRequiresInput {
			sess.Status = SessionProcessing
		}
	case ScenarioSuccess:
		sess.Status = SessionVerified
		sess.LastError = nil
		sess.VerifiedOutputs = successOutputs(sess)
	case ScenarioDocInvalid:
		sess.Status = SessionRequiresInput
		sess.LastError = &stripeLastError{Code: "document_unverified_other",
			Reason: "The document could not be verified."}
	case ScenarioSelfieMismatch:
		sess.Status = SessionRequiresInput
		sess.LastError = &stripeLastError{Code: "selfie_unverified_other",
			Reason: "The selfie did not match the document."}
	case ScenarioNameMismatch:
		sess.Status = SessionRequiresInput
		sess.LastError = &stripeLastError{Code: "consent_declined",
			Reason: "The name on the document did not match."}
	case ScenarioAbandoned:
		sess.Status = SessionCanceled
		sess.LastError = &stripeLastError{Code: "abandoned", Reason: "The user abandoned verification."}
	case "cancel":
		sess.Status = SessionCanceled
	}
	sess.UpdatedAt = s.clock.Now()
	return sess, true
}

// reset drops all sessions and the idempotency index.
func (s *sessionStore) reset() {
	s.mu.Lock()
	s.items = map[string]*stripeSession{}
	s.idem = map[string]string{}
	s.mu.Unlock()
}

// expireIdle moves requires_input sessions older than ttl to canceled.
// Called on every tick of the engine's clock advancement (and once per
// control-plane /__sim/clock call).
func (s *sessionStore) expireIdle(ttl time.Duration) []*stripeSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	var expired []*stripeSession
	now := s.clock.Now()
	for _, sess := range s.items {
		if sess.Status != SessionRequiresInput {
			continue
		}
		if now.Sub(sess.UpdatedAt) >= ttl {
			sess.Status = SessionCanceled
			sess.LastError = &stripeLastError{Code: "abandoned",
				Reason: "The verification session timed out without a submission."}
			sess.UpdatedAt = now
			expired = append(expired, sess)
		}
	}
	return expired
}

func successOutputs(sess *stripeSession) map[string]interface{} {
	first := sess.Metadata["sim_first_name"]
	if first == "" {
		first = "Taylor"
	}
	last := sess.Metadata["sim_last_name"]
	if last == "" {
		last = "Simulated"
	}
	dob := sess.Metadata["sim_dob"]
	if dob == "" {
		dob = "1985-06-15"
	}
	return map[string]interface{}{
		"first_name": first,
		"last_name":  last,
		"dob":        map[string]interface{}{"day": 15, "month": 6, "year": 1985, "iso": dob},
		"id_number":  map[string]interface{}{"type": "us_ssn_last4", "value": "0000"},
		"address": map[string]interface{}{
			"country": "US", "state": "TX", "city": "Austin",
			"line1": "1 Simulated St", "postal_code": "73301",
		},
	}
}

// Sentinel errors used by the handler layer to distinguish 404 from 400.
type sessionErr struct{ msg string }

func (e *sessionErr) Error() string { return e.msg }

var (
	errSessionNotFound      = &sessionErr{"no such verification session"}
	errCannotCancelVerified = &sessionErr{"cannot cancel a verified session"}
)
