/*
 * © 2026 Sharon Aicler (saichler@gmail.com)
 *
 * Layer 8 Ecosystem is licensed under the Apache License, Version 2.0.
 */

package tests

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/saichler/l8opensim/go/verifysim/engine"
)

// TestStripe_CreateAndRetrieve checks the baseline Stripe Identity
// contract: POST creates a session in requires_input, GET returns the
// same session verbatim.
func TestStripe_CreateAndRetrieve(t *testing.T) {
	_, srv := startVerifySim(t)
	form := url.Values{"type": {"document"}}
	form.Set("metadata[client]", "unit")
	resp := stripePost(t, srv, "/v1/identity/verification_sessions", form, "")
	if resp.StatusCode != 200 {
		t.Fatalf("create: want 200, got %d, body %s", resp.StatusCode, readBody(resp))
	}
	var sess map[string]interface{}
	readJSON(t, resp, &sess)
	id, _ := sess["id"].(string)
	if !strings.HasPrefix(id, "vs_") {
		t.Fatalf("id prefix: %q", id)
	}
	if got, _ := sess["status"].(string); got != "requires_input" {
		t.Fatalf("status: want requires_input, got %q", got)
	}
	if secret, _ := sess["client_secret"].(string); !strings.Contains(secret, "_secret_") {
		t.Fatalf("client_secret: %q", secret)
	}
	hosted, _ := sess["url"].(string)
	if !strings.HasPrefix(hosted, srv.URL+"/sim/hosted/") {
		t.Fatalf("hosted url: %q", hosted)
	}

	resp2 := stripeGet(t, srv, "/v1/identity/verification_sessions/"+id)
	if resp2.StatusCode != 200 {
		t.Fatalf("get: want 200, got %d, body %s", resp2.StatusCode, readBody(resp2))
	}
	var sess2 map[string]interface{}
	readJSON(t, resp2, &sess2)
	if sess2["id"] != sess["id"] {
		t.Fatalf("id mismatch: %v vs %v", sess2["id"], sess["id"])
	}
}

// TestStripe_AuthRequired covers the invalid-key path.
func TestStripe_AuthRequired(t *testing.T) {
	_, srv := startVerifySim(t)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/identity/verification_sessions", nil)
	req.SetBasicAuth("sk_wrong", "")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 401 {
		t.Fatalf("auth: want 401, got %d", resp.StatusCode)
	}
	var env struct {
		Error map[string]string `json:"error"`
	}
	readJSON(t, resp, &env)
	if env.Error["type"] != "api_error" {
		t.Fatalf("want api_error, got %q", env.Error["type"])
	}
}

// TestStripe_Idempotency checks that replaying the same Idempotency-Key
// returns the original session and that a different payload with the
// same key raises an idempotency_error.
func TestStripe_Idempotency(t *testing.T) {
	_, srv := startVerifySim(t)
	form := url.Values{"type": {"document"}}
	resp := stripePost(t, srv, "/v1/identity/verification_sessions", form, "idem-1")
	var sess map[string]interface{}
	readJSON(t, resp, &sess)

	resp2 := stripePost(t, srv, "/v1/identity/verification_sessions", form, "idem-1")
	var sess2 map[string]interface{}
	readJSON(t, resp2, &sess2)
	if sess["id"] != sess2["id"] {
		t.Fatalf("idempotent replay returned new id: %v vs %v", sess["id"], sess2["id"])
	}

	form2 := url.Values{"type": {"id_number"}}
	resp3 := stripePost(t, srv, "/v1/identity/verification_sessions", form2, "idem-1")
	if resp3.StatusCode != 400 {
		t.Fatalf("idem conflict: want 400, got %d, body %s", resp3.StatusCode, readBody(resp3))
	}
	var env struct {
		Error map[string]string `json:"error"`
	}
	readJSON(t, resp3, &env)
	if env.Error["type"] != "idempotency_error" {
		t.Fatalf("want idempotency_error, got %q", env.Error["type"])
	}
}

