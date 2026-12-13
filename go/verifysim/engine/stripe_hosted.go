/*
 * © 2026 Sharon Aicler (saichler@gmail.com)
 *
 * Layer 8 Ecosystem is licensed under the Apache License, Version 2.0.
 */

package engine

import (
	"fmt"
	"net/http"
	"strings"
)

// serveHostedPage renders a minimal synthetic verification form at
//   GET  /sim/hosted/{id}
//   POST /sim/hosted/{id}
// The page shows a clear "SIMULATED" banner, never accepts a real
// document, and transitions the session on submission. It implements the
// test harness's hosted flow; a real Stripe.js UI is intentionally not
// reproduced.
func (e *Engine) serveHostedPage(w http.ResponseWriter, r *http.Request) {
	tail, _ := matchPrefix(r.URL.Path, "/sim/hosted/")
	id := strings.SplitN(tail, "/", 2)[0]
	sess, ok := e.sessions.get(id)
	if !ok {
		writeHTML(w, http.StatusNotFound, "<h1>Unknown verification session</h1>")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeHTML(w, http.StatusOK, hostedForm(sess))
	case http.MethodPost:
		_ = r.ParseForm()
		outcome := r.FormValue("outcome")
		if outcome == "" {
			outcome = sess.Scenario
		}
		// submit -> processing. Then move to the terminal state the
		// scenario dictates, and emit the corresponding webhook.
		e.sessions.advance(id, "submit")
		e.hooks.emit(sess, "identity.verification_session.processing")
		switch outcome {
		case ScenarioSuccess:
			_, _ = e.sessions.advance(id, ScenarioSuccess)
			e.hooks.emit(sess, "identity.verification_session.verified")
		case ScenarioDocInvalid, ScenarioSelfieMismatch, ScenarioNameMismatch:
			_, _ = e.sessions.advance(id, outcome)
			e.hooks.emit(sess, "identity.verification_session.requires_input")
		case ScenarioAbandoned:
			_, _ = e.sessions.advance(id, ScenarioAbandoned)
			e.hooks.emit(sess, "identity.verification_session.canceled")
		default:
			_, _ = e.sessions.advance(id, ScenarioSuccess)
			e.hooks.emit(sess, "identity.verification_session.verified")
		}
		ret := sess.Metadata["sim_return_url"]
		if ret == "" {
			writeHTML(w, http.StatusOK, hostedDone(sess, outcome))
			return
		}
		http.Redirect(w, r, ret, http.StatusSeeOther)
	default:
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// hostedForm returns the hosted verification page HTML.
func hostedForm(sess *stripeSession) string {
	scenarioOpts := []string{
		ScenarioSuccess, ScenarioDocInvalid, ScenarioSelfieMismatch,
		ScenarioNameMismatch, ScenarioAbandoned,
	}
	var opts strings.Builder
	for _, s := range scenarioOpts {
		sel := ""
		if s == sess.Scenario {
			sel = " selected"
		}
		fmt.Fprintf(&opts, `<option value="%s"%s>%s</option>`, s, sel, s)
	}
	return fmt.Sprintf(hostedTemplate, sess.ID, sess.Status, opts.String(), hostedCSS)
}

func hostedDone(sess *stripeSession, outcome string) string {
	return fmt.Sprintf(`<!doctype html>
<html><head><meta charset="utf-8"><title>Simulated verification complete</title>
<style>%s</style></head><body>
<div class="banner">SIMULATED IDENTITY VERIFICATION — NOT A REAL STRIPE PAGE</div>
<h1>Submission recorded</h1>
<p>Session: <code>%s</code></p>
<p>Outcome: <code>%s</code></p>
<p>Status now: <code>%s</code></p>
<p>Your test may close this window.</p>
</body></html>`, hostedCSS, sess.ID, outcome, sess.Status)
}

const hostedCSS = `
body{font-family:system-ui,sans-serif;max-width:640px;margin:2em auto;padding:0 1em;color:#111}
.banner{background:#ffe08a;color:#5a3d00;padding:.75em 1em;border-radius:4px;font-weight:600;margin-bottom:1em;letter-spacing:.05em}
form{display:grid;gap:.75em}
label{display:grid;gap:.25em}
input,select,button{font:inherit;padding:.5em;border:1px solid #bbb;border-radius:4px}
button{background:#0a56c2;color:#fff;border-color:#0a56c2;cursor:pointer}
button:hover{background:#0847a0}
code{background:#f4f4f6;padding:.1em .3em;border-radius:3px}
.small{color:#555;font-size:.9em}
`

const hostedTemplate = `<!doctype html>
<html><head><meta charset="utf-8"><title>Simulated identity verification</title>
<meta name="viewport" content="width=device-width,initial-scale=1">
<style>%[4]s</style></head><body>
<div class="banner">SIMULATED IDENTITY VERIFICATION — NOT A REAL STRIPE PAGE</div>
<h1>Verify your identity (test)</h1>
<p>Session: <code>%[1]s</code></p>
<p>Status: <code>%[2]s</code></p>
<p class="small">This page is a test fixture. Do not upload a real ID. Any text you type is accepted and discarded.</p>
<form method="POST" action="">
  <label>Legal name (fictional) <input name="sim_name" placeholder="Taylor Simulated"></label>
  <label>Outcome
    <select name="outcome" aria-label="Verification outcome">%[3]s</select>
  </label>
  <button type="submit">Submit (simulated)</button>
</form>
</body></html>`

