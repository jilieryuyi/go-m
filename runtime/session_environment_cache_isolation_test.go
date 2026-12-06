package runtime

import "testing"

func TestIncrementalSessionRejectsCacheFromDifferentHostEnvironment(t *testing.T) {
	program := parseSessionProgram(t, `section Main; shared A = Host + 1;`)
	firstEnvironment := NewEnvironment(nil)
	if err := firstEnvironment.Define("Host", NumberFromInt64(10)); err != nil { t.Fatal(err) }
	parent, err := NewEvaluationSession(nil, program, firstEnvironment, 1)
	if err != nil { t.Fatal(err) }
	value, err := parent.Evaluate()
	if err != nil { t.Fatal(err) }
	if _, _, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil { t.Fatal(err) }

	secondEnvironment := NewEnvironment(nil)
	if err := secondEnvironment.Define("Host", NumberFromInt64(100)); err != nil { t.Fatal(err) }
	child, _, report, err := NewIncrementalEvaluationSessionWithOptions(
		parent, program, secondEnvironment, 2, EvaluationSessionOptions{MaxCacheHistoryVersions: 3},
	)
	if err != nil { t.Fatal(err) }
	if report.EnvironmentRejected == 0 {
		t.Fatalf("environment rejection report = %+v; want rejected cached value", report)
	}
	if stats := child.CacheInheritanceStats(); stats.EnvironmentRejectedValues == 0 {
		t.Fatalf("inheritance stats = %+v; want environment rejection", stats)
	}
	childValue, err := child.Evaluate()
	if err != nil { t.Fatal(err) }
	got, found, err := childValue.FieldWithContext("A", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("A: found=%v err=%v", found, err) }
	if want := "101"; got.String() != want {
		t.Fatalf("A = %s; want %s (stale parent value must not be reused)", got.String(), want)
	}
	if stats := child.Stats(); stats.CacheEnvironmentRejected == 0 {
		t.Fatalf("session stats = %+v; want environment rejection", stats)
	}
}

func TestIncrementalSessionAcceptsCacheFromSameHostEnvironmentLineage(t *testing.T) {
	program := parseSessionProgram(t, `section Main; shared A = Host + 1;`)
	environment := NewEnvironment(nil)
	if err := environment.Define("Host", NumberFromInt64(10)); err != nil { t.Fatal(err) }
	parent, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil { t.Fatal(err) }
	parentValue, err := parent.Evaluate()
	if err != nil { t.Fatal(err) }
	if _, _, err := parentValue.FieldWithContext("A", NewEvaluationContext()); err != nil { t.Fatal(err) }

	child, _, report, err := NewIncrementalEvaluationSessionWithOptions(
		parent, program, environment, 2, EvaluationSessionOptions{MaxCacheHistoryVersions: 2},
	)
	if err != nil { t.Fatal(err) }
	if report.EnvironmentRejected != 0 {
		t.Fatalf("environment rejected %d values; want 0 (report=%+v)", report.EnvironmentRejected, report)
	}
	if stats := child.CacheInheritanceStats(); stats.MergedValues != 1 {
		t.Fatalf("inheritance stats = %+v; want one reused value", stats)
	}
}

