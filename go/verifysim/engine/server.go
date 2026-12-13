/*
 * © 2026 Sharon Aicler (saichler@gmail.com)
 *
 * Layer 8 Ecosystem is licensed under the Apache License, Version 2.0.
 */

package engine

import (
	"net/http"
	"strings"
	"time"
)

// Handler returns the simulator HTTP handler: Stripe Identity, VerifiedFast
// and the /__sim/* test control plane, with fault injection and basic
// stats recorded on every request.
func (e *Engine) Handler() http.Handler {
	mux := http.NewServeMux()

	// Health and observability — unauthenticated.
	mux.HandleFunc("/healthz", e.serveHealth)
	mux.HandleFunc("/livez", e.serveHealth)
	mux.HandleFunc("/metrics", e.serveMetrics)

	// Stripe Identity endpoints.
	mux.HandleFunc("/v1/identity/verification_sessions",
		e.wrap("stripe", "/v1/identity/verification_sessions", e.serveStripeSessionsCollection))
	mux.HandleFunc("/v1/identity/verification_sessions/",
		e.wrap("stripe", "/v1/identity/verification_sessions/", e.serveStripeSessionByID))

	// Simulated hosted verification page — reachable from the browser
	// via PublicBaseURL. Served over whatever scheme the request came in
	// on; clearly labeled synthetic. Never accepts real document uploads.
	mux.HandleFunc("/sim/hosted/", e.wrap("stripe", "/sim/hosted/", e.serveHostedPage))

	// VerifiedFast endpoints.
	mux.HandleFunc("/v1/verify", e.wrap("verifiedfast", "/v1/verify", e.serveVerifiedFastVerify))
	mux.HandleFunc("/v1/verify/status/",
		e.wrap("verifiedfast", "/v1/verify/status/", e.serveVerifiedFastStatus))

	// Test-control plane. Kept outside provider namespaces by prefix.
	mux.HandleFunc("/__sim/reset", e.wrapControl(e.serveSimReset))
	mux.HandleFunc("/__sim/state", e.wrapControl(e.serveSimState))
	mux.HandleFunc("/__sim/fault", e.wrapControl(e.serveSimFault))
	mux.HandleFunc("/__sim/license", e.wrapControl(e.serveSimLicense))
	mux.HandleFunc("/__sim/webhook", e.wrapControl(e.serveSimWebhook))
	mux.HandleFunc("/__sim/event", e.wrapControl(e.serveSimEvent))
	mux.HandleFunc("/__sim/clock", e.wrapControl(e.serveSimClock))

	return mux
}

// wrap applies fault injection, in-flight accounting and stats to each
// provider-facing handler. scope is "stripe" or "verifiedfast"; path is
// the registered route prefix used for stats and path-scoped faults.
func (e *Engine) wrap(scope, path string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		e.stats.total.Add(1)
		e.stats.inflight.Add(1)
		e.stats.byAPI.inc(scope)
		defer e.stats.inflight.Add(-1)

		fault, latency := e.faults.pick(scope, r.URL.Path)
		if latency > 0 {
			time.Sleep(latency)
		}
		if fault != "" {
			e.stats.byFault.inc(fault)
			if e.applyFault(w, r, scope, fault) {
				return
			}
		}
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		h(rec, r)
		e.stats.byStatus.inc(http.StatusText(rec.status))
	}
}

// wrapControl enforces the control-plane key and marks control requests
// so they never hit provider stats.
func (e *Engine) wrapControl(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if e.opt.ControlKey != "" {
			given := r.Header.Get("X-Sim-Control")
			if given == "" {
				given = bearerToken(r)
			}
			if given != e.opt.ControlKey {
				writeJSON(w, http.StatusUnauthorized,
					map[string]string{"error": "control-plane key required"})
				return
			}
		}
		e.stats.byAPI.inc("control")
		h(w, r)
	}
}

// applyFault turns the picked fault into a response. Returns true when
// the response has been written and the handler must not run.
func (e *Engine) applyFault(w http.ResponseWriter, r *http.Request, scope, fault string) bool {
	switch fault {
	case FaultHTTP401:
		if scope == "stripe" {
			writeStripeAuthError(w)
		} else {
			writeVerifiedFastAuthError(w)
		}
		return true
	case FaultHTTP400:
		if scope == "stripe" {
			writeStripeInvalidRequest(w, "Simulated bad request.", "")
		} else {
			writeVerifiedFastInvalidRequest(w, "Simulated bad request.")
		}
		return true
	case FaultHTTP429:
		if scope == "stripe" {
			writeStripeRateLimited(w)
		} else {
			writeVerifiedFastRateLimited(w)
		}
		return true
	case FaultHTTP500:
		writeStripeServerError(w)
		return true
	case FaultHTTP503:
		w.Header().Set("Retry-After", "1")
		writeJSON(w, http.StatusServiceUnavailable,
			map[string]string{"error": "simulated service unavailable"})
		return true
	case FaultDropConnection:
		if hj, ok := w.(http.Hijacker); ok {
			if c, _, err := hj.Hijack(); err == nil {
				_ = c.Close()
				return true
			}
		}
		// Fallback for responses already partially written.
		w.WriteHeader(http.StatusInternalServerError)
		return true
	case FaultMalformedBody:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"object":"identity.verification_sess`))
		return true
	case FaultTimeout:
		// Caller-visible slow reply beyond typical budgets.
		time.Sleep(30 * time.Second)
		return false
	}
	return false
}

// serveHealth reports readiness. Kept simple so k8s probes have no auth
// dependency.
func (e *Engine) serveHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "verifysim"})
}

// serveMetrics exports Prometheus metrics.
func (e *Engine) serveMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	_, _ = w.Write([]byte(e.stats.Prometheus()))
}

// statusRecorder captures the HTTP status so stats can attribute it.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// matchPrefix reports whether p starts with prefix and returns the tail.
func matchPrefix(p, prefix string) (string, bool) {
	if !strings.HasPrefix(p, prefix) {
		return "", false
	}
	return p[len(prefix):], true
}
