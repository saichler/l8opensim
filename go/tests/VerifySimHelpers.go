/*
 * © 2026 Sharon Aicler (saichler@gmail.com)
 *
 * Layer 8 Ecosystem is licensed under the Apache License, Version 2.0.
 */

package tests

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/saichler/l8opensim/go/verifysim/engine"
)

// Test-only secrets. Clear they are not real credentials.
const (
	testStripeKey     = "sk_test_sim"
	testStripeHook    = "whsec_sim"
	testVerifiedKey   = "rk_sim"
	testControlKey    = "ctl_sim"
)

// startVerifySim returns a running simulator backed by a FakeClock so
// tests can advance time deterministically. The hosted-URL base is set
// to the httptest server's address so the page is reachable from any
// browser the test spawns.
func startVerifySim(t *testing.T) (*engine.Engine, *httptest.Server) {
	t.Helper()
	// Start a server with a placeholder so we learn its URL, then build
	// the real engine with that URL and swap the handler in.
	placeholder := engine.New(engine.Options{})
	srv := httptest.NewServer(placeholder.Handler())
	placeholder.Close()

	e := engine.New(engine.Options{
		StripeSecretKey:     testStripeKey,
		StripeWebhookSecret: testStripeHook,
		VerifiedFastKey:     testVerifiedKey,
		ControlKey:          testControlKey,
		Clock:               engine.NewFakeClock(time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)),
		PublicBaseURL:       srv.URL,
	})
	srv.Config.Handler = e.Handler()

	t.Cleanup(func() {
		srv.Close()
		e.Close()
	})
	return e, srv
}

// stripePost issues a POST to the Stripe endpoint with form encoding and
// test-only Basic auth (secret in the user part, matching Stripe's docs).
func stripePost(t *testing.T, srv *httptest.Server, path string, form url.Values, idempotency string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, srv.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.SetBasicAuth(testStripeKey, "")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if idempotency != "" {
		req.Header.Set("Idempotency-Key", idempotency)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("stripe POST %s: %v", path, err)
	}
	return resp
}

// stripeGet issues a GET to the Stripe endpoint.
func stripeGet(t *testing.T, srv *httptest.Server, path string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.SetBasicAuth(testStripeKey, "")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("stripe GET %s: %v", path, err)
	}
	return resp
}

// verifiedFastGet issues a GET to a VerifiedFast endpoint.
func verifiedFastGet(t *testing.T, srv *httptest.Server, path string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+testVerifiedKey)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("verifiedfast GET %s: %v", path, err)
	}
	return resp
}

// controlPost issues an authenticated POST to the /__sim/* control plane.
func controlPost(t *testing.T, srv *httptest.Server, path string, body interface{}) *http.Response {
	t.Helper()
	var buf []byte
	if body != nil {
		var err error
		buf, err = json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
	}
	req, err := http.NewRequest(http.MethodPost, srv.URL+path, bytes.NewReader(buf))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Sim-Control", testControlKey)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("control POST %s: %v", path, err)
	}
	return resp
}

// readJSON decodes a response body into v and closes the body.
func readJSON(t *testing.T, resp *http.Response, v interface{}) {
	t.Helper()
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatalf("decode: %v", err)
	}
}

// readBody returns the body as a string and closes it.
func readBody(resp *http.Response) string {
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}
