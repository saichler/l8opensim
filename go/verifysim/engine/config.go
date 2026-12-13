/*
 * © 2026 Sharon Aicler (saichler@gmail.com)
 *
 * Layer 8 Ecosystem is licensed under the Apache License, Version 2.0.
 */

package engine

import "time"

// Options configures the simulator.
//
// Secrets and keys are test-only isolation safeguards: they prevent a
// test process from accepting traffic meant for a real provider, and
// they gate the control plane so no application test accidentally edits
// simulator state. They are not an AAA system.
type Options struct {
	// StripeSecretKey is accepted as the Stripe-style secret on
	// Authorization: Bearer or HTTP Basic (user part). Empty disables
	// the check.
	StripeSecretKey string
	// StripeWebhookSecret signs event bodies. Must be set when webhooks
	// are delivered.
	StripeWebhookSecret string
	// VerifiedFastKey is accepted on Authorization: Bearer or on the
	// x-api-key header. Empty disables the check.
	VerifiedFastKey string
	// ControlKey is required on every /__sim/* request, on either
	// Authorization: Bearer or X-Sim-Control header. Empty disables
	// the check — only safe in loopback-only unit tests.
	ControlKey string

	// PublicBaseURL is the URL embedded in hosted verification links so
	// browsers can reach the simulator from outside KIND. Example:
	// http://localhost:18080.
	PublicBaseURL string

	// WebhookAllowedHosts restricts /__sim/webhook destinations and
	// Stripe callback URLs to hosts in this list. "localhost" and
	// "127.0.0.1" are always allowed in addition.
	WebhookAllowedHosts []string

	// VerifyDefaultTTL is the TTL applied to VerifiedFast cache entries
	// when /v1/verify is called without force=1. Defaults to 24h.
	VerifyDefaultTTL time.Duration

	// SessionExpiry is how long a verification session stays in
	// requires_input before the simulator transitions it to canceled.
	// Default 24h.
	SessionExpiry time.Duration

	// WebhookMaxAttempts caps delivery retries per event. Default 5.
	WebhookMaxAttempts int

	// WebhookBaseBackoff is the initial retry delay; each attempt
	// doubles it. Default 200ms.
	WebhookBaseBackoff time.Duration

	// Clock is the injectable time source. Nil uses RealClock.
	Clock Clock
}

func (o *Options) defaults() {
	if o.VerifyDefaultTTL == 0 {
		o.VerifyDefaultTTL = 24 * time.Hour
	}
	if o.SessionExpiry == 0 {
		o.SessionExpiry = 24 * time.Hour
	}
	if o.WebhookMaxAttempts == 0 {
		o.WebhookMaxAttempts = 5
	}
	if o.WebhookBaseBackoff == 0 {
		o.WebhookBaseBackoff = 200 * time.Millisecond
	}
	if o.Clock == nil {
		o.Clock = RealClock{}
	}
}
