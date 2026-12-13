# L8OpenSim — External Verification Services Simulator
## Claude Code implementation plan | v1.0

## 1. Mission and scope
Integrate a reusable `verifysim` component into L8OpenSim to simulate Stripe Identity and VerifiedFast attorney license verification for L8Legal. The simulator must run locally and in KIND, without commercial credentials, actual identity documents, or live external calls. It must be usable by future Layer 8 applications, not tied to L8Legal internals. No AAA development. Existing framework security contracts must not be bypassed. Simulator control credentials are test-only isolation safeguards, not a new AAA system.

This is an execution specification: inspect, plan, implement, test, remediate and continue until completion or a genuine blocker. Do not stop after generating a plan. The supplied prototype `L8OpenSim_verifysim.zip` is a starting point, not an approved production-quality implementation.

## 2. Authoritative references
- `../../saichler/l8book/ai/layer-8-guide-lines.md`
- `../../saichler/l8book/ai/layer-8-arch.md`
- `../../saichler/l8secure` — reference only; no AAA implementation.
- `../../saichler/probler` — canonical observation, collection and deployment patterns.
- `../../saichler/l8erp` — canonical ERP/data systems, UI and Playwright patterns.
- `../../saichler/l8opensim` — target repository; inspect existing `llmsim` and shared simulator infrastructure.
- L8Legal checkout — locate actual path and inspect adapters, requirements and E2E setup when available.
- https://github.com/saichler/l8opensim
- https://docs.stripe.com/identity
- https://docs.stripe.com/api/identity/verification_sessions
- https://docs.stripe.com/webhooks/signature
- https://verified.fast/docs

Read all applicable upstream rules and record exact commit IDs. Discover additional applicable rule files rather than assuming paths. Resolve contradictory instructions against current canonical implementations and document the choice. The current plan is based on previously reviewed public documentation and the supplied prototype README; exact local source interfaces and live provider contracts must be checked by Claude. Do not invent API schemas or claim full compatibility without evidence.

## 3. Architecture and reuse gates
1. Inspect `llmsim` layout, command entry points, HTTP handling, fault injection, configuration, test conventions, build scripts, image registry and deployment scripts. Produce a reuse matrix with exact file paths, interfaces, reuse decisions and gaps.
2. Follow Layer 8 file length/refactoring limits, naming and dependency rules. Use current authoritative guidelines if they differ from prior summaries. Where Layer 8 service or protobuf models are needed, classify Prime Objects versus children, generate bindings and register types using canonical tooling. Do not add business services or persistence merely to simulate an external HTTP protocol.
3. Keep `verifysim` independent of network-device/TUN simulation; no root privileges. Match existing repository organization, Go version and dependency management. Reuse helpers rather than copying code; justify any new dependency.
4. Separate HTTP provider handlers, synthetic fixtures, state machine, fault scheduler, webhook delivery and test-control plane. External response schemas must match documented provider contracts, not internal Layer 8 protobuf schemas.
5. L8Legal must use the same real provider adapters for simulated and real endpoints. Only base URLs, credentials and environment settings differ. Test harness controls must never appear in production business logic. A simulated hosted identity page may substitute for the external browser flow; document differences from actual Stripe.js/hosted UI behavior.
6. Keep synthetic state deterministic, concurrency-safe and isolated by test worker or namespace. No reliance on real names, IDs or biometric data. Provide reset and seed operations; use injectable clocks where feasible. Define restart semantics explicitly.
7. No changes to upstream repositories other than the target L8OpenSim and authorized L8Legal integration. No real credentials or secret material in source, logs, fixtures or commits.

Architecture: Playwright -> real L8Legal browser UI -> real L8Legal services/adapters -> HTTP verifysim in KIND -> normalized evidence in L8Legal. Stripe-style signed callbacks return from verifysim to the real L8Legal webhook handler. Playwright test controls configure only the external simulator. Real Layer 8 persistence, events, notifications and validation remain in the test path.

