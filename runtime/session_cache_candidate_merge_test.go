package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestIncrementalCacheMergeKeepsNewestCandidateValue(t *testing.T) {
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

	child, _, _, err := NewIncrementalEvaluationSessionWithOptions(
		parent, program, environment, 2, EvaluationSessionOptions{MaxCacheHistoryVersions: 2},
	)
	if err != nil {
		t.Fatal(err)
	}
	value, err = child.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}

	identity := semantic.MemberIdentity{Section: "Main", Member: "A"}
	if len(child.cacheHistory) != 1 {
		t.Fatalf("history length = %d; want 1", len(child.cacheHistory))
	}
	if err := child.cacheHistory[0].cache.Store(identity, NumberFromInt64(999)); err != nil {
		t.Fatal(err)
	}

	next, _, report, err := NewIncrementalEvaluationSessionWithOptions(
		child, program, environment, 3, EvaluationSessionOptions{MaxCacheHistoryVersions: 2},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.CandidateReports) != 2 {
		t.Fatalf("candidate reports = %+v; want direct parent and ancestor", report.CandidateReports)
	}
	if report.CandidateReports[0].Merged != 1 || report.CandidateReports[1].Retained != 1 || report.CandidateReports[1].Merged != 0 {
		t.Fatalf("candidate merge accounting = %+v; want newest wins and older duplicate skipped", report.CandidateReports)
	}
	nextValue, err := next.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	got, found, err := nextValue.FieldWithContext("A", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("A: found=%v err=%v", found, err)
	}
	if got.String() != "10" {
		t.Fatalf("A = %s; want newest candidate value 10", got.String())
	}
}
