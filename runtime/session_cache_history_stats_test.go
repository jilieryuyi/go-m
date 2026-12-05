package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestEvaluationSessionStatsUsesCachedHistoryFootprints(t *testing.T) {
	environment := NewEnvironment(nil)
	program := parseSessionProgram(t, `section Main; shared A = 10; shared B = A + 1;`)
	session, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	value, err := session.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := value.FieldWithContext("B", NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}
	for revision := uint64(2); revision <= 5; revision++ {
		session, _, _, err = NewIncrementalEvaluationSessionWithOptions(session, program, environment, revision, EvaluationSessionOptions{MaxCacheHistoryVersions: 3})
		if err != nil {
			t.Fatal(err)
		}
		value, err = session.Evaluate()
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := value.FieldWithContext("B", NewEvaluationContext()); err != nil {
			t.Fatal(err)
		}
	}

	history := session.CacheHistory()
	stats := session.Stats()
	var entries int
	var bytes uint64
	for _, item := range history {
		entries += item.Entries
		bytes += item.EstimatedBytes
	}
	if stats.CacheHistoryEntries != entries || stats.CacheHistoryEstimatedBytes != bytes {
		t.Fatalf("session history stats = (%d,%d), CacheHistory sum = (%d,%d)",
			stats.CacheHistoryEntries, stats.CacheHistoryEstimatedBytes, entries, bytes)
	}
	if len(history) != 3 {
		t.Fatalf("history length = %d; want configured limit 3", len(history))
	}
}

func TestEvaluationSessionHistoryFootprintSnapshotSurvivesCacheMutation(t *testing.T) {
	environment := NewEnvironment(nil)
	program := parseSessionProgram(t, `section Main; shared A = 10;`)
	parent, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	value, err := parent.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}
	child, _, _, err := NewIncrementalEvaluationSessionWithOptions(parent, program, environment, 2, EvaluationSessionOptions{MaxCacheHistoryVersions: 1})
	if err != nil {
		t.Fatal(err)
	}
	before := child.CacheHistory()
	if len(before) != 1 || before[0].Entries != 1 {
		t.Fatalf("history before mutation = %+v; want one entry", before)
	}
	// The history cache is private and treated as immutable by production code.
	// Mutating it here verifies that the recorded footprint is a creation-time
	// snapshot rather than a fresh traversal performed by each stats query.
	child.cacheHistory[0].cache.mu.Lock()
	child.cacheHistory[0].cache.values = make(map[semantic.MemberIdentity]Value)
	child.cacheHistory[0].cache.mu.Unlock()
	after := child.CacheHistory()
	if after[0] != before[0] {
		t.Fatalf("history footprint changed after cache mutation: before=%+v after=%+v", before[0], after[0])
	}
	if got := child.Stats().CacheHistoryEntries; got != 1 {
		t.Fatalf("cached history entry count = %d; want snapshot count 1", got)
	}
}