## 4. Provider contract implementation
### 4.1 Stripe Identity
Verify actual API version and Go SDK behavior before implementing. Cover the subset used by L8Legal and maintain an explicit supported/unsupported endpoint matrix.
- Create `POST /v1/identity/verification_sessions` with form encoding, documented authentication, metadata, options, client reference, idempotency and response fields as used by the adapter.
- Retrieve `GET /v1/identity/verification_sessions/{id}`; implement cancel and report retrieval/expansion where the actual adapter requires them, using documented paths and semantics.
- Simulated hosted verification URL accessible from browser and distinct from in-cluster backend URL. Never accept real government ID or selfie uploads. Display clear simulation labeling.
- Model documented statuses, transition constraints, last error, verified outputs, cancellation, incomplete sessions and expiration behavior. Do not invent a provider status to represent local workflow expiration.
- Emit documented event types and payload shape, with HMAC-SHA256 signing over timestamp + '.' + raw payload, valid/invalid signatures, replay, duplicate and out-of-order delivery, configurable delays and retry behavior. Preserve event IDs across retries; capture delivery attempts and results.
- Test authentication errors, invalid input, unsupported operation, idempotency replay/conflict and rate limiting using provider-compatible error envelopes.

### 4.2 VerifiedFast
Validate the current documentation, attorney-specific response fields, authentication, error envelopes, cache semantics and supported query parameters. Prototype operations are candidates pending contract verification:
- `GET /v1/verify` with attorney type, name, state, bar number and documented refresh parameter (prototype uses `force=1`).
- `GET /v1/verify/status/{jobId}` with asynchronous job handling, HTTP 202/200 behavior according to documented endpoint semantics.
- Cached result path, pending job, completed job, failed job, unknown job and forced refresh. Configurable TTL and deterministic clock controls. Distinguish source timestamp from retrieval timestamp.
- Synthetic attorney records with jurisdiction, license identifier, status, admission date, professional contacts and public disciplinary details where documented. Support name-only lookup, ambiguous matches, unknown records, multiple jurisdictions and status changes. Model non-match and uncertainty without fabricating undocumented provider fields.
- Implement only documented provider-facing APIs. If disciplinary history, webhook, or real-time change feed is unsupported, simulate polling/manual fallback through L8Legal rather than inventing a production API.

### 4.3 Manual verification fallback
State Bar of Texas is an authoritative manual lookup reference, not an assumed API. Provide synthetic registry evidence/fixtures for L8Legal administrator review. Do not scrape or impersonate the official directory. Manual identity/credential evidence remains clearly marked synthetic.

## 5. Synthetic data and scenario matrix
Use stable fictional fixtures (prototype names below), configurable via seed data. Never use real bar numbers intentionally.

| Fixture | Jurisdiction | Status |
|---|---|---|
| Synthetic Lawyer 1 / SIM001 | TX | Active |
| Synthetic Lawyer 2 / SIM002 | TX | Suspended |
| Synthetic Lawyer 3 / SIM003 | TX | Inactive |
| Synthetic Lawyer 4 / SIM004 | TX | Disbarred |
| Synthetic Lawyer 1 / SIM001 | CA | Active |

Required scenarios (each needs a test ID):
- ID success, invalid/expired document where supported, selfie mismatch, abandoned session, cancellation, delayed processing, name mismatch.
- Eligible/ineligible license, invalid bar number, wrong jurisdiction, ambiguous name, conflicting evidence, no result, disciplinary record, stale cache, fresh refresh, suspension after approval, restoration, multiple licenses with different statuses.
- Authentication failure, validation error, 429 with applicable retry guidance, 503, timeout, latency, dropped connection, malformed response, failed asynchronous job, recovery.
- Valid, invalid, stale, replayed, duplicate and out-of-order callbacks; delivery failure and retry; callback after cancellation; concurrent operations and duplicate submission.
- Service restart during verification, cache expiry, simulator reset, worker isolation and no cross-test leakage.

## 6. Test control plane
Keep test controls explicitly outside provider API namespaces. Reuse llmsim conventions where available. Prototype endpoints to retain or migrate with compatibility documentation:

