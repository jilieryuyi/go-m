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

func TestEvaluationSessionCacheHistoryZeroLimitKeepsDirectParentReuseOnly(t *testing.T) {
	environment := NewEnvironment(nil)
	program := parseSessionProgram(t, `section Main; shared A = 10;`)
	parent, err := NewEvaluationSession(nil, program, environment, 20)
	if err != nil {
		t.Fatal(err)
	}
	value, err := parent.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil || !found {
		t.Fatalf("force parent A: found=%v err=%v", found, err)
	}

	child, _, report, err := NewIncrementalEvaluationSessionWithOptions(parent, program, environment, 21, EvaluationSessionOptions{
		MaxCacheHistoryVersions: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Retained == 0 {
		t.Fatalf("direct parent cache retained %d values; want reusable value", report.Retained)
	}
	if got := child.Stats().ReusedMembers; got != 1 {
		t.Fatalf("child reused members = %d; want 1", got)
	}
	if got := child.CacheHistory(); len(got) != 0 {
		t.Fatalf("zero-limit child history = %+v; want empty", got)
	}
	if child.cacheHistoryLimit != 0 {
		t.Fatalf("child history limit = %d; want 0", child.cacheHistoryLimit)
	}

	// The zero-history policy propagates through the legacy constructor and
	// must not accidentally reintroduce an ancestor chain.
	grandchild, _, _, err := NewIncrementalEvaluationSessionWithReport(child, program, environment, 22)
	if err != nil {
		t.Fatal(err)
	}
	if got := grandchild.CacheHistory(); len(got) != 0 {
		t.Fatalf("zero-limit grandchild history = %+v; want empty", got)
	}
	if got := grandchild.cacheHistoryLimit; got != 0 {
		t.Fatalf("grandchild history limit = %d; want 0", got)
	}
}

func TestEvaluationSessionCacheHistoryBoundEvictsOldestAncestors(t *testing.T) {
	environment := NewEnvironment(nil)
	program := parseSessionProgram(t, `section Main; shared A = 10;`)
	parent, err := NewEvaluationSession(nil, program, environment, 30)
	if err != nil {
		t.Fatal(err)
	}
	value, err := parent.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil || !found {
		t.Fatalf("force parent A: found=%v err=%v", found, err)
	}
	options := EvaluationSessionOptions{MaxCacheHistoryVersions: 1}
	child, _, _, err := NewIncrementalEvaluationSessionWithOptions(parent, program, environment, 31, options)
	if err != nil {
		t.Fatal(err)
	}
	grandchild, _, _, err := NewIncrementalEvaluationSessionWithOptions(child, program, environment, 32, options)
	if err != nil {
		t.Fatal(err)
	}
	history := grandchild.CacheHistory()
	if len(history) != 1 || history[0].Revision != 31 {
		t.Fatalf("bounded history = %+v; want only direct parent revision 31", history)
	}
	stats := grandchild.Stats()
	if stats.CacheHistoryEvictedVersions != 1 {
		t.Fatalf("evicted versions = %d; want 1", stats.CacheHistoryEvictedVersions)
	}
	if stats.CacheHistoryEntries == 0 || stats.CacheHistoryEstimatedBytes == 0 {
		t.Fatalf("retained history footprint = entries:%d bytes:%d; want nonzero",
			stats.CacheHistoryEntries, stats.CacheHistoryEstimatedBytes)
	}
}
