/*
 * © 2026 Sharon Aicler (saichler@gmail.com)
 *
 * Layer 8 Ecosystem is licensed under the Apache License, Version 2.0.
 */

package engine

import (
	"net/http"
	"strings"
)

// stripeError is the Stripe error envelope: a JSON object with "error"
// carrying type, code, message and optional param. Matches the shape
// documented at https://docs.stripe.com/api/errors.
type stripeError struct {
	Error stripeErrorBody `json:"error"`
}

type stripeErrorBody struct {
	Type    string `json:"type"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
	Param   string `json:"param,omitempty"`
	DocURL  string `json:"doc_url,omitempty"`
}

// writeStripeError writes a Stripe-style error with the given status code.
func writeStripeError(w http.ResponseWriter, status int, typ, code, msg, param string) {
	writeJSON(w, status, stripeError{Error: stripeErrorBody{
		Type: typ, Code: code, Message: msg, Param: param,
	}})
}

// Stripe error helpers for the error types L8Legal adapters can hit.
func writeStripeAuthError(w http.ResponseWriter) {
	writeStripeError(w, http.StatusUnauthorized, "api_error", "api_key_invalid",
		"Invalid API Key provided.", "")
}

func writeStripeInvalidRequest(w http.ResponseWriter, msg, param string) {
	writeStripeError(w, http.StatusBadRequest, "invalid_request_error",
		"parameter_invalid_empty", msg, param)
}

func writeStripeNotFound(w http.ResponseWriter, id string) {
	writeStripeError(w, http.StatusNotFound, "invalid_request_error", "resource_missing",
		"No such verification session: "+id, "id")
}

func writeStripeRateLimited(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "1")
	writeStripeError(w, http.StatusTooManyRequests, "api_error", "rate_limit",
		"Too many requests have been sent.", "")
}

func writeStripeServerError(w http.ResponseWriter) {
	writeStripeError(w, http.StatusInternalServerError, "api_error", "", "Simulated server error.", "")
}

func writeStripeIdempotencyConflict(w http.ResponseWriter, key string) {
	writeStripeError(w, http.StatusBadRequest, "idempotency_error", "idempotency_key_in_use",
		"Idempotency key "+key+" was reused with different parameters.", "")
}

// verifiedFastError is VerifiedFast's documented error envelope: a JSON
// object with top-level code, message and request_id fields.
type verifiedFastError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
}

func writeVerifiedFastError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, verifiedFastError{Code: code, Message: msg, RequestID: newID("req_")})
}

func writeVerifiedFastAuthError(w http.ResponseWriter) {
	writeVerifiedFastError(w, http.StatusUnauthorized, "unauthorized", "Missing or invalid API key.")
}

func writeVerifiedFastInvalidRequest(w http.ResponseWriter, msg string) {
	writeVerifiedFastError(w, http.StatusBadRequest, "invalid_request", msg)
}

func writeVerifiedFastRateLimited(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "1")
	writeVerifiedFastError(w, http.StatusTooManyRequests, "rate_limited", "Too many requests.")
}

// trimQuery returns s with surrounding whitespace removed and lowered.
func trimQuery(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