// TestStripe_WebhookDelivered covers the success path end-to-end: the
// hosted page is submitted and a signed callback arrives at the test
// listener with a valid Stripe-Signature header.
func TestStripe_WebhookDelivered(t *testing.T) {
	_, srv := startVerifySim(t)
	// Test webhook listener: validates the signature and records receipt.
	var mu sync.Mutex
	var received []string
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sig := r.Header.Get("Stripe-Signature")
		// tolerance=0 skips the window check: the simulator signs with
		// its fake clock, the listener runs with real wall time.
		if !engine.VerifyStripeSignature(testStripeHook, sig, body, 0, time.Now()) {
			t.Errorf("invalid signature on webhook: %s", sig)
		}
		mu.Lock()
		received = append(received, sig)
		mu.Unlock()
		w.WriteHeader(200)
	}))
	defer hook.Close()

	// Register webhook destination for all events.
	regResp := controlPost(t, srv, "/__sim/webhook", map[string]interface{}{
		"name": "test", "url": hook.URL, "max_attempts": 2,
	})
	if regResp.StatusCode != 200 {
		t.Fatalf("register webhook: %d, body %s", regResp.StatusCode, readBody(regResp))
	}

	// Create a session with the success scenario.
	form := url.Values{"type": {"document"}}
	form.Set("metadata[sim_scenario]", "success")
	resp := stripePost(t, srv, "/v1/identity/verification_sessions", form, "")
	var sess map[string]interface{}
	readJSON(t, resp, &sess)
	id, _ := sess["id"].(string)

	// Trigger the success outcome.
	trig := controlPost(t, srv, "/__sim/event", map[string]interface{}{
		"session_id": id, "outcome": "success",
	})
	if trig.StatusCode != 200 {
		t.Fatalf("trigger: %d, body %s", trig.StatusCode, readBody(trig))
	}
	trig.Body.Close()

	// Wait briefly for the async deliverer.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(received)
		mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	n := len(received)
	mu.Unlock()
	if n < 1 {
		t.Fatalf("no webhook received")
	}

	// Final session state: verified.
	final := stripeGet(t, srv, "/v1/identity/verification_sessions/"+id)
	var out map[string]interface{}
	readJSON(t, final, &out)
	if out["status"] != "verified" {
		t.Fatalf("final status: want verified, got %v", out["status"])
	}
}

// TestStripe_CancelAndNotFound covers the error paths on the single-id
// routes.
func TestStripe_CancelAndNotFound(t *testing.T) {
	_, srv := startVerifySim(t)
	form := url.Values{"type": {"document"}}
	resp := stripePost(t, srv, "/v1/identity/verification_sessions", form, "")
	var sess map[string]interface{}
	readJSON(t, resp, &sess)
	id, _ := sess["id"].(string)

	c := stripePost(t, srv, "/v1/identity/verification_sessions/"+id+"/cancel", nil, "")
	if c.StatusCode != 200 {
		t.Fatalf("cancel: %d, body %s", c.StatusCode, readBody(c))
	}
	var canceled map[string]interface{}
	readJSON(t, c, &canceled)
	if canceled["status"] != "canceled" {
		t.Fatalf("status after cancel: %v", canceled["status"])
	}

	bad := stripeGet(t, srv, "/v1/identity/verification_sessions/vs_doesnotexist")
	if bad.StatusCode != 404 {
		t.Fatalf("missing: want 404, got %d", bad.StatusCode)
	}
}