| Method/path | Purpose |
|---|---|
| GET /healthz | Readiness/health |
| POST /__sim/reset | Reset scoped state and fixtures |
| POST /__sim/fault | Configure scoped fault, count/duration and latency |
| POST /__sim/license | Change synthetic license status/evidence |
| POST /__sim/webhook | Configure allowlisted test callback destination |
| POST /__sim/event | Trigger identity outcome or event delivery |

Add controls for clock advancement, seeding, delivery history and deterministic replay as needed. Require test-only control credentials; isolate controls by namespace/worker and network policy. Restrict webhook destinations to explicitly configured test hosts and ports, validate redirects, use bounded request timeouts and prevent access to unrelated internal/metadata endpoints. Never publish the control plane to the internet. Reject actual sensitive input and avoid logging identity payloads, credentials or signatures. Bound request sizes, queues, retries and state growth.

## 7. Configuration and deployment
Prototype defaults (fake credentials only; adapt names to canonical configuration):

```dotenv
STRIPE_BASE_URL=http://verifysim:8080
STRIPE_SECRET_KEY=sk_test_sim
STRIPE_WEBHOOK_SECRET=whsec_sim
VERIFIEDFAST_BASE_URL=http://verifysim:8080
VERIFIEDFAST_API_KEY=rk_sim
PUBLIC_BASE_URL=http://localhost:18080
```

Verify actual SDK base URL configuration and callback path. The browser URL must be reachable by the Playwright browser; backend URL uses Kubernetes service discovery. Separate simulator control key from provider keys. Use canonical configuration/secret injection; never permit simulation mode in production configuration. Block outbound commercial API access during deterministic E2E runs.

Build a standalone non-root container using the repository's canonical Go build and image workflow. Include readiness/liveness probes, resource limits and graceful shutdown. Follow applicable Layer 8 local, bare-metal, GKE and KIND manifest conventions; simulator is test-only and must not be enabled by production manifests. Use the current registry/image patch workflow rather than blindly copying prototype `kind load` instructions. Verify running image IDs and readiness after each patch. Provide isolated local run, KIND deploy, reset, test and cleanup commands in README. Do not patch unrelated clusters or resources.

## 8. Implementation phases and acceptance gates
| Phase | Deliverable | Acceptance |
|---|---|---|
| 0 | Read guidelines, inspect repos and prototype; audit gaps | Exact source references, reuse matrix, provider contract inventory, traceability baseline |
| 1 | Integrate skeleton and shared state/fault engine | Canonical build succeeds, unit/race tests pass, isolated fixtures |
| 2 | Stripe contract and hosted test flow | Session lifecycle, signatures, errors, idempotency and retries tested |
| 3 | VerifiedFast contract and fixtures | Polling, caching, force refresh, statuses and errors tested |
| 4 | Control plane, safety and observability | Isolation, bounded resources, callback allowlist and recovery tested |
| 5 | Container and KIND deployment | Actual image built and running, readiness verified, API contract suite against cluster |
| 6 | L8Legal integration | Same adapters used with simulator endpoints; real backend and persistence exercised |
| 7 | Comprehensive Playwright E2E | All applicable desktop/mobile and cross-module scenarios traced and implemented |
| 8 | Full-suite RCA loop and release evidence | Clean full run, no required skips or retries, documented limitations |

Do not stop between phases for routine approval. If an actual product decision or inaccessible dependency blocks a phase, record it and continue independent work. Do not modify unrelated projects without authorization.

## 9. Mandatory automated testing
Use Go unit/integration tests, `go test -race ./...`, canonical static checks, HTTP contract tests against actual running simulator, and Playwright against real L8Legal in KIND. Reuse canonical test fixtures, page objects, worker-scoped sessions and condition-based waits. Avoid arbitrary sleeps. Test actual external contract adapters, not direct injection into the L8Legal business state. A simulator control request may set the external scenario, but assertions must verify the actual application outcome.

