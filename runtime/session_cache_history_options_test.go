package runtime

import "testing"

func TestIncrementalSessionConfiguresCacheHistoryLimit(t *testing.T) {
	environment := NewEnvironment(nil)
	program := parseSessionProgram(t, `section Main; shared A = 10;`)
	parent, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil { t.Fatal(err) }
	value, err := parent.Evaluate()
	if err != nil { t.Fatal(err) }
	if _, _, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil { t.Fatal(err) }

	zero, _, report, err := NewIncrementalEvaluationSessionWithOptions(parent, program, environment, 2, EvaluationSessionOptions{MaxCacheHistoryVersions: 0})
	if err != nil { t.Fatal(err) }
	if len(zero.CacheHistory()) != 0 {
		t.Fatalf("zero-limit history = %d; want 0", len(zero.CacheHistory()))
	}
	if report.CandidatesExamined != 1 {
		t.Fatalf("zero-limit candidates examined = %d; want immediate parent only", report.CandidatesExamined)
	}

	// The limit is inherited by the legacy API, so callers can opt in once.
	zeroChild, _, childReport, err := NewIncrementalEvaluationSessionWithReport(zero, program, environment, 3)
	if err != nil { t.Fatal(err) }
	if len(zeroChild.CacheHistory()) != 0 || childReport.CandidatesExamined != 1 {
		t.Fatalf("zero-limit child history=%d candidates=%d; want 0 and 1", len(zeroChild.CacheHistory()), childReport.CandidatesExamined)
	}

	limited, _, _, err := NewIncrementalEvaluationSessionWithOptions(parent, program, environment, 4, EvaluationSessionOptions{MaxCacheHistoryVersions: 2})
	if err != nil { t.Fatal(err) }
	for revision := uint64(5); revision < 9; revision++ {
		value, err := limited.Evaluate()
		if err != nil { t.Fatal(err) }
		if _, _, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil { t.Fatal(err) }
		limited, _, _, err = NewIncrementalEvaluationSessionWithReport(limited, program, environment, revision)
		if err != nil { t.Fatal(err) }
		if got := len(limited.CacheHistory()); got > 2 {
			t.Fatalf("inherited history limit exceeded: got %d, want <= 2", got)
		}
	}
}

func TestIncrementalSessionRejectsNegativeCacheHistoryLimit(t *testing.T) {
	environment := NewEnvironment(nil)
	program := parseSessionProgram(t, `section Main; shared A = 10;`)
	parent, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil { t.Fatal(err) }
	_, _, _, err = NewIncrementalEvaluationSessionWithOptions(parent, program, environment, 2, EvaluationSessionOptions{MaxCacheHistoryVersions: -1})
	if err == nil {
		t.Fatal("negative cache history limit was accepted")
	}
}
