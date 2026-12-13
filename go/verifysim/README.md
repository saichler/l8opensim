# verifysim — Stripe Identity + VerifiedFast simulator for Layer 8

`verifysim` is a provider-compatible HTTP simulator for **Stripe Identity**
and **VerifiedFast**. It exists so Layer 8 applications (first user:
L8Legal) can run their identity + attorney-license workflows end to end
in KIND without commercial credentials, real identity documents, or any
live external calls.

> **Simulator contract.** Every key in this package is a test-only
> isolation safeguard, not a real credential. verifysim implements no
> AAA, never accepts a real government ID or selfie, and must never be
> enabled in production configuration. The `/__sim/*` control plane is
> gated by `ControlKey` and confined by `WebhookAllowedHosts`.

## 1. Run it

Needs Go 1.26+.

```bash
cd go/verifysim
go build -o verifysim ./cmd/verifysim
./verifysim serve                                   # listens on :8080
curl http://localhost:8080/healthz                  # {"status":"ok"}
```

Container:

```bash
./build.sh                                          # builds verifysim:latest (non-root alpine)
docker run -p 18080:8080 verifysim:latest \
  serve -listen :8080 -public-base-url http://localhost:18080
```

KIND / Kubernetes (`k8s/verifysim.yaml`):

```bash
kind load docker-image verifysim:latest             # requires KIND + kubectl
kubectl apply -f k8s/verifysim.yaml
kubectl -n verifysim wait --for=condition=available deploy/verifysim
```

Running against real KIND requires KIND + kubectl in PATH — see
*Section 7, known limitations* below.

## 2. Configure the L8Legal adapters

verifysim mimics both providers' documented contracts. Point the real
L8Legal Stripe and VerifiedFast adapters at it:

```dotenv
STRIPE_BASE_URL=http://verifysim.verifysim.svc.cluster.local:8080
STRIPE_SECRET_KEY=sk_test_sim
STRIPE_WEBHOOK_SECRET=whsec_sim
VERIFIEDFAST_BASE_URL=http://verifysim.verifysim.svc.cluster.local:8080
VERIFIEDFAST_API_KEY=rk_sim
PUBLIC_BASE_URL=http://localhost:18080     # browser-reachable address of the hosted page
```

Playwright must use a `PUBLIC_BASE_URL` that its browser can reach
(usually an ingress or `kind` port-forward); the backend uses the
in-cluster service name.

## 3. Provider contract matrix

| Operation                                         | Method / path                                      | Verifysim | Notes                                             |
|---                                                |---                                                 |---       |---                                                |
| Create verification session                       | `POST /v1/identity/verification_sessions`          | ✅       | form-encoded, Idempotency-Key, metadata[sim_scenario] |
| Retrieve verification session                     | `GET /v1/identity/verification_sessions/{id}`      | ✅       |                                                   |
| Cancel verification session                       | `POST /v1/identity/verification_sessions/{id}/cancel` | ✅    | 400 on already-verified                           |
| List verification sessions                        | `GET /v1/identity/verification_sessions`           | ✅       | `limit` query param                               |
| Hosted verification page (simulated)              | `GET/POST /sim/hosted/{id}`                        | ✅       | labeled "SIMULATED", never accepts real documents |
| Webhook delivery                                  | async                                              | ✅       | HMAC-SHA256 `t=…,v1=…` per Stripe docs            |
| Expand `last_error`, `verified_outputs`           | included on retrieve                               | ✅       |                                                   |
| Report retrieval (`/v1/identity/verification_reports/{id}`) | —                                        | ⛔ **deferred** | Not used by the current adapter path. Add when needed. |
| Create attorney verify                            | `GET /v1/verify`                                   | ✅       | `type=attorney`, by license_id or name            |
| Poll job                                          | `GET /v1/verify/status/{jobId}`                    | ✅       | 202 while pending, 200 on completion              |
| Force refresh                                     | `GET /v1/verify?force=1`                           | ✅       | bypasses cache                                    |
| Disciplinary feed (push)                          | —                                                  | ⛔ **documented upstream as unsupported** | Change-of-status is driven via `/__sim/license` + manual re-poll in L8Legal. |

## 4. Scenarios

Scenarios drive session outcomes. Set `metadata[sim_scenario]` on
session create or call `/__sim/event` with `outcome=<scenario>`:

