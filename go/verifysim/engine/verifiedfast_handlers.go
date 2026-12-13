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

// checkVerifiedFastAuth accepts the key on Authorization: Bearer or on
// the x-api-key header (the VerifiedFast adapter supports both).
func (e *Engine) checkVerifiedFastAuth(r *http.Request) bool {
	if e.opt.VerifiedFastKey == "" {
		return true
	}
	if bearerToken(r) == e.opt.VerifiedFastKey {
		return true
	}
	return r.Header.Get("x-api-key") == e.opt.VerifiedFastKey
}

// serveVerifiedFastVerify implements GET /v1/verify. It returns a cached
// result immediately (HTTP 200 with job.status=completed) or kicks off a
// new async job and returns HTTP 202 with job.status=pending.
func (e *Engine) serveVerifiedFastVerify(w http.ResponseWriter, r *http.Request) {
	if !e.checkVerifiedFastAuth(r) {
		writeVerifiedFastAuthError(w)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeVerifiedFastInvalidRequest(w, "Method not allowed.")
		return
	}
	q := r.URL.Query()
	query := verifyQuery{
		Type:         defStr(q.Get("type"), "attorney"),
		FirstName:    q.Get("first_name"),
		LastName:     q.Get("last_name"),
		Jurisdiction: strings.ToUpper(q.Get("jurisdiction")),
		LicenseID:    strings.ToUpper(q.Get("license_id")),
	}
	force := q.Get("force") == "1"

	if query.LastName == "" && query.LicenseID == "" {
		writeVerifiedFastInvalidRequest(w,
			"At least one of last_name or license_id is required.")
		return
	}

	if force {
		e.cache.invalidate(query)
	} else if cached, ok := e.cache.get(query); ok {
		job := &verifyJob{
			ID:          newJobID(),
			Query:       query,
			Status:      JobCompleted,
			CreatedAt:   e.opt.Clock.Now(),
			CompletesAt: e.opt.Clock.Now(),
			Result:      &cached,
		}
		e.stats.jobs.Add(1)
		e.jobs.put(job)
		writeJSON(w, http.StatusOK, verifyJobToWire(job, true))
		return
	}

	// New job. Resolve match set now; completion time is in the future
	// so callers see the async handshake.
	matches := e.resolveMatches(query)
	result := buildResult(e.opt.Clock, matches)
	job := &verifyJob{
		ID:           newJobID(),
		Query:        query,
		Status:       JobPending,
		CreatedAt:    e.opt.Clock.Now(),
		CompletesAt:  e.opt.Clock.Now().Add(e.pendingDuration(query)),
		Result:       &result,
		ForceRefresh: force,
	}
	e.stats.jobs.Add(1)
	e.jobs.put(job)
	e.cache.put(query, result)
	writeJSON(w, http.StatusAccepted, verifyJobToWire(job, false))
}

// serveVerifiedFastStatus implements GET /v1/verify/status/{jobId}.
// Returns HTTP 202 while pending and HTTP 200 once completed or failed.
func (e *Engine) serveVerifiedFastStatus(w http.ResponseWriter, r *http.Request) {
	if !e.checkVerifiedFastAuth(r) {
		writeVerifiedFastAuthError(w)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeVerifiedFastInvalidRequest(w, "Method not allowed.")
		return
	}
	tail, _ := matchPrefix(r.URL.Path, "/v1/verify/status/")
	id := strings.SplitN(tail, "/", 2)[0]
	job, ok := e.jobs.get(id)
	if !ok {
		writeVerifiedFastError(w, http.StatusNotFound, "not_found",
			"No such verification job: "+id)
		return
	}
	status := http.StatusOK
	if job.Status == JobPending {
		status = http.StatusAccepted
	}
	writeJSON(w, status, verifyJobToWire(job, job.Status == JobCompleted))
}

// resolveMatches turns a query into a list of records using the registry.
// License-id lookup wins when provided, name lookup otherwise.
func (e *Engine) resolveMatches(q verifyQuery) []attorneyRecord {
	if q.LicenseID != "" && q.Jurisdiction != "" {
		if rec, ok := e.registry.lookupByLicense(q.Jurisdiction, q.LicenseID); ok {
			return []attorneyRecord{rec}
		}
		return nil
	}
	return e.registry.lookupByName(q.FirstName, q.LastName, q.Jurisdiction)
}

// pendingDuration returns how long a job stays pending. Queries with no
// matches complete quickly (unknown); matches take longer to make the
// async handshake observable in tests.
func (e *Engine) pendingDuration(q verifyQuery) time.Duration {
	if q.LastName == "" && q.LicenseID == "" {
		return 0
	}
	return 500 * time.Millisecond
}

// verifyJobToWire turns an internal job into the documented response.
// includeResult controls whether the completed result is included —
// pending jobs return no result body.
func verifyJobToWire(j *verifyJob, includeResult bool) map[string]interface{} {
	body := map[string]interface{}{
		"job_id":        j.ID,
		"status":        j.Status,
		"created_at":    j.CreatedAt.UTC().Format(time.RFC3339Nano),
		"query_type":    j.Query.Type,
		"jurisdiction":  j.Query.Jurisdiction,
		"license_id":    j.Query.LicenseID,
		"first_name":    j.Query.FirstName,
		"last_name":     j.Query.LastName,
		"force_refresh": j.ForceRefresh,
	}
	if j.Err != nil {
		body["error"] = j.Err
	}
	if includeResult && j.Result != nil {
		body["result"] = j.Result
	}
	return body
}

func defStr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
