/*
 * © 2026 Sharon Aicler (saichler@gmail.com)
 *
 * Layer 8 Ecosystem is licensed under the Apache License, Version 2.0.
 */

package engine

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// serveSimReset clears all simulator state and restores default fixtures.
func (e *Engine) serveSimReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST only"})
		return
	}
	e.Reset()
	writeJSON(w, http.StatusOK, map[string]string{"status": "reset"})
}

// serveSimState returns a point-in-time snapshot of simulator state.
func (e *Engine) serveSimState(w http.ResponseWriter, r *http.Request) {
	e.destMu.RLock()
	dests := make([]*webhookDestination, 0, len(e.dests))
	for _, d := range e.dests {
		dests = append(dests, d)
	}
	e.destMu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"clock":              e.opt.Clock.Now().UTC().Format(time.RFC3339Nano),
		"sessions":           e.sessions.list(0),
		"attorneys":          e.registry.list(),
		"webhook_destinations": dests,
		"faults":             e.faults.snapshot(),
		"stats":              e.stats.Snapshot(),
	})
}

// faultBody is the /__sim/fault request payload.
type faultBody struct {
	Name    string        `json:"name"`
	Scope   string        `json:"scope"`
	Path    string        `json:"path,omitempty"`
	Rate    float64       `json:"rate"`
	Count   int           `json:"count,omitempty"`
	LatencyMs int         `json:"latency_ms,omitempty"`
	Clear   bool          `json:"clear,omitempty"`
}

// serveSimFault installs or clears a fault rule.
func (e *Engine) serveSimFault(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST only"})
		return
	}
	var body faultBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if body.Clear {
		e.faults.clear()
		writeJSON(w, http.StatusOK, map[string]string{"status": "cleared"})
		return
	}
	if !knownFaults[body.Name] {
		writeJSON(w, http.StatusBadRequest,
			map[string]string{"error": "unknown fault " + body.Name})
		return
	}
	if body.Rate < 0 || body.Rate > 1 {
		writeJSON(w, http.StatusBadRequest,
			map[string]string{"error": "rate must be between 0 and 1"})
		return
	}
	if body.Scope == "" {
		body.Scope = "all"
	}
	e.faults.add(faultRule{
		Name:    body.Name,
		Scope:   body.Scope,
		Path:    body.Path,
		Rate:    body.Rate,
		Count:   body.Count,
		Latency: time.Duration(body.LatencyMs) * time.Millisecond,
	})
	writeJSON(w, http.StatusOK, map[string]string{"status": "installed"})
}

// licenseBody controls synthetic license fixtures.
type licenseBody struct {
	LicenseID    string `json:"license_id"`
	Jurisdiction string `json:"jurisdiction"`
	Status       string `json:"status"`
	Note         string `json:"note,omitempty"`

	// Upsert fields
	FirstName     string            `json:"first_name,omitempty"`
	LastName      string            `json:"last_name,omitempty"`
	AdmissionDate string            `json:"admission_date,omitempty"`
	Contact       map[string]string `json:"contact,omitempty"`
}

// serveSimLicense mutates attorney records: change status or upsert.
func (e *Engine) serveSimLicense(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST only"})
		return
	}
	var body licenseBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if body.LicenseID == "" || body.Jurisdiction == "" {
		writeJSON(w, http.StatusBadRequest,
			map[string]string{"error": "license_id and jurisdiction required"})
		return
	}
	body.Jurisdiction = strings.ToUpper(body.Jurisdiction)
	body.LicenseID = strings.ToUpper(body.LicenseID)
	if body.FirstName != "" || body.LastName != "" || body.AdmissionDate != "" {
		rec := attorneyRecord{
			LicenseID:     body.LicenseID,
			Jurisdiction:  body.Jurisdiction,
			FirstName:     body.FirstName,
			LastName:      body.LastName,
			Status:        defStr(body.Status, LicenseActive),
			AdmissionDate: body.AdmissionDate,
			Contact:       body.Contact,
		}
		e.registry.upsert(rec)
		// Invalidate every cached lookup for this record.
		e.cache.reset()
		writeJSON(w, http.StatusOK, map[string]string{"status": "upserted"})
		return
	}
	if body.Status == "" {
		writeJSON(w, http.StatusBadRequest,
			map[string]string{"error": "status is required"})
		return
	}
	if !e.registry.setStatus(body.Jurisdiction, body.LicenseID, body.Status, body.Note) {
		writeJSON(w, http.StatusNotFound,
			map[string]string{"error": "no such license"})
		return
	}
	e.cache.reset()
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

