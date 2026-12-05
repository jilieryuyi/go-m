package runtime

import "testing"

func TestEvaluationSessionCacheHistoryReturnsDetachedNewestFirstFootprints(t *testing.T) {
	environment := NewEnvironment(nil)
	program := parseSessionProgram(t, `section Main; shared A = 10;`)
	parent, err := NewEvaluationSession(nil, program, environment, 10)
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

	child, _, _, err := NewIncrementalEvaluationSessionWithReport(parent, program, environment, 11)
	if err != nil {
		t.Fatal(err)
	}
	grandchild, _, _, err := NewIncrementalEvaluationSessionWithReport(child, program, environment, 12)
	if err != nil {
		t.Fatal(err)
	}

	history := grandchild.CacheHistory()
	if len(history) != 2 {
		t.Fatalf("history length = %d; want 2", len(history))
	}
	inheritance := grandchild.CacheInheritanceStats()
	if inheritance.DirectParentValues != history[0].Entries {
		t.Fatalf("direct-parent merged values=%d; newest history entries=%d; want same snapshot footprint",
			inheritance.DirectParentValues, history[0].Entries)
	}
	if history[0].Revision != 11 || history[1].Revision != 10 {
		t.Fatalf("history revisions = (%d,%d); want newest-first (11,10)", history[0].Revision, history[1].Revision)
	}
	var wantEntries int
	var wantBytes uint64
	for index, entry := range history {
		if entry.Entries == 0 || entry.EstimatedBytes == 0 {
			t.Fatalf("history[%d] footprint = %+v; want nonzero entries and bytes", index, entry)
		}
		wantEntries += entry.Entries
		wantBytes += entry.EstimatedBytes
	}
	stats := grandchild.Stats()
	if stats.CacheHistoryVersions != len(history) || stats.CacheHistoryEntries != wantEntries || stats.CacheHistoryEstimatedBytes != wantBytes {
		t.Fatalf("cached history stats = versions:%d entries:%d bytes:%d; want versions:%d entries:%d bytes:%d",
			stats.CacheHistoryVersions, stats.CacheHistoryEntries, stats.CacheHistoryEstimatedBytes,
			len(history), wantEntries, wantBytes)
	}
	history[0].Revision = 999
	history[0].Entries = 999
	again := grandchild.CacheHistory()
	if again[0].Revision != 11 || again[0].Entries == 999 {
		t.Fatalf("mutating returned history affected session: %+v", again[0])
	}
	if got := grandchild.EvaluationStatus(); got != ThunkPending {
		t.Fatalf("CacheHistory forced evaluation: status = %v; want pending", got)
	}
}

func TestEvaluationSessionCacheHistoryNilReceiver(t *testing.T) {
	var session *EvaluationSession
	if got := session.CacheHistory(); got != nil {
		t.Fatalf("nil session history = %#v; want nil", got)
	}
}
