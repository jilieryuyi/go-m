package runtime

import "testing"

func TestIncrementalCacheReportIncludesPerAncestorContributions(t *testing.T) {
	environment := NewEnvironment(nil)
	v1Program := parseSessionProgram(t, `section Main; shared A = 10; shared B = 1;`)
	v1, err := NewEvaluationSession(nil, v1Program, environment, 1)
	if err != nil { t.Fatal(err) }
	value, err := v1.Evaluate()
	if err != nil { t.Fatal(err) }
	if _, _, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil { t.Fatal(err) }

	v2Program := parseSessionProgram(t, `section Main; shared A = 20; shared B = 2;`)
	v2, _, _, err := NewIncrementalEvaluationSessionWithReport(v1, v2Program, environment, 2)
	if err != nil { t.Fatal(err) }
	value, err = v2.Evaluate()
	if err != nil { t.Fatal(err) }
	if _, _, err := value.FieldWithContext("B", NewEvaluationContext()); err != nil { t.Fatal(err) }

	v3Program := parseSessionProgram(t, `section Main; shared A = 10; shared B = 2;`)
	_, _, report, err := NewIncrementalEvaluationSessionWithReport(v2, v3Program, environment, 3)
	if err != nil { t.Fatal(err) }
	if len(report.CandidateReports) != 2 {
		t.Fatalf("candidate reports = %d; want 2: %+v", len(report.CandidateReports), report)
	}
	newer, older := report.CandidateReports[0], report.CandidateReports[1]
	if newer.Revision != 2 || newer.Depth != 0 || newer.Retained != 1 || newer.Merged != 1 || !newer.EnvironmentMatched {
		t.Fatalf("newer candidate report = %+v; want revision 2 contributing one value", newer)
	}
	if older.Revision != 1 || older.Depth != 1 || older.Retained != 1 || older.Merged != 1 || !older.EnvironmentMatched {
		t.Fatalf("older candidate report = %+v; want revision 1 contributing one value", older)
	}
	if newer.Merged+older.Merged != report.Retained {
		t.Fatalf("candidate merged total = %d; aggregate retained = %d", newer.Merged+older.Merged, report.Retained)
	}
}

func TestIncrementalCacheCandidateReportExplainsEnvironmentRejection(t *testing.T) {
	environment := NewEnvironment(nil)
	if err := environment.Define("Host", NumberFromInt64(1)); err != nil { t.Fatal(err) }
	program := parseSessionProgram(t, `section Main; shared A = 10;`)
	previous, err := NewEvaluationSession(nil, program, environment, 7)
	if err != nil { t.Fatal(err) }
	value, err := previous.Evaluate()
	if err != nil { t.Fatal(err) }
	if _, _, err := value.FieldWithContext("A", NewEvaluationContext()); err != nil { t.Fatal(err) }
	if err := environment.Define("Changed", NumberFromInt64(2)); err != nil { t.Fatal(err) }

	_, _, report, err := NewIncrementalEvaluationSessionWithReport(previous, program, environment, 8)
	if err != nil { t.Fatal(err) }
	if len(report.CandidateReports) != 1 {
		t.Fatalf("candidate reports = %d; want 1", len(report.CandidateReports))
	}
	candidate := report.CandidateReports[0]
	if candidate.Revision != 7 || candidate.Retained != 1 || candidate.Merged != 0 ||
		candidate.EnvironmentRejected != 1 || candidate.EnvironmentMatched {
		t.Fatalf("candidate environment report = %+v; want one rejected eligible value", candidate)
	}
}
