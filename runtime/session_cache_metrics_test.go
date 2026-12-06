package runtime

import "testing"

func TestEvaluationSessionStatsReportCacheReuseAndEviction(t *testing.T) {
	environment := NewEnvironment(nil)
	program := parseSessionProgram(t, `section Main; shared A = 10;`)
	v1, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil { t.Fatal(err) }
	value, err := v1.Evaluate()
	if err != nil { t.Fatal(err) }
	if _, _, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil { t.Fatal(err) }

	v2, _, _, err := NewIncrementalEvaluationSessionWithOptions(v1, program, environment, 2, EvaluationSessionOptions{MaxCacheHistoryVersions: 2})
	if err != nil { t.Fatal(err) }
	value, err = v2.Evaluate()
	if err != nil { t.Fatal(err) }
	if _, _, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil { t.Fatal(err) }

	v3, _, report, err := NewIncrementalEvaluationSessionWithOptions(v2, program, environment, 3, EvaluationSessionOptions{MaxCacheHistoryVersions: 1})
	if err != nil { t.Fatal(err) }
	if len(report.CandidateReports) != 2 {
		t.Fatalf("candidate reports = %d; want parent and ancestor", len(report.CandidateReports))
	}
	stats := v3.Stats()
	if stats.CacheCandidatesExamined != 2 {
		t.Fatalf("cache candidates = %d; want 2", stats.CacheCandidatesExamined)
	}
	if stats.CacheEligibleValues != 2 || stats.CacheReusedValues != 1 {
		t.Fatalf("cache eligible/reused = %d/%d; want 2/1 (older duplicate is eligible but not merged)", stats.CacheEligibleValues, stats.CacheReusedValues)
	}
	if stats.CacheHistoryEvictedVersions != 1 || stats.CacheHistoryEvictedEntries != 1 || stats.CacheHistoryEvictedBytes == 0 {
		t.Fatalf("eviction stats = versions:%d entries:%d bytes:%d; want 1/1/nonzero",
			stats.CacheHistoryEvictedVersions, stats.CacheHistoryEvictedEntries, stats.CacheHistoryEvictedBytes)
	}
	if stats.CacheHistoryVersions != 1 {
		t.Fatalf("retained history versions = %d; want 1", stats.CacheHistoryVersions)
	}
}

func TestEvaluationSessionStatsReportZeroLimitEvictions(t *testing.T) {
	environment := NewEnvironment(nil)
	program := parseSessionProgram(t, `section Main; shared A = 10;`)
	parent, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil { t.Fatal(err) }
	value, err := parent.Evaluate()
	if err != nil { t.Fatal(err) }
	if _, _, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil { t.Fatal(err) }

	child, _, _, err := NewIncrementalEvaluationSessionWithOptions(parent, program, environment, 2, EvaluationSessionOptions{MaxCacheHistoryVersions: 0})
	if err != nil { t.Fatal(err) }
	stats := child.Stats()
	if stats.CacheHistoryVersions != 0 || stats.CacheHistoryEvictedVersions != 1 || stats.CacheHistoryEvictedEntries != 1 {
		t.Fatalf("zero-limit history metrics = %+v; want no retained history and one evicted snapshot/entry", stats)
	}
	if stats.CacheReusedValues != 1 {
		t.Fatalf("immediate-parent reuse = %d; want 1", stats.CacheReusedValues)
	}
}

func TestEvaluationSessionStatsClassifyRejectedCacheValues(t *testing.T) {
	environment := NewEnvironment(nil)
	if err := environment.Define("Host", NumberFromInt64(1)); err != nil { t.Fatal(err) }
	program := parseSessionProgram(t, `section Main; shared A = 10;`)
	parent, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil { t.Fatal(err) }
	value, err := parent.Evaluate()
	if err != nil { t.Fatal(err) }
	if _, _, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil { t.Fatal(err) }
	if err := environment.Define("Later", NumberFromInt64(2)); err != nil { t.Fatal(err) }
	child, _, _, err := NewIncrementalEvaluationSessionWithReport(parent, program, environment, 2)
	if err != nil { t.Fatal(err) }
	stats := child.Stats()
	if stats.CacheCandidatesExamined != 1 || stats.CacheEligibleValues != 1 ||
		stats.CacheEnvironmentRejected != 1 || stats.CacheReusedValues != 0 {
		t.Fatalf("environment rejection stats = %+v; want 1 candidate, 1 eligible, 1 rejected, 0 reused", stats)
	}
}