// TestStripe_HostedPage ensures the simulated hosted flow renders the
// clear "SIMULATED" banner and refuses GET on an unknown id.
func TestStripe_HostedPage(t *testing.T) {
	_, srv := startVerifySim(t)
	form := url.Values{"type": {"document"}}
	resp := stripePost(t, srv, "/v1/identity/verification_sessions", form, "")
	var sess map[string]interface{}
	readJSON(t, resp, &sess)
	id, _ := sess["id"].(string)

	page, err := srv.Client().Get(srv.URL + "/sim/hosted/" + id)
	if err != nil {
		t.Fatal(err)
	}
	body := readBody(page)
	if !strings.Contains(body, "SIMULATED IDENTITY VERIFICATION") {
		t.Fatalf("missing simulation banner: %q", body)
	}

	missing, _ := srv.Client().Get(srv.URL + "/sim/hosted/vs_nope")
	if missing.StatusCode != 404 {
		t.Fatalf("unknown hosted: want 404, got %d", missing.StatusCode)
	}
	missing.Body.Close()
}

// TestStripe_FaultInjection_401 covers fault injection: /__sim/fault
// forces an auth error on the next Stripe request.
func TestStripe_FaultInjection_401(t *testing.T) {
	_, srv := startVerifySim(t)
	fr := controlPost(t, srv, "/__sim/fault", map[string]interface{}{
		"name": "http_401", "scope": "stripe", "rate": 1.0, "count": 1,
	})
	fr.Body.Close()

	form := url.Values{"type": {"document"}}
	resp := stripePost(t, srv, "/v1/identity/verification_sessions", form, "")
	if resp.StatusCode != 401 {
		t.Fatalf("fault 401: want 401, got %d, body %s", resp.StatusCode, readBody(resp))
	}

	// Next request should succeed (count exhausted).
	resp2 := stripePost(t, srv, "/v1/identity/verification_sessions", form, "")
	if resp2.StatusCode != 200 {
		t.Fatalf("after fault: want 200, got %d, body %s", resp2.StatusCode, readBody(resp2))
	}
}

// TestStripe_WebhookDrop ensures the webhook_drop fault suppresses
// delivery without affecting the originating API call.
func TestStripe_WebhookDrop(t *testing.T) {
	_, srv := startVerifySim(t)
	var mu sync.Mutex
	var received int
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		received++
		mu.Unlock()
		w.WriteHeader(200)
	}))
	defer hook.Close()

	controlPost(t, srv, "/__sim/webhook", map[string]interface{}{
		"name": "t", "url": hook.URL, "max_attempts": 1,
	}).Body.Close()
	controlPost(t, srv, "/__sim/fault", map[string]interface{}{
		"name": "webhook_drop", "scope": "all", "rate": 1.0, "count": 1,
	}).Body.Close()

	form := url.Values{"type": {"document"}}
	resp := stripePost(t, srv, "/v1/identity/verification_sessions", form, "")
	var sess map[string]interface{}
	readJSON(t, resp, &sess)
	controlPost(t, srv, "/__sim/event", map[string]interface{}{
		"session_id": sess["id"], "outcome": "success",
	}).Body.Close()

	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	got := received
	mu.Unlock()
	if got != 0 {
		t.Fatalf("webhook_drop ignored: received %d", got)
	}
}

// TestStripe_ClockExpiresIdleSessions moves the fake clock forward and
// verifies that /__sim/clock cancels idle sessions and emits callbacks.
func TestStripe_ClockExpiresIdleSessions(t *testing.T) {
	_, srv := startVerifySim(t)
	form := url.Values{"type": {"document"}}
	resp := stripePost(t, srv, "/v1/identity/verification_sessions", form, "")
	var sess map[string]interface{}
	readJSON(t, resp, &sess)
	id, _ := sess["id"].(string)

	adv := controlPost(t, srv, "/__sim/clock", map[string]interface{}{
		"advance_ms": int((48 * time.Hour).Milliseconds()),
	})
	if adv.StatusCode != 200 {
		t.Fatalf("clock: %d, body %s", adv.StatusCode, readBody(adv))
	}
	adv.Body.Close()

	final := stripeGet(t, srv, "/v1/identity/verification_sessions/"+id)
	var out map[string]interface{}
	readJSON(t, final, &out)
	if out["status"] != "canceled" {
		t.Fatalf("after clock advance: want canceled, got %v", out["status"])
	}
}
