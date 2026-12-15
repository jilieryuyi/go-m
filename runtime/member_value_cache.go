package runtime

import (
	"errors"
	"math/big"
	"sync"

	"github.com/jilieryuyi/go-m/semantic"
)

var ErrValueNotReusable = errors.New("runtime value is not safe for cross-session reuse")

// MemberValueCache stores only values whose representation cannot retain an
// evaluation environment, thunk, closure, or mutable container.
type MemberValueCache struct {
	mu                     sync.RWMutex
	values                 map[semantic.MemberIdentity]Value
	environmentFingerprint string
}

func NewMemberValueCache() *MemberValueCache {
	return &MemberValueCache{values: make(map[semantic.MemberIdentity]Value)}
}

// BindEnvironment records the host lexical environment that produced the cached
// values. Session construction rejects the cache after any binding mutation or
// when presented with a different environment lineage.
func (c *MemberValueCache) BindEnvironment(environment *Environment) *MemberValueCache {
	if c == nil { return nil }
	c.mu.Lock()
	c.environmentFingerprint = environment.Fingerprint()
	c.mu.Unlock()
	return c
}

func (c *MemberValueCache) bindEnvironmentFingerprint(fingerprint string) {
	if c == nil { return }
	c.mu.Lock()
	c.environmentFingerprint = fingerprint
	c.mu.Unlock()
}

// MatchesEnvironment reports whether the cache was bound to the exact
// environment lineage and mutation revision supplied by the caller.
func (c *MemberValueCache) MatchesEnvironment(environment *Environment) bool {
	if c == nil { return false }
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.environmentFingerprint != "" && c.environmentFingerprint == environment.Fingerprint()
}

// Store accepts only immutable scalar values. Composite and executable values
// are rejected because they may contain lazy work or capture an old scope.
func (c *MemberValueCache) Store(identity semantic.MemberIdentity, value Value) error {
	if c == nil || identity.Section == "" || identity.Member == "" {
		return ErrValueNotReusable
	}
	safe, ok := cloneReusableScalar(value)
	if !ok {
		return ErrValueNotReusable
	}
	c.mu.Lock()
	if c.values == nil {
		c.values = make(map[semantic.MemberIdentity]Value)
	}
	c.values[identity] = safe
	c.mu.Unlock()
	return nil
}

// Lookup returns a defensive scalar copy.
func (c *MemberValueCache) Lookup(identity semantic.MemberIdentity) (Value, bool) {
	if c == nil {
		return Value{}, false
	}
	c.mu.RLock()
	value, exists := c.values[identity]
	c.mu.RUnlock()
	if !exists {
		return Value{}, false
	}
	copy, ok := cloneReusableScalar(value)
	return copy, ok
}

// MemberValueCacheStats describes retained cache payload. EstimatedBytes is a
// deterministic payload estimate, not a measurement of Go heap allocation.
type MemberValueCacheStats struct {
	Entries        int
	EstimatedBytes uint64
}

// Len returns the number of cached identities without traversing cache values.
// It is intended for cheap empty-cache checks in incremental session setup.
func (c *MemberValueCache) Len() int {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.values)
}

