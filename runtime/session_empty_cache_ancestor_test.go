package runtime

import "testing"

func TestIncrementalCacheSkipsEmptyAncestorSnapshots(t *testing.T) {
	environment := NewEnvironment(nil)
	v1Program := parseSessionProgram(t, `section Main; shared A = 1; B = A + 1;`)
	v1, err := NewEvaluationSession(nil, v1Program, environment, 1)
	if err != nil { t.Fatal(err) }

	v2Program := parseSessionProgram(t, `section Main; shared A = 2; B = A + 1;`)
	v2, _, report2, err := NewIncrementalEvaluationSessionWithReport(v1, v2Program, environment, 2)
	if err != nil { t.Fatal(err) }
	if report2.CandidatesExamined != 1 { t.Fatalf("v2 candidates examined = %d; want 1", report2.CandidatesExamined) }

	v3Program := parseSessionProgram(t, `section Main; shared A = 3; B = A + 1;`)
	_, _, report3, err := NewIncrementalEvaluationSessionWithReport(v2, v3Program, environment, 3)
	if err != nil { t.Fatal(err) }
	if report3.CandidatesExamined != 2 || len(report3.CandidateReports) != 2 {
		t.Fatalf("v3 candidate report = %+v; want direct parent and one ancestor", report3)
	}
	for _, candidate := range report3.CandidateReports {
		if candidate.PreviousValues != 0 || candidate.Retained != 0 || candidate.Merged != 0 {
			t.Errorf("empty candidate unexpectedly contributed values: %+v", candidate)
		}
	}
	if report3.Retained != 0 || report3.SourceRevision != 2 {
		t.Fatalf("empty-history inheritance report = %+v; want no reuse and direct-parent fallback", report3)
	}
}