func TestIncrementalSessionEnvironmentMutationRejectsCacheEndToEnd(t *testing.T) {
	environment := NewEnvironment(nil)
	if err := environment.Define("Host", NumberFromInt64(1)); err != nil {
		t.Fatal(err)
	}
	program := parseSessionProgram(t, `section Main; shared A = Host + 1; shared B = A + 1;`)
	parent, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	parentValue, err := parent.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"A", "B"} {
		if _, found, err := parentValue.FieldWithContext(name, NewEvaluationContext()); err != nil || !found {
			t.Fatalf("prime parent %s: found=%v err=%v", name, found, err)
		}
	}

	if err := environment.Define("Host", NumberFromInt64(10)); err != nil {
		t.Fatal(err)
	}
	child, _, report, err := NewIncrementalEvaluationSessionWithReport(parent, program, environment, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.CandidateReports) != 1 {
		t.Fatalf("candidate reports = %+v; want one direct-parent candidate", report.CandidateReports)
	}
	candidate := report.CandidateReports[0]
	if candidate.Retained != 2 || candidate.Merged != 0 ||
		candidate.EnvironmentRejected != 2 || candidate.EnvironmentMatched {
		t.Fatalf("candidate report = %+v; want two eligible but environment-rejected values", candidate)
	}
	stats := child.CacheInheritanceStats()
	if stats.MergedValues != 0 || stats.EnvironmentRejectedValues != 2 ||
		stats.EnvironmentRejectedCandidates != 1 || stats.EnvironmentMatchedCandidates != 0 {
		t.Fatalf("cache inheritance stats = %+v; want zero merges and two environment rejections", stats)
	}
	if child.Stats().ReusedMembers != 0 {
		t.Fatalf("child reused %d members after environment mutation; want 0", child.Stats().ReusedMembers)
	}

	childValue, err := child.Evaluate()
	if err != nil {
		t.Fatalf("child evaluate: %v", err)
	}
	full, err := NewEvaluationSession(nil, program, environment, 2)
	if err != nil {
		t.Fatal(err)
	}
	fullValue, err := full.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	for name, expected := range map[string]string{"A": "11", "B": "12"} {
		got, found, err := childValue.FieldWithContext(name, NewEvaluationContext())
		if err != nil || !found {
			t.Fatalf("child %s: found=%v err=%v", name, found, err)
		}
		want, found, err := fullValue.FieldWithContext(name, NewEvaluationContext())
		if err != nil || !found {
			t.Fatalf("full %s: found=%v err=%v", name, found, err)
		}
		if got.String() != expected || got.String() != want.String() {
			t.Fatalf("%s child=%s full=%s expected=%s", name, got.String(), want.String(), expected)
		}
	}
	parentA, found, err := parentValue.FieldWithContext("A", NewEvaluationContext())
	if err != nil || !found || parentA.String() != "2" {
		t.Fatalf("parent snapshot A=%v found=%v err=%v; want original value 2", parentA, found, err)
	}
}

func TestIncrementalSessionDoesNotResurrectOlderCacheAcrossEnvironmentLineage(t *testing.T) {
	program := parseSessionProgram(t, `section Main; shared A = Host + 1;`)
	originalEnvironment := NewEnvironment(nil)
	if err := originalEnvironment.Define("Host", NumberFromInt64(1)); err != nil { t.Fatal(err) }
	ancestor, err := NewEvaluationSession(nil, program, originalEnvironment, 1)
	if err != nil { t.Fatal(err) }
	ancestorValue, err := ancestor.Evaluate()
	if err != nil { t.Fatal(err) }
	if _, found, err := ancestorValue.FieldWithContext("A", NewEvaluationContext()); err != nil || !found {
		t.Fatalf("prime ancestor A: found=%v err=%v", found, err)
	}

	changedEnvironment := NewEnvironment(nil)
	if err := changedEnvironment.Define("Host", NumberFromInt64(50)); err != nil { t.Fatal(err) }
	intermediate, _, _, err := NewIncrementalEvaluationSessionWithOptions(
		ancestor, program, changedEnvironment, 2, EvaluationSessionOptions{MaxCacheHistoryVersions: 4},
	)
	if err != nil { t.Fatal(err) }
	if got := intermediate.Stats().ReusedMembers; got != 0 {
		t.Fatalf("intermediate reused %d members across environment change; want 0", got)
	}
	// Do not evaluate the intermediate session: its direct-parent cache is
	// empty, so the grandchild must inspect the older ancestor candidate.
	grandchild, _, report, err := NewIncrementalEvaluationSessionWithOptions(
		intermediate, program, changedEnvironment, 3, EvaluationSessionOptions{MaxCacheHistoryVersions: 4},
	)
	if err != nil { t.Fatal(err) }
	if report.Retained != 0 || report.EnvironmentRejected == 0 {
		t.Fatalf("grandchild inherited across environment lineage: %+v", report)
	}
	if got := grandchild.Stats().ReusedMembers; got != 0 {
		t.Fatalf("grandchild reused %d members from stale ancestor; want 0", got)
	}
	value, err := grandchild.Evaluate()
	if err != nil { t.Fatal(err) }
	got, found, err := value.FieldWithContext("A", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("grandchild A: found=%v err=%v", found, err) }
	if got.String() != "51" {
		t.Fatalf("grandchild A=%s; want 51 from changed host environment", got.String())
	}
}
