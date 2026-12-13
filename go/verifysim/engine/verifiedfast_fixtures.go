/*
 * © 2026 Sharon Aicler (saichler@gmail.com)
 *
 * Layer 8 Ecosystem is licensed under the Apache License, Version 2.0.
 */

package engine

import (
	"strings"
	"sync"
)

// Attorney license statuses (fictional set that mirrors the categories
// VerifiedFast documents).
const (
	LicenseActive    = "active"
	LicenseSuspended = "suspended"
	LicenseInactive  = "inactive"
	LicenseDisbarred = "disbarred"
	LicenseUnknown   = "unknown"
)

// attorneyRecord is a synthetic attorney. No field uses a real name or a
// real bar number; prefixes are "SIM" by convention.
type attorneyRecord struct {
	LicenseID     string                 `json:"license_id"`
	FirstName     string                 `json:"first_name"`
	LastName      string                 `json:"last_name"`
	Jurisdiction  string                 `json:"jurisdiction"`
	Status        string                 `json:"status"`
	AdmissionDate string                 `json:"admission_date"`
	Contact       map[string]string      `json:"contact"`
	Discipline    []disciplinaryEvent    `json:"discipline,omitempty"`
	Attributes    map[string]interface{} `json:"attributes,omitempty"`
}

type disciplinaryEvent struct {
	Date    string `json:"date"`
	Type    string `json:"type"`
	Details string `json:"details"`
}

// attorneyRegistry stores synthetic records keyed by (jurisdiction,
// license_id) and by lowercased name. Lookups return copies so callers
// cannot mutate the registry.
type attorneyRegistry struct {
	mu      sync.RWMutex
	byLicID map[string]*attorneyRecord // "TX:SIM001"
}

func newAttorneyRegistry() *attorneyRegistry {
	return &attorneyRegistry{byLicID: map[string]*attorneyRecord{}}
}

func defaultRegistry() *attorneyRegistry {
	r := newAttorneyRegistry()
	r.resetDefaults()
	return r
}

// resetDefaults restores the documented synthetic fixture set.
func (r *attorneyRegistry) resetDefaults() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byLicID = map[string]*attorneyRecord{}
	for _, rec := range defaultAttorneys() {
		copyRec := rec
		r.byLicID[key(rec.Jurisdiction, rec.LicenseID)] = &copyRec
	}
}

func key(juris, lic string) string {
	return strings.ToUpper(juris) + ":" + strings.ToUpper(lic)
}

// lookupByLicense returns a copy of the record keyed by jurisdiction + id.
func (r *attorneyRegistry) lookupByLicense(juris, lic string) (attorneyRecord, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	rec, ok := r.byLicID[key(juris, lic)]
	if !ok {
		return attorneyRecord{}, false
	}
	return *rec, true
}

// lookupByName returns matching records (exact lowercase name match,
// optional jurisdiction filter). Multiple records may come back for
// lawyers licensed in several jurisdictions.
func (r *attorneyRegistry) lookupByName(first, last, juris string) []attorneyRecord {
	r.mu.RLock()
	defer r.mu.RUnlock()
	first = strings.ToLower(strings.TrimSpace(first))
	last = strings.ToLower(strings.TrimSpace(last))
	juris = strings.ToUpper(strings.TrimSpace(juris))
	var out []attorneyRecord
	for _, rec := range r.byLicID {
		if last != "" && strings.ToLower(rec.LastName) != last {
			continue
		}
		if first != "" && strings.ToLower(rec.FirstName) != first {
			continue
		}
		if juris != "" && strings.ToUpper(rec.Jurisdiction) != juris {
			continue
		}
		out = append(out, *rec)
	}
	return out
}

// upsert replaces or inserts a record. Returns true when inserted.
func (r *attorneyRegistry) upsert(rec attorneyRecord) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := key(rec.Jurisdiction, rec.LicenseID)
	_, had := r.byLicID[k]
	copyRec := rec
	r.byLicID[k] = &copyRec
	return !had
}

// setStatus mutates an existing record's status and optionally adds a
// discipline event. Returns false when the record is unknown.
func (r *attorneyRegistry) setStatus(juris, lic, status, note string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.byLicID[key(juris, lic)]
	if !ok {
		return false
	}
	rec.Status = status
	if note != "" {
		rec.Discipline = append(rec.Discipline, disciplinaryEvent{
			Date:    "2026-12-13",
			Type:    status,
			Details: note,
		})
	}
	return true
}

// list returns every record (copies) for /__sim/state inspection.
func (r *attorneyRegistry) list() []attorneyRecord {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]attorneyRecord, 0, len(r.byLicID))
	for _, rec := range r.byLicID {
		out = append(out, *rec)
	}
	return out
}

func defaultAttorneys() []attorneyRecord {
	return []attorneyRecord{
		{
			LicenseID: "SIM001", FirstName: "Avery", LastName: "Simone",
			Jurisdiction: "TX", Status: LicenseActive,
			AdmissionDate: "2015-09-01",
			Contact: map[string]string{
				"email": "avery.simone@example.test",
				"phone": "+1-512-555-0101",
			},
		},
		{
			LicenseID: "SIM002", FirstName: "Blake", LastName: "Synthe",
			Jurisdiction: "TX", Status: LicenseSuspended,
			AdmissionDate: "2010-02-15",
			Contact: map[string]string{
				"email": "blake.synthe@example.test",
				"phone": "+1-512-555-0102",
			},
			Discipline: []disciplinaryEvent{
				{Date: "2024-07-10", Type: "suspension",
					Details: "Simulated suspension for CLE non-compliance."},
			},
		},
		{
			LicenseID: "SIM003", FirstName: "Casey", LastName: "Mockler",
			Jurisdiction: "TX", Status: LicenseInactive,
			AdmissionDate: "2008-11-04",
			Contact: map[string]string{
				"email": "casey.mockler@example.test",
				"phone": "+1-512-555-0103",
			},
		},
		{
			LicenseID: "SIM004", FirstName: "Devon", LastName: "Faux",
			Jurisdiction: "TX", Status: LicenseDisbarred,
			AdmissionDate: "2005-05-20",
			Contact: map[string]string{
				"email": "devon.faux@example.test",
				"phone": "+1-512-555-0104",
			},
			Discipline: []disciplinaryEvent{
				{Date: "2023-01-15", Type: "disbarment",
					Details: "Simulated disbarment for test coverage."},
			},
		},
		{
			LicenseID: "SIM001", FirstName: "Avery", LastName: "Simone",
			Jurisdiction: "CA", Status: LicenseActive,
			AdmissionDate: "2018-10-12",
			Contact: map[string]string{
				"email": "avery.simone@example.test",
				"phone": "+1-415-555-0201",
			},
		},
	}
}