| Scenario                   | Terminal status       | Error code                     | Webhook emitted                                   |
|---                         |---                    |---                             |---                                                |
| `success`                  | `verified`            | —                              | `identity.verification_session.verified`          |
| `document_unverified_other`| `requires_input`      | `document_unverified_other`    | `identity.verification_session.requires_input`    |
| `selfie_unverified_other`  | `requires_input`      | `selfie_unverified_other`      | `identity.verification_session.requires_input`    |
| `consent_declined`         | `requires_input`      | `consent_declined`             | `identity.verification_session.requires_input`    |
| `abandoned`                | `canceled`            | `abandoned`                    | `identity.verification_session.canceled`          |
| `cancel` (control)         | `canceled`            | —                              | `identity.verification_session.canceled`          |

Attorney fixtures loaded on startup / after `/__sim/reset`:

| Jurisdiction | License | Name            | Status     |
|---          |---      |---              |---         |
| TX          | SIM001  | Avery Simone    | Active     |
| TX          | SIM002  | Blake Synthe    | Suspended  |
| TX          | SIM003  | Casey Mockler   | Inactive   |
| TX          | SIM004  | Devon Faux      | Disbarred  |
| CA          | SIM001  | Avery Simone    | Active     |

## 5. Test-control plane

All endpoints require `X-Sim-Control: <ControlKey>` (or `Authorization:
Bearer <ControlKey>`). Never publish to the public internet.

| Method / path       | Purpose                                                              |
|---                  |---                                                                   |
| `GET  /healthz`     | Readiness                                                            |
| `POST /__sim/reset` | Clear all sessions, jobs, cache, destinations, faults; reload fixtures |
| `POST /__sim/state` | Inspect sessions, attorneys, destinations, faults, stats             |
| `POST /__sim/fault` | Install `{name,scope,path,rate,count,latency_ms}`; or `{clear:true}` |
| `POST /__sim/license` | Mutate a fixture: `{license_id, jurisdiction, status, note}` or upsert |
| `POST /__sim/webhook` | Register `{name,url,secret,events,max_attempts,base_backoff_ms}` (or `{remove:true}`) |
| `POST /__sim/event` | Trigger `{session_id, outcome}` or `{session_id, event_type}`        |
| `POST /__sim/clock` | `{advance_ms}` on a FakeClock engine. Expires idle sessions.         |
| `GET  /metrics`     | Prometheus counters                                                  |

Fault names: `http_401`, `http_400`, `http_429`, `http_500`, `http_503`,
`timeout`, `drop_connection`, `malformed_body`, `latency`,
`webhook_drop`, `webhook_replay`, `webhook_order`, `bad_signature`.

## 6. Reuse map (how verifysim mirrors llmsim)

| Concern              | llmsim                                                 | verifysim                                              |
|---                   |---                                                     |---                                                     |
| CLI entry            | `cmd/llmsim/main.go` (`serve` subcommand, flag-driven) | `cmd/verifysim/main.go` (`serve` subcommand)           |
| HTTP routing         | `engine/server.go` (`http.NewServeMux`)                | `engine/server.go` (same pattern, `wrap` + `wrapControl`) |
| Fault injection      | `engine/faults.go` (single-draw per request)           | `engine/faults.go` (named rules + webhookBehavior separate) |
| Stats + Prometheus   | `engine/stats.go` (lock-free counters)                 | `engine/stats.go` (same pattern, verifysim-specific metrics) |
| TLS auto             | `engine/tlsauto.go`                                    | Omitted — Stripe/VerifiedFast configs supply HTTP URLs in-cluster. Add if HTTPS parity is needed. |
| Tests                | `go/tests/TestLLMSim_test.go` + helpers                | `go/tests/TestVerifySim*_test.go` + `VerifySimHelpers.go` |
| Image                | `docker/Dockerfile` (alpine + static binary)           | `docker/Dockerfile` (same, non-root user)              |
| Repo layout          | `go/llmsim/{cmd,engine,docker,…}`                      | `go/verifysim/{cmd,engine,docker,k8s}`                 |

## 7. Known limitations (as delivered)

Below is the honest delta from the plan's acceptance criteria.

- **No L8Legal integration in this run.** No L8Legal repository exists
  under `~/proj/src/github.com/saichler/`. Phase 6 (adapter wiring) and
  Phase 7 (Playwright E2E) are blocked on that repository being present
  locally. The adapter-side work is scoped and documented above; it is
  purely configuration + base URL change once L8Legal is available.
