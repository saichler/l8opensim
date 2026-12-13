/*
 * © 2026 Sharon Aicler (saichler@gmail.com)
 *
 * Layer 8 Ecosystem is licensed under the Apache License, Version 2.0.
 */

package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
)

// Stripe secrets live on Authorization: Basic (user part) or on
// Authorization: Bearer. Idempotency-Key is honored.
func (e *Engine) checkStripeAuth(r *http.Request) bool {
	if e.opt.StripeSecretKey == "" {
		return true
	}
	// Basic auth user part is the key for curl/stripe-go.
	if user, _, ok := r.BasicAuth(); ok && user == e.opt.StripeSecretKey {
		return true
	}
	return bearerToken(r) == e.opt.StripeSecretKey
}

// serveStripeSessionsCollection handles POST (create) and GET (list) for
// /v1/identity/verification_sessions.
func (e *Engine) serveStripeSessionsCollection(w http.ResponseWriter, r *http.Request) {
	if !e.checkStripeAuth(r) {
		writeStripeAuthError(w)
		return
	}
	switch r.Method {
	case http.MethodPost:
		e.createStripeSession(w, r)
	case http.MethodGet:
		e.listStripeSessions(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeStripeError(w, http.StatusMethodNotAllowed, "invalid_request_error", "",
			"Method not allowed.", "")
	}
}

// serveStripeSessionByID routes /v1/identity/verification_sessions/{id}
// and /v1/identity/verification_sessions/{id}/cancel.
func (e *Engine) serveStripeSessionByID(w http.ResponseWriter, r *http.Request) {
	if !e.checkStripeAuth(r) {
		writeStripeAuthError(w)
		return
	}
	tail, _ := matchPrefix(r.URL.Path, "/v1/identity/verification_sessions/")
	switch {
	case tail == "":
		writeStripeInvalidRequest(w, "Missing session id.", "id")
	case strings.HasSuffix(tail, "/cancel"):
		id := strings.TrimSuffix(tail, "/cancel")
		e.cancelStripeSession(w, id)
	default:
		e.getStripeSession(w, tail)
	}
}

func (e *Engine) createStripeSession(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeStripeInvalidRequest(w, "Malformed form body.", "")
		return
	}
	form := r.PostForm
	typ := form.Get("type")
	if typ == "" {
		typ = "document"
	}
	meta := formMap(form, "metadata")
	opts := formMapAny(form, "options")
	clientRef := form.Get("client_reference_id")
	returnURL := form.Get("return_url")

	idemKey := r.Header.Get("Idempotency-Key")
	idemHash := hashForm(r.PostForm)
	if idemKey != "" {
		existing, conflict := e.sessions.idempotent(idemKey, idemHash)
		if conflict {
			writeStripeIdempotencyConflict(w, idemKey)
			return
		}
		if existing != nil {
			writeJSON(w, http.StatusOK, existing)
			return
		}
	}

	id := newID("vs_")
	scenario := meta["sim_scenario"]
	if scenario == "" {
		scenario = ScenarioSuccess
	}
	now := e.opt.Clock.Now()
	sess := &stripeSession{
		ID:              id,
		Object:          "identity.verification_session",
		ClientSecret:    newSecret(id),
		ClientReference: clientRef,
		Created:         now.Unix(),
		Livemode:        false,
		Metadata:        meta,
		Options:         opts,
		Status:          SessionRequiresInput,
		Type:            typ,
		URL:             e.hostedURL(id),
		Scenario:        scenario,
		UpdatedAt:       now,
		IdemKey:         idemKey,
		IdemHash:        idemHash,
	}
	if returnURL != "" {
		sess.Metadata["sim_return_url"] = returnURL
	}
	e.sessions.create(sess)
	writeJSON(w, http.StatusOK, sess)
}

func (e *Engine) getStripeSession(w http.ResponseWriter, id string) {
	sess, ok := e.sessions.get(id)
	if !ok {
		writeStripeNotFound(w, id)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (e *Engine) cancelStripeSession(w http.ResponseWriter, id string) {
	sess, err := e.sessions.cancel(id)
	if err == errSessionNotFound {
		writeStripeNotFound(w, id)
		return
	}
	if err == errCannotCancelVerified {
		writeStripeError(w, http.StatusBadRequest, "invalid_request_error",
			"verification_session_already_verified",
			"This verification session has already been verified and cannot be canceled.", "")
		return
	}
	if err != nil {
		writeStripeServerError(w)
		return
	}
	e.hooks.emit(sess, "identity.verification_session.canceled")
	writeJSON(w, http.StatusOK, sess)
}

func (e *Engine) listStripeSessions(w http.ResponseWriter, r *http.Request) {
	limit := 10
	if n := r.URL.Query().Get("limit"); n != "" {
		if v, ok := parseIntInRange(n, 1, 100); ok {
			limit = v
		}
	}
	items := e.sessions.list(limit)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"object":   "list",
		"url":      "/v1/identity/verification_sessions",
		"has_more": false,
		"data":     items,
	})
}

// hostedURL returns the public URL for the hosted verification page.
func (e *Engine) hostedURL(id string) string {
	base := strings.TrimRight(e.opt.PublicBaseURL, "/")
	if base == "" {
		base = "http://localhost:18080"
	}
	return base + "/sim/hosted/" + id
}

// formMap extracts metadata[key]=val pairs from form values.
func formMap(form url.Values, prefix string) map[string]string {
	out := map[string]string{}
	open := prefix + "["
	for k, vs := range form {
		if !strings.HasPrefix(k, open) || !strings.HasSuffix(k, "]") {
			continue
		}
		key := k[len(open) : len(k)-1]
		if len(vs) > 0 {
			out[key] = vs[0]
		}
	}
	return out
}

// formMapAny is formMap but keeps values as interface{} for Stripe's
// options object.
func formMapAny(form url.Values, prefix string) map[string]interface{} {
	m := formMap(form, prefix)
	out := make(map[string]interface{}, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// hashForm hashes form parameters (excluding the idempotency key itself)
// for idempotent-create comparisons.
func hashForm(form url.Values) string {
	h := sha256.New()
	keys := make([]string, 0, len(form))
	for k := range form {
		keys = append(keys, k)
	}
	sortStrings(keys)
	for _, k := range keys {
		h.Write([]byte(k))
		h.Write([]byte{0})
		for _, v := range form[k] {
			h.Write([]byte(v))
			h.Write([]byte{0})
		}
		h.Write([]byte{1})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// sortStrings is a dependency-free stable sort.
func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j-1] > s[j]; j-- {
			s[j-1], s[j] = s[j], s[j-1]
		}
	}
}

// parseIntInRange parses s as an int clamped to [lo, hi].
func parseIntInRange(s string, lo, hi int) (int, bool) {
	n := 0
	if s == "" {
		return 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int(r-'0')
		if n > hi {
			return hi, true
		}
	}
	if n < lo {
		return lo, true
	}
	return n, true
}