// webhookBody configures a signed-callback destination.
type webhookBody struct {
	Name        string   `json:"name"`
	URL         string   `json:"url"`
	Secret      string   `json:"secret,omitempty"`
	Events      []string `json:"events,omitempty"`
	MaxAttempts int      `json:"max_attempts,omitempty"`
	BaseBackoffMs int    `json:"base_backoff_ms,omitempty"`
	Remove      bool     `json:"remove,omitempty"`
}

// serveSimWebhook registers or removes a webhook destination.
func (e *Engine) serveSimWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST only"})
		return
	}
	var body webhookBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if body.Name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name required"})
		return
	}
	if body.Remove {
		e.destMu.Lock()
		delete(e.dests, body.Name)
		e.destMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
		return
	}
	if err := allowedURL(body.URL, e.opt.WebhookAllowedHosts); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	dest := &webhookDestination{
		Name: body.Name, URL: body.URL, Secret: body.Secret, Events: body.Events,
		MaxAttempts: body.MaxAttempts,
		BaseBackoff: time.Duration(body.BaseBackoffMs) * time.Millisecond,
	}
	e.destMu.Lock()
	e.dests[body.Name] = dest
	e.destMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"status": "registered"})
}

// eventBody triggers an outcome / event delivery on a session.
type eventBody struct {
	SessionID string `json:"session_id"`
	Outcome   string `json:"outcome"`     // scenario name or "cancel"
	EventType string `json:"event_type"`  // explicit event name (overrides outcome mapping)
}

// serveSimEvent moves a session to the requested state and emits the
// matching webhook event. Used when the test does not drive the hosted
// page directly.
func (e *Engine) serveSimEvent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST only"})
		return
	}
	var body eventBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	sess, ok := e.sessions.get(body.SessionID)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such session"})
		return
	}
	outcome := body.Outcome
	if outcome == "" {
		outcome = ScenarioSuccess
	}
	e.sessions.advance(body.SessionID, outcome)
	if body.EventType != "" {
		e.hooks.emit(sess, body.EventType)
	} else {
		e.hooks.emit(sess, outcomeToEvent(outcome))
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "emitted"})
}

// clockBody advances the fake clock.
type clockBody struct {
	AdvanceMs int `json:"advance_ms"`
}

// serveSimClock advances a fake clock and expires idle sessions.
func (e *Engine) serveSimClock(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST only"})
		return
	}
	fake, ok := e.opt.Clock.(*FakeClock)
	if !ok {
		writeJSON(w, http.StatusBadRequest,
			map[string]string{"error": "server is using a real clock"})
		return
	}
	var body clockBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	fake.Advance(time.Duration(body.AdvanceMs) * time.Millisecond)
	expired := e.sessions.expireIdle(e.opt.SessionExpiry)
	for _, sess := range expired {
		e.hooks.emit(sess, "identity.verification_session.canceled")
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":          "advanced",
		"now":             fake.Now().UTC().Format(time.RFC3339Nano),
		"expired_sessions": len(expired),
	})
}

// outcomeToEvent maps control-plane scenarios to Stripe event names.
func outcomeToEvent(outcome string) string {
	switch outcome {
	case ScenarioSuccess:
		return "identity.verification_session.verified"
	case ScenarioDocInvalid, ScenarioSelfieMismatch, ScenarioNameMismatch:
		return "identity.verification_session.requires_input"
	case ScenarioAbandoned, "cancel":
		return "identity.verification_session.canceled"
	default:
		return "identity.verification_session." + outcome
	}
}
