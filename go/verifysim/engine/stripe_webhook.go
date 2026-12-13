/*
 * © 2026 Sharon Aicler (saichler@gmail.com)
 *
 * Layer 8 Ecosystem is licensed under the Apache License, Version 2.0.
 */

package engine

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// webhookDestination is a registered /__sim/webhook target.
type webhookDestination struct {
	Name          string            `json:"name"`
	URL           string            `json:"url"`
	Secret        string            `json:"secret,omitempty"` // overrides Options.StripeWebhookSecret
	Events        []string          `json:"events,omitempty"` // allowlist, empty = all
	History       []webhookDelivery `json:"history,omitempty"`
	MaxAttempts   int               `json:"max_attempts,omitempty"`
	BaseBackoff   time.Duration     `json:"base_backoff,omitempty"`
}

// webhookDelivery is one attempt record kept for assertions.
type webhookDelivery struct {
	EventID    string    `json:"event_id"`
	Type       string    `json:"type"`
	Status     int       `json:"status"`
	Attempt    int       `json:"attempt"`
	AttemptedAt time.Time `json:"attempted_at"`
	Error      string    `json:"error,omitempty"`
}

// stripeEvent mirrors Stripe's documented event envelope.
type stripeEvent struct {
	ID       string          `json:"id"`
	Object   string          `json:"object"`
	Type     string          `json:"type"`
	Created  int64           `json:"created"`
	Livemode bool            `json:"livemode"`
	Data     json.RawMessage `json:"data"`
	Request  *stripeEventReq `json:"request,omitempty"`
}

