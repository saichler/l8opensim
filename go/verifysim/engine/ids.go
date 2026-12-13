/*
 * © 2026 Sharon Aicler (saichler@gmail.com)
 *
 * Layer 8 Ecosystem is licensed under the Apache License, Version 2.0.
 */

package engine

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

// newID returns a 24-hex-char random identifier with the given prefix.
// Matches Stripe-style IDs like vs_<24 hex>.
func newID(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

// newSecret returns a Stripe-style client secret: <id>_secret_<16 hex>.
func newSecret(id string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s_secret_%s", id, hex.EncodeToString(b[:]))
}

// newEventID returns an evt_* id, matching Stripe event identifiers.
func newEventID() string {
	return newID("evt_")
}

// newJobID returns a verifysim-prefixed VerifiedFast job id.
func newJobID() string {
	return newID("job_")
}