- **No KIND rollout verification in this run.** KIND and kubectl are
  not installed on the host. The container image builds and runs under
  plain Docker (smoke-tested with `POST /v1/identity/verification_sessions`
  returning a valid session). The manifest in `k8s/verifysim.yaml` is
  ready to `kind load docker-image verifysim:latest` + `kubectl apply`.
- **Stripe Identity Reports endpoint deferred.** `/v1/identity/verification_reports/{id}`
  is not implemented. The current L8Legal adapter reads
  `verified_outputs` off the retrieved session; add Reports when a
  consumer requires it.
- **VerifiedFast contract is prototype-shaped.** Field names and the
  `force=1` refresh parameter match the plan. The real VerifiedFast
  schema should be re-verified against their current docs before
  claiming compatibility. verifysim is intentionally liberal about
  field names via `/__sim/license` upsert.
- **No real-provider compatibility claim.** verifysim is a test
  fixture. Real-provider acceptance is a separate L8Legal release gate
  that requires commercial credentials and sandbox or production
  endpoints.

## 8. Requirements-to-test traceability

Fifteen HTTP contract tests cover the implemented scope; all pass with
`go test -race -count=1 ./tests/...`.

| Req from plan §4–§6                                     | Covered by                                               |
|---                                                     |---                                                        |
| Create verification session, form encoding             | `TestStripe_CreateAndRetrieve`                            |
| Retrieve session, `client_secret`, hosted `url`        | `TestStripe_CreateAndRetrieve`                            |
| Authentication error envelope                          | `TestStripe_AuthRequired`                                 |
| Idempotency replay + conflict                          | `TestStripe_Idempotency`                                  |
| Signed webhook delivery (HMAC-SHA256)                  | `TestStripe_WebhookDelivered`                             |
| Final verified state after outcome                     | `TestStripe_WebhookDelivered`                             |
| Cancel session + 404 on unknown id                     | `TestStripe_CancelAndNotFound`                            |
| Simulated hosted page, clear labeling                  | `TestStripe_HostedPage`                                   |
| Fault injection: 401 on next call                      | `TestStripe_FaultInjection_401`                           |
| Webhook delivery drop fault                            | `TestStripe_WebhookDrop`                                  |
| Idle session timeout via FakeClock                     | `TestStripe_ClockExpiresIdleSessions`                     |
| VerifiedFast async job + status poll                   | `TestVerifiedFast_ActiveMatch`                            |
| License status variant: suspended                      | `TestVerifiedFast_Suspended`                              |
| Unknown bar no-match                                   | `TestVerifiedFast_UnknownBar`                             |
| Cache replay                                           | `TestVerifiedFast_Cache`                                  |
| Force refresh (`force=1`)                              | `TestVerifiedFast_ForceRefresh`                           |
| Ambiguous multi-jurisdiction match                     | `TestVerifiedFast_MultipleJurisdictions`                  |
| Post-approval status change via control plane          | `TestVerifiedFast_ControlLicenseUpdate`                   |
| VerifiedFast auth error envelope                       | `TestVerifiedFast_Auth`                                   |
| Required-parameter validation                          | `TestVerifiedFast_MissingRequired`                        |
| `/__sim/reset` restores fixtures                       | `TestControl_Reset`                                       |
| Control plane requires key                             | `TestControl_Unauthorized`                                |
| Webhook destination allowlist                          | `TestControl_WebhookAllowlist`                            |
| Playwright desktop + mobile golden paths               | **Blocked on L8Legal**                                    |
| Real-provider acceptance                               | **Out of scope** (L8Legal release gate)                   |

## 9. RCA log (this run)

| Failure                                          | Root cause                                                                                     | Fix                                                                  | Retest          |
|---                                               |---                                                                                             |---                                                                   |---              |
| `TestStripe_WebhookDelivered`: invalid signature | Fake clock timestamp outside the 5-minute real-clock tolerance used in the test listener      | `VerifyStripeSignature(..., tolerance=0, ...)` in the test (window off) | PASS            |
| `TestStripe_WebhookDrop`: webhook not suppressed | `pick()` on the non-webhook request path was decrementing the `count` of webhook-only faults, so `webhookBehavior()` later saw `remaining=0` | Added `isWebhookFault()` guard in `pick()` so webhook-only rules are only consumed by `webhookBehavior()` | PASS            |

No skipped tests, no retries, no weakened assertions.