type stripeEventReq struct {
	ID             string `json:"id"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

// webhookDeliverer signs and posts Stripe-style events to registered
// destinations. Deliveries run in goroutines so the originating API call
// is not blocked, matching Stripe's actual webhook behavior.
type webhookDeliverer struct {
	engine *Engine
	client *http.Client
	mu     sync.Mutex
	queued map[string][]stripeEvent // destName -> pending events (for out-of-order fault)
}

func newWebhookDeliverer(e *Engine) *webhookDeliverer {
	return &webhookDeliverer{
		engine: e,
		client: &http.Client{Timeout: 10 * time.Second,
			Transport: safeTransport(e.opt.WebhookAllowedHosts)},
		queued: map[string][]stripeEvent{},
	}
}

// emit queues an event for every matching destination and starts delivery.
func (d *webhookDeliverer) emit(sess *stripeSession, eventType string) {
	data, _ := json.Marshal(map[string]interface{}{"object": sess})
	evt := stripeEvent{
		ID:      newEventID(),
		Object:  "event",
		Type:    eventType,
		Created: d.engine.opt.Clock.Now().Unix(),
		Data:    data,
	}
	d.engine.stats.byEvent.inc(eventType)

	drop, replay, outOfOrder, badSig := d.engine.faults.webhookBehavior()
	if drop {
		d.engine.stats.webhooksKO.Add(1)
		return
	}

	for _, dest := range d.destinations(eventType) {
		dest := dest // capture
		if outOfOrder {
			d.mu.Lock()
			d.queued[dest.Name] = append(d.queued[dest.Name], evt)
			batch := d.queued[dest.Name]
			if len(batch) >= 2 {
				delete(d.queued, dest.Name)
				d.mu.Unlock()
				for i := len(batch) - 1; i >= 0; i-- {
					d.engine.wg.Add(1)
					go d.deliver(dest, batch[i], badSig)
				}
				continue
			}
			d.mu.Unlock()
			continue
		}
		d.engine.wg.Add(1)
		go d.deliver(dest, evt, badSig)
		if replay {
			d.engine.wg.Add(1)
			go d.deliver(dest, evt, badSig)
		}
	}
}

func (d *webhookDeliverer) destinations(eventType string) []*webhookDestination {
	d.engine.destMu.RLock()
	defer d.engine.destMu.RUnlock()
	var out []*webhookDestination
	for _, dest := range d.engine.dests {
		if len(dest.Events) > 0 && !contains(dest.Events, eventType) {
			continue
		}
		out = append(out, dest)
	}
	return out
}

func (d *webhookDeliverer) deliver(dest *webhookDestination, evt stripeEvent, badSig bool) {
	defer d.engine.wg.Done()
	body, err := json.Marshal(evt)
	if err != nil {
		d.engine.stats.webhooksKO.Add(1)
		return
	}
	secret := dest.Secret
	if secret == "" {
		secret = d.engine.opt.StripeWebhookSecret
	}
	maxAttempts := dest.MaxAttempts
	if maxAttempts == 0 {
		maxAttempts = d.engine.opt.WebhookMaxAttempts
	}
	backoff := dest.BaseBackoff
	if backoff == 0 {
		backoff = d.engine.opt.WebhookBaseBackoff
	}
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		ts := d.engine.opt.Clock.Now().Unix()
		sig := signStripePayload(secret, ts, body)
		if badSig {
			sig = "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
		}
		header := fmt.Sprintf("t=%d,v1=%s", ts, sig)
		status, errStr := d.postOnce(dest.URL, body, header)
		d.record(dest, evt, attempt, status, errStr)
		if status >= 200 && status < 300 {
			d.engine.stats.webhooksOK.Add(1)
			return
		}
		if attempt < maxAttempts {
			time.Sleep(backoff)
			backoff *= 2
		}
	}
	d.engine.stats.webhooksKO.Add(1)
}

func (d *webhookDeliverer) postOnce(target string, body []byte, sig string) (int, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return 0, err.Error()
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Stripe-Signature", sig)
	req.Header.Set("User-Agent", "verifysim/1.0")
	resp, err := d.client.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode, ""
}

func (d *webhookDeliverer) record(dest *webhookDestination, evt stripeEvent, attempt, status int, errStr string) {
	d.engine.destMu.Lock()
	dest.History = append(dest.History, webhookDelivery{
		EventID: evt.ID, Type: evt.Type, Status: status,
		Attempt: attempt, AttemptedAt: d.engine.opt.Clock.Now(), Error: errStr,
	})
	d.engine.destMu.Unlock()
}

// signStripePayload returns the hex-encoded HMAC-SHA256 of "{ts}.{body}".
// Matches https://docs.stripe.com/webhooks/signature.
func signStripePayload(secret string, ts int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%d.", ts)
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyStripeSignature is a helper the test harness can import to check
// that an incoming callback signature is valid.
func VerifyStripeSignature(secret, header string, body []byte, tolerance time.Duration, now time.Time) bool {
	var ts int64
	var sig string
	for _, part := range strings.Split(header, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		switch kv[0] {
		case "t":
			fmt.Sscanf(kv[1], "%d", &ts)
		case "v1":
			sig = kv[1]
		}
	}
	if ts == 0 || sig == "" {
		return false
	}
	if tolerance > 0 {
		delta := now.Sub(time.Unix(ts, 0))
		if delta < 0 {
			delta = -delta
		}
		if delta > tolerance {
			return false
		}
	}
	expected := signStripePayload(secret, ts, body)
	return hmac.Equal([]byte(expected), []byte(sig))
}

// safeTransport is an HTTP transport that only dials hosts in the allowlist
// plus loopback. Prevents the simulator from calling arbitrary URLs when
// a test accidentally registers one.
func safeTransport(allowed []string) http.RoundTripper {
	allow := map[string]bool{"localhost": true, "127.0.0.1": true, "::1": true}
	for _, h := range allowed {
		h = strings.TrimSpace(h)
		if h != "" {
			allow[h] = true
		}
	}
	base := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, _, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if !allow[host] {
				return nil, fmt.Errorf("verifysim: webhook target %q not in allowlist", host)
			}
			var d net.Dialer
			return d.DialContext(ctx, network, addr)
		},
		ResponseHeaderTimeout: 10 * time.Second,
		DisableKeepAlives:     true,
	}
	return base
}

// allowedURL checks a URL against the webhook allowlist and rejects
// private-metadata endpoints (169.254.169.254), file:// and other schemes.
func allowedURL(raw string, allowed []string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "169.254.169.254" {
		return fmt.Errorf("metadata address blocked")
	}
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return nil
	}
	for _, h := range allowed {
		if strings.TrimSpace(h) == host {
			return nil
		}
	}
	return fmt.Errorf("host %q not in allowlist", host)
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}
