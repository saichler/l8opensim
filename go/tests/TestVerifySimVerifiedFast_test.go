/*
 * © 2026 Sharon Aicler (saichler@gmail.com)
 *
 * Layer 8 Ecosystem is licensed under the Apache License, Version 2.0.
 */

package tests

import (
	"net/http"
	"net/url"
	"testing"
	"time"
)

// TestVerifiedFast_ActiveMatch covers the exact-match path: TX SIM001
// returns match=true, confidence=exact once the async job completes.
func TestVerifiedFast_ActiveMatch(t *testing.T) {
	e, srv := startVerifySim(t)
	q := url.Values{}
	q.Set("type", "attorney")
	q.Set("jurisdiction", "TX")
	q.Set("license_id", "SIM001")
	resp := verifiedFastGet(t, srv, "/v1/verify?"+q.Encode())
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("new job: want 202, got %d, body %s", resp.StatusCode, readBody(resp))
	}
	var job map[string]interface{}
	readJSON(t, resp, &job)
	jobID, _ := job["job_id"].(string)
	if job["status"] != "pending" {
		t.Fatalf("status: want pending, got %v", job["status"])
	}

	// Still pending immediately.
	early := verifiedFastGet(t, srv, "/v1/verify/status/"+jobID)
	if early.StatusCode != http.StatusAccepted {
		t.Fatalf("early status: want 202, got %d", early.StatusCode)
	}
	early.Body.Close()

	// Advance the fake clock past the pending window.
	e.Clock().Advance(time.Second)

	final := verifiedFastGet(t, srv, "/v1/verify/status/"+jobID)
	if final.StatusCode != http.StatusOK {
		t.Fatalf("completed: want 200, got %d, body %s", final.StatusCode, readBody(final))
	}
	var done map[string]interface{}
	readJSON(t, final, &done)
	if done["status"] != "completed" {
		t.Fatalf("final status: %v", done["status"])
	}
	result, _ := done["result"].(map[string]interface{})
	if result == nil {
		t.Fatalf("no result in completed job: %v", done)
	}
	if result["match"] != true {
		t.Fatalf("match: %v", result["match"])
	}
	if result["confidence"] != "exact" {
		t.Fatalf("confidence: %v", result["confidence"])
	}
}

// TestVerifiedFast_Suspended covers the suspended-status fixture.
func TestVerifiedFast_Suspended(t *testing.T) {
	e, srv := startVerifySim(t)
	q := url.Values{"type": {"attorney"}, "jurisdiction": {"TX"}, "license_id": {"SIM002"}}
	first := verifiedFastGet(t, srv, "/v1/verify?"+q.Encode())
	var job map[string]interface{}
	readJSON(t, first, &job)
	e.Clock().Advance(time.Second)
	final := verifiedFastGet(t, srv, "/v1/verify/status/"+job["job_id"].(string))
	var done map[string]interface{}
	readJSON(t, final, &done)
	result := done["result"].(map[string]interface{})
	matches := result["matches"].([]interface{})
	if len(matches) != 1 {
		t.Fatalf("matches: %v", matches)
	}
	rec := matches[0].(map[string]interface{})
	if rec["status"] != "suspended" {
		t.Fatalf("status: %v", rec["status"])
	}
}

// TestVerifiedFast_UnknownBar covers the no-match path.
func TestVerifiedFast_UnknownBar(t *testing.T) {
	e, srv := startVerifySim(t)
	q := url.Values{"type": {"attorney"}, "jurisdiction": {"TX"}, "license_id": {"SIMZZZ"}}
	first := verifiedFastGet(t, srv, "/v1/verify?"+q.Encode())
	var job map[string]interface{}
	readJSON(t, first, &job)
	e.Clock().Advance(time.Second)
	final := verifiedFastGet(t, srv, "/v1/verify/status/"+job["job_id"].(string))
	var done map[string]interface{}
	readJSON(t, final, &done)
	result := done["result"].(map[string]interface{})
	if result["match"] != false {
		t.Fatalf("match: %v", result["match"])
	}
	if result["confidence"] != "none" {
		t.Fatalf("confidence: %v", result["confidence"])
	}
}

// TestVerifiedFast_Cache covers cached path: a second call returns the
// stored outcome immediately (HTTP 200 instead of 202).
func TestVerifiedFast_Cache(t *testing.T) {
	_, srv := startVerifySim(t)
	q := url.Values{"type": {"attorney"}, "jurisdiction": {"TX"}, "license_id": {"SIM001"}}
	first := verifiedFastGet(t, srv, "/v1/verify?"+q.Encode())
	if first.StatusCode != http.StatusAccepted {
		t.Fatalf("first: want 202, got %d", first.StatusCode)
	}
	first.Body.Close()

	second := verifiedFastGet(t, srv, "/v1/verify?"+q.Encode())
	if second.StatusCode != http.StatusOK {
		t.Fatalf("cached: want 200, got %d, body %s", second.StatusCode, readBody(second))
	}
	var job map[string]interface{}
	readJSON(t, second, &job)
	if job["status"] != "completed" {
		t.Fatalf("cached status: %v", job["status"])
	}
}

// TestVerifiedFast_ForceRefresh covers force=1: cached entries are
// bypassed and a fresh async job runs.
func TestVerifiedFast_ForceRefresh(t *testing.T) {
	_, srv := startVerifySim(t)
	q := url.Values{"type": {"attorney"}, "jurisdiction": {"TX"}, "license_id": {"SIM001"}}
	first := verifiedFastGet(t, srv, "/v1/verify?"+q.Encode())
	first.Body.Close()

	q.Set("force", "1")
	second := verifiedFastGet(t, srv, "/v1/verify?"+q.Encode())
	if second.StatusCode != http.StatusAccepted {
		t.Fatalf("force: want 202, got %d", second.StatusCode)
	}
	second.Body.Close()
}

