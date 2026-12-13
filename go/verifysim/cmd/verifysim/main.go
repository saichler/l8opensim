/*
 * © 2026 Sharon Aicler (saichler@gmail.com)
 *
 * Layer 8 Ecosystem is licensed under the Apache License, Version 2.0.
 */

// Command verifysim is the identity and attorney-license verification
// simulator. It serves Stripe Identity and VerifiedFast provider-compatible
// HTTP endpoints plus a /__sim/* test control plane. It is test-only; it
// never accepts real identity documents, implements no AAA and must not be
// enabled in production configuration.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/saichler/l8opensim/go/verifysim/engine"
)

const usage = `usage: verifysim serve [flags]

serve starts the Stripe Identity + VerifiedFast simulator on the given
address. Secrets passed via flags are test-only isolation safeguards, not
real credentials.`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "serve":
		if err := serve(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
	case "-h", "--help", "help":
		fmt.Println(usage)
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("listen", ":8080", "listen address")
	stripeKey := fs.String("stripe-key", "sk_test_sim", "simulated Stripe secret key (test-only)")
	stripeHook := fs.String("stripe-webhook-secret", "whsec_sim", "Stripe webhook signing secret (test-only)")
	verifiedKey := fs.String("verifiedfast-key", "rk_sim", "VerifiedFast API key (test-only)")
	controlKey := fs.String("control-key", "ctl_sim", "key required on /__sim/* (test-only)")
	publicURL := fs.String("public-base-url", "http://localhost:18080", "URL for hosted verification links")
	allowHosts := fs.String("webhook-allow", "", "comma-separated hosts allowed as webhook targets (loopback is always allowed)")
	verifyTTL := fs.Duration("verify-ttl", 24*time.Hour, "VerifiedFast cache TTL")
	sessionExpiry := fs.Duration("session-expiry", 24*time.Hour, "idle Stripe session timeout")
	fakeClock := fs.Bool("fake-clock", false, "start with a FakeClock (advance via /__sim/clock)")
	_ = fs.Parse(args)

	var clock engine.Clock
	if *fakeClock {
		clock = engine.NewFakeClock(time.Now())
	}
	opt := engine.Options{
		StripeSecretKey:     *stripeKey,
		StripeWebhookSecret: *stripeHook,
		VerifiedFastKey:     *verifiedKey,
		ControlKey:          *controlKey,
		PublicBaseURL:       *publicURL,
		WebhookAllowedHosts: splitCSV(*allowHosts),
		VerifyDefaultTTL:    *verifyTTL,
		SessionExpiry:       *sessionExpiry,
		Clock:               clock,
	}
	e := engine.New(opt)
	defer e.Close()

	srv := &http.Server{
		Addr:              *addr,
		Handler:           e.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       5 * time.Minute,
	}
	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
		<-sig
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	log.Printf("verifysim serving on %s (public base URL %s, fake clock %v)", *addr, *publicURL, *fakeClock)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	return nil
}

func splitCSV(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := parts[:0]
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