// Stats returns a detached, non-mutating summary of cached scalar payload.
func (c *MemberValueCache) Stats() MemberValueCacheStats {
	if c == nil {
		return MemberValueCacheStats{}
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	stats := MemberValueCacheStats{Entries: len(c.values)}
	for identity, value := range c.values {
		stats.EstimatedBytes += uint64(len(identity.Section) + len(identity.Member) + 16)
		switch value.kind {
		case KindLogical, KindNull:
			stats.EstimatedBytes++
		case KindText:
			stats.EstimatedBytes += uint64(len(value.text))
		case KindNumber:
			if value.number != nil {
				stats.EstimatedBytes += uint64((value.number.Num().BitLen()+7)/8 + (value.number.Denom().BitLen()+7)/8)
			}
		}
	}
	return stats
}

// MemberValueCacheRetentionReport explains the outcome of projecting one
// or more completed-value cache snapshots onto a new dependency graph.
// CandidateReports contains per-candidate counts: Retained is structurally
// eligible before environment validation, Merged is actually contributed, and
// EnvironmentRejected is eligible but not merged because the host fingerprint
// differs. Candidate counts are mutually exclusive within each candidate, but
// the same identity may be counted again in another ancestor candidate.
// For RetainUnchangedWithReport, Retained is the number copied to its result;
// for incremental session construction, aggregate Retained is the number
// actually merged across all candidates.
type MemberValueCacheRetentionReport struct {
	PreviousValues      int
	Retained             int
	Invalidated          int
	MissingCurrent      int
	Ambiguous            int
	MissingPrevious     int
	EnvironmentMatched   bool
	EnvironmentRejected int
	InheritanceDepth     int
	SourceRevision       uint64
	CandidatesExamined   int
	CandidateReports     []MemberValueCacheCandidateReport
}

// MemberValueCacheCandidateReport describes one ancestor considered during
// incremental cache inheritance. Merged counts values actually contributed
// after newer candidates have had priority.
type MemberValueCacheCandidateReport struct {
	Revision            uint64
	Depth               int
	PreviousValues      int
	Retained            int
	Merged              int
	Invalidated         int
	MissingCurrent      int
	Ambiguous           int
	MissingPrevious     int
	EnvironmentMatched  bool
	EnvironmentRejected int
}

// RetainUnchanged creates a cache containing only values whose identities still
// exist uniquely in currentGraph and are outside the diff's invalidation set.
func (c *MemberValueCache) RetainUnchanged(diff semantic.DependencyGraphDiff, previousGraph, currentGraph *semantic.DependencyGraph) *MemberValueCache {
	result, _ := c.RetainUnchangedWithReport(diff, previousGraph, currentGraph)
	return result
}

// RetainUnchangedWithReport applies the same conservative retention rules as
// RetainUnchanged and additionally reports why each cached identity was not
// carried forward. It never mutates the source cache.
func (c *MemberValueCache) RetainUnchangedWithReport(diff semantic.DependencyGraphDiff, previousGraph, currentGraph *semantic.DependencyGraph) (*MemberValueCache, MemberValueCacheRetentionReport) {
	result := NewMemberValueCache()
	var report MemberValueCacheRetentionReport
	if c == nil {
		return result, report
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	result.environmentFingerprint = c.environmentFingerprint
	report = c.retainUnchangedIntoLocked(diff, previousGraph, currentGraph, result.values, true)
	return result, report
}

// retainUnchangedIntoLocked projects cached values directly into destination.
// When copyValues is false it performs eligibility accounting without cloning
// values, which is useful when the destination environment rejects the cache.
// The caller must hold c.mu for reading or writing.
func (c *MemberValueCache) retainUnchangedIntoLocked(diff semantic.DependencyGraphDiff, previousGraph, currentGraph *semantic.DependencyGraph, destination map[semantic.MemberIdentity]Value, copyValues bool) MemberValueCacheRetentionReport {
	var report MemberValueCacheRetentionReport
	if c == nil {
		return report
	}
	report.PreviousValues = len(c.values)
	if len(c.values) == 0 {
		return report
	}
	if previousGraph == nil || currentGraph == nil {
		report.MissingCurrent = len(c.values)
		return report
	}

	var affected map[semantic.MemberIdentity]struct{}
	hasChanges := len(diff.Added)+len(diff.Removed)+len(diff.Modified)+len(diff.DependenciesChanged) != 0
	if hasChanges {
		affected = make(map[semantic.MemberIdentity]struct{})
		add := func(changes []semantic.MemberChange) {
			for _, change := range changes {
				affected[change.Identity] = struct{}{}
			}
		}
		add(diff.Added)
		add(diff.Removed)
		add(diff.Modified)
		add(diff.DependenciesChanged)
		for _, member := range diff.AffectedMembers(previousGraph, currentGraph) {
			if identity, ok := currentGraph.IdentityOf(member); ok {
				affected[identity] = struct{}{}
			}
		}
	}

	for identity, value := range c.values {
		currentCount := currentGraph.IdentityCount(identity)
		if currentCount > 1 {
			report.Ambiguous++
			continue
		}
		if previousGraph.IdentityCount(identity) != 1 {
			report.MissingPrevious++
			continue
		}
		if currentCount == 0 {
			report.MissingCurrent++
			continue
		}
		if _, invalid := affected[identity]; invalid {
			report.Invalidated++
			continue
		}
		if !copyValues {
			report.Retained++
			continue
		}
		if _, exists := destination[identity]; exists {
			report.Retained++
			continue
		}
		safe, ok := cloneReusableScalar(value)
		if !ok {
			continue
		}
		destination[identity] = safe
		report.Retained++
	}
	return report
}

func (c *MemberValueCache) snapshot(environmentFingerprint string) map[semantic.MemberIdentity]Value {
	result := make(map[semantic.MemberIdentity]Value)
	if c == nil {
		return result
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.environmentFingerprint == "" || c.environmentFingerprint != environmentFingerprint {
		return result
	}
	for identity, value := range c.values {
		if safe, ok := cloneReusableScalar(value); ok {
			result[identity] = safe
		}
	}
	return result
}

func cloneReusableScalar(value Value) (Value, bool) {
	switch value.kind {
	case KindNull:
		return NullValue(), true
	case KindLogical:
		return LogicalValue(value.logical), true
	case KindNumber:
		if value.number == nil {
			return NumberValue(new(big.Rat)), true
		}
		return NumberValue(new(big.Rat).Set(value.number)), true
	case KindText:
		return TextValue(value.text), true
	default:
		return Value{}, false
	}
}