func TestEvaluationSessionStatsClassifyDependencyInvalidation(t *testing.T) {
	environment := NewEnvironment(nil)
	parentProgram := parseSessionProgram(t, `section Main; shared A = 10; shared B = A + 1;`)
	parent, err := NewEvaluationSession(nil, parentProgram, environment, 1)
	if err != nil { t.Fatal(err) }
	value, err := parent.Evaluate()
	if err != nil { t.Fatal(err) }
	for _, name := range []string{"A", "B"} {
		if _, _, err := value.FieldWithContext(name, NewEvaluationContext()); err != nil { t.Fatal(err) }
	}
	changedProgram := parseSessionProgram(t, `section Main; shared A = 20; shared B = A + 1;`)
	child, _, _, err := NewIncrementalEvaluationSessionWithReport(parent, changedProgram, environment, 2)
	if err != nil { t.Fatal(err) }
	stats := child.Stats()
	if stats.CacheCandidatesExamined != 1 || stats.CacheInvalidatedValues != 2 ||
		stats.CacheReusedValues != 0 {
		t.Fatalf("dependency invalidation stats = %+v; want 1 candidate, 2 invalidated, 0 reused", stats)
	}
}

func TestEvaluationSessionStatsExposeReuseAndCompletionRates(t *testing.T) {
	environment := NewEnvironment(nil)
	parentProgram := parseSessionProgram(t, `section Main; shared A = 10; shared B = 20;`)
	parent, err := NewEvaluationSession(nil, parentProgram, environment, 1)
	if err != nil { t.Fatal(err) }
	parentValue, err := parent.Evaluate()
	if err != nil { t.Fatal(err) }
	for _, name := range []string{"A", "B"} {
		if _, _, err := parentValue.FieldWithContext(name, NewEvaluationContext()); err != nil { t.Fatal(err) }
	}

	childProgram := parseSessionProgram(t, `section Main; shared A = 10; shared B = 30;`)
	child, _, _, err := NewIncrementalEvaluationSessionWithReport(parent, childProgram, environment, 2)
	if err != nil { t.Fatal(err) }
	before := child.Stats()
	if before.TotalMembers != 2 || before.ReusedMembers != 1 || before.CompletedMembers != 1 {
		t.Fatalf("pre-evaluation counts = %+v; want 2 total, 1 reused, 1 completed", before)
	}
	if before.CacheReuseRate != 0.5 || before.MemberCompletionRate != 0.5 {
		t.Fatalf("pre-evaluation rates = reuse:%v completion:%v; want 0.5/0.5",
			before.CacheReuseRate, before.MemberCompletionRate)
	}

	childValue, err := child.Evaluate()
	if err != nil { t.Fatal(err) }
	if _, _, err := childValue.FieldWithContext("B", NewEvaluationContext()); err != nil { t.Fatal(err) }
	after := child.Stats()
	if after.CacheReuseRate != 0.5 || after.MemberCompletionRate != 1 {
		t.Fatalf("post-evaluation rates = reuse:%v completion:%v; want 0.5/1",
			after.CacheReuseRate, after.MemberCompletionRate)
	}
}

func TestEvaluationSessionStatsRatesAreZeroWithoutMembers(t *testing.T) {
	program := parseSessionProgram(t, `1 + 2`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 1)
	if err != nil { t.Fatal(err) }
	stats := session.Stats()
	if stats.TotalMembers != 0 || stats.CacheReuseRate != 0 || stats.MemberCompletionRate != 0 {
		t.Fatalf("expression-only session rates = %+v; want zero member rates", stats)
	}
}