// TestVerifiedFast_MultipleJurisdictions covers the name search that
// matches two records (TX + CA active for SIM001).
func TestVerifiedFast_MultipleJurisdictions(t *testing.T) {
	e, srv := startVerifySim(t)
	q := url.Values{"type": {"attorney"}, "first_name": {"Avery"}, "last_name": {"Simone"}}
	resp := verifiedFastGet(t, srv, "/v1/verify?"+q.Encode())
	var job map[string]interface{}
	readJSON(t, resp, &job)
	e.Clock().Advance(time.Second)
	final := verifiedFastGet(t, srv, "/v1/verify/status/"+job["job_id"].(string))
	var done map[string]interface{}
	readJSON(t, final, &done)
	result := done["result"].(map[string]interface{})
	matches := result["matches"].([]interface{})
	if len(matches) != 2 {
		t.Fatalf("matches: want 2, got %d", len(matches))
	}
	if result["confidence"] != "ambiguous" {
		t.Fatalf("confidence: want ambiguous, got %v", result["confidence"])
	}
}

// TestVerifiedFast_ControlLicenseUpdate changes a license status via
// /__sim/license and verifies the new result after force refresh.
func TestVerifiedFast_ControlLicenseUpdate(t *testing.T) {
	e, srv := startVerifySim(t)
	// Suspend SIM001 TX.
	up := controlPost(t, srv, "/__sim/license", map[string]interface{}{
		"license_id": "SIM001", "jurisdiction": "TX",
		"status": "suspended", "note": "Simulated post-approval suspension.",
	})
	if up.StatusCode != 200 {
		t.Fatalf("license update: %d, body %s", up.StatusCode, readBody(up))
	}
	up.Body.Close()

	q := url.Values{"type": {"attorney"}, "jurisdiction": {"TX"}, "license_id": {"SIM001"}}
	resp := verifiedFastGet(t, srv, "/v1/verify?"+q.Encode())
	var job map[string]interface{}
	readJSON(t, resp, &job)
	e.Clock().Advance(time.Second)
	final := verifiedFastGet(t, srv, "/v1/verify/status/"+job["job_id"].(string))
	var done map[string]interface{}
	readJSON(t, final, &done)
	matches := done["result"].(map[string]interface{})["matches"].([]interface{})
	if len(matches) != 1 {
		t.Fatalf("matches: %v", matches)
	}
	rec := matches[0].(map[string]interface{})
	if rec["status"] != "suspended" {
		t.Fatalf("status after control update: %v", rec["status"])
	}
}

// TestVerifiedFast_Auth covers unauthorized access.
func TestVerifiedFast_Auth(t *testing.T) {
	_, srv := startVerifySim(t)
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/verify?type=attorney&last_name=Simone", nil)
	// No key.
	resp, _ := srv.Client().Do(req)
	if resp.StatusCode != 401 {
		t.Fatalf("auth: want 401, got %d", resp.StatusCode)
	}
	resp.Body.Close()
}

// TestVerifiedFast_MissingRequired covers validation.
func TestVerifiedFast_MissingRequired(t *testing.T) {
	_, srv := startVerifySim(t)
	resp := verifiedFastGet(t, srv, "/v1/verify?type=attorney")
	if resp.StatusCode != 400 {
		t.Fatalf("missing: want 400, got %d, body %s", resp.StatusCode, readBody(resp))
	}
}

// TestControl_Reset clears all state.
func TestControl_Reset(t *testing.T) {
	e, srv := startVerifySim(t)
	form := url.Values{"type": {"document"}}
	stripePost(t, srv, "/v1/identity/verification_sessions", form, "").Body.Close()
	if len(e.Stats().Snapshot()) == 0 {
		t.Fatal("stats empty")
	}
	r := controlPost(t, srv, "/__sim/reset", nil)
	if r.StatusCode != 200 {
		t.Fatalf("reset: %d, body %s", r.StatusCode, readBody(r))
	}
	// After reset, verify defaults are back and the previously-created
	// session is gone.
	state := controlPost(t, srv, "/__sim/state", nil)
	var sState map[string]interface{}
	readJSON(t, state, &sState)
	sessions, _ := sState["sessions"].([]interface{})
	if len(sessions) != 0 {
		t.Fatalf("sessions after reset: %d", len(sessions))
	}
	attorneys, _ := sState["attorneys"].([]interface{})
	if len(attorneys) < 4 {
		t.Fatalf("attorneys after reset: %d", len(attorneys))
	}
}

// TestControl_Unauthorized denies access without the key.
func TestControl_Unauthorized(t *testing.T) {
	_, srv := startVerifySim(t)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/__sim/reset", nil)
	resp, _ := srv.Client().Do(req)
	if resp.StatusCode != 401 {
		t.Fatalf("control auth: want 401, got %d", resp.StatusCode)
	}
	resp.Body.Close()
}

// TestControl_WebhookAllowlist rejects an external URL.
func TestControl_WebhookAllowlist(t *testing.T) {
	_, srv := startVerifySim(t)
	r := controlPost(t, srv, "/__sim/webhook", map[string]interface{}{
		"name": "bad", "url": "http://example.com/evil",
	})
	if r.StatusCode != 400 {
		t.Fatalf("allowlist: want 400, got %d, body %s", r.StatusCode, readBody(r))
	}
}