Minimum L8Legal browser workflows (desktop and mobile wherever applicable):
- Registration -> hosted identity -> signed callback -> professional lookup -> contact confirmation/manual review -> decision -> public profile.
- All failure and recovery scenarios in Section 5, including mismatch, suspension, unavailable provider and stale evidence. Verify unavailable is not treated as suspension, and a different eligible jurisdiction is not invalidated.
- Verify unapproved lawyers are not published, invalid license prevents new engagements in the affected jurisdiction, verification history persists, and public APIs omit private evidence.
- Reverification scheduling and status-change events/notifications; restart recovery, repeat submission, and duplicate/out-of-order event handling.
- Confirm no actual commercial requests or real PII are used. Run applicable simulator hosted UI tests, including mobile view and accessibility of form controls.

Create a traceability matrix: requirement ID, provider endpoint or control, scenario, unit/contract test ID, desktop test ID, mobile test ID, result, evidence, justified N/A. Cover every implemented feature and every documented supported contract operation. Do not omit negative cases. If L8Legal is not yet available, complete standalone simulator tests and record the integration and Playwright gate as blocked, not passed. Never claim simulator tests establish production provider compatibility.

## 10. Mandatory execution and RCA loop
Run ALL tests -> RCA every failure -> fix root cause -> rebuild affected images -> patch target KIND cluster -> verify rollout/readiness/image identity -> rerun ALL tests. Repeat until clean.

Investigate test harness, HTTP request/response, browser console, provider state, signed event delivery, actual business service callbacks, persistence, deployment and network configuration. Maintain RCA log with failing test, evidence, root cause, changed files, image digest, retest result. Focused tests may help diagnose but do not satisfy exit criteria. Do not skip, quarantine, weaken assertions, mock internal application services, increase timeouts to hide failures, or use retries to report success. Reset fixtures and isolate sessions after cluster restarts using canonical methods. Final full suite must run against a fresh correctly seeded deployment with retries disabled.

## 11. Completion criteria
- All applicable Layer 8 guidelines audited and gaps resolved, or explicitly documented genuine blockers.
- Supported provider contracts verified against official documentation and tested; limitations clearly listed.
- Simulator source integrated with actual L8OpenSim conventions and all intended functionality tested.
- Unit, race, contract, KIND and applicable complete L8Legal Playwright suites pass; no required tests skipped, no unresolved flaky tests, no failures hidden by retries.
- Complete requirements-to-test matrix and final test evidence, deployment image identity and RCA history.
- Local/KIND instructions reproducible; test-only credentials, synthetic data, callback restrictions and environment guards validated.
- Existing L8OpenSim regression suite passes; no AAA implementation or security bypass.
- Real provider sandbox/production acceptance remains a separate L8Legal release gate requiring commercial credentials. No claim of actual identity or licensing verification by the simulator.

If blocked, record exact command/error, attempts, affected requirements, remaining work, and specific external action needed. Continue all independent work. Do not declare completion unless every applicable gate is satisfied.

## 12. Required deliverables
- Integrated Go source and automated tests, deterministic fixtures and configuration examples.
- Docker/build scripts, applicable deployment manifests and KIND integration scripts.
- README with provider endpoint examples, control API, scenarios, setup, limitations, troubleshooting and L8Legal integration.
- Architecture/reuse analysis, compliance checklist, provider contract matrix, requirements/test traceability, RCA log, final test report and progress record.
- L8Legal adapter configuration and E2E integration changes if authorized and repository available; otherwise explicit handoff/blocker.

## 13. Initial Claude Code instruction
Read this entire plan, the supplied prototype README/source, and every applicable Layer 8 guideline. Inspect the actual local repositories and canonical llmsim, L8ERP and Probler implementations. Record the compliance and contract gaps, then execute the phases end to end. Reuse existing infrastructure and do not implement AAA. Cover all functionality, deploy to KIND, execute all tests, perform RCA, fix, rebuild and patch, then rerun the full suite until clean. Do not stop merely after planning or a partial pass. Stop only on satisfied exit criteria or a genuine blocker; document any blocker and complete independent work. Report actual test results rather than assumptions.
