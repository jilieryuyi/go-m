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
