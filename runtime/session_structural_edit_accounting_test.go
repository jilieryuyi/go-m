package runtime

import (
	"testing"
)

func TestIncrementalCacheStructuralEditReportCategories(t *testing.T) {
	baseSource := `section Main;
shared A = 1;
shared B = A + 1;
shared C = 10;
shared D = B + C;
shared E = 100;
`
	cases := []struct {
		name string
		source string
		wantRetained int
		wantInvalidated int
		wantMissingCurrent int
		fields []string
	}{
		{
			name: "add independent member",
			source: `section Main; shared A = 1; shared B = A + 1; shared C = 10; shared D = B + C; shared E = 100; shared F = E + 1;`,
			wantRetained: 5,
			fields: []string{"A", "B", "C", "D", "E", "F"},
		},
		{
			name: "remove independent member",
			source: `section Main; shared A = 1; shared B = A + 1; shared C = 10; shared D = B + C;`,
			wantRetained: 4,
			wantMissingCurrent: 1,
			fields: []string{"A", "B", "C", "D"},
		},
		{
			name: "rename member and update dependent",
			source: `section Main; shared A = 1; shared B = A + 1; shared X = 10; shared D = B + X; shared E = 100;`,
			wantRetained: 3,
			wantInvalidated: 1,
			wantMissingCurrent: 1,
			fields: []string{"A", "B", "X", "D", "E"},
		},
		{
			name: "rewire dependency",
			source: `section Main; shared A = 1; shared B = A + 1; shared C = 10; shared D = B + E; shared E = 100;`,
			wantRetained: 4,
			wantInvalidated: 1,
			fields: []string{"A", "B", "C", "D", "E"},
		},
	}

	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			environment := NewEnvironment(nil)
			parentProgram := parseSessionProgram(t, baseSource)
			parent, err := NewEvaluationSession(nil, parentProgram, environment, 1)
			if err != nil {
				t.Fatal(err)
			}
			parentValue, err := parent.Evaluate()
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"A", "B", "C", "D", "E"} {
				if _, found, err := parentValue.FieldWithContext(name, NewEvaluationContext()); err != nil || !found {
					t.Fatalf("prime parent %s: found=%v err=%v", name, found, err)
				}
			}

			childProgram := parseSessionProgram(t, tc.source)
			child, _, report, err := NewIncrementalEvaluationSessionWithReport(parent, childProgram, environment, uint64(index+2))
			if err != nil {
				t.Fatalf("create incremental session: %v", err)
			}
			if len(report.CandidateReports) != 1 {
				t.Fatalf("candidate reports = %+v; want one direct parent", report.CandidateReports)
			}
			candidate := report.CandidateReports[0]
			if candidate.Retained != tc.wantRetained ||
				candidate.Invalidated != tc.wantInvalidated ||
				candidate.MissingCurrent != tc.wantMissingCurrent ||
				candidate.Ambiguous != 0 || candidate.MissingPrevious != 0 ||
				candidate.EnvironmentRejected != 0 || !candidate.EnvironmentMatched {
				t.Fatalf("candidate accounting = %+v; want retained=%d invalidated=%d missing-current=%d",
					candidate, tc.wantRetained, tc.wantInvalidated, tc.wantMissingCurrent)
			}
			if candidate.Retained+candidate.Invalidated+candidate.MissingCurrent != candidate.PreviousValues {
				t.Fatalf("candidate categories do not partition previous values: %+v", candidate)
			}

			full, err := NewEvaluationSession(nil, childProgram, environment, uint64(index+2))
			if err != nil {
				t.Fatal(err)
			}
			incrementalValue, err := child.Evaluate()
			if err != nil {
				t.Fatalf("incremental evaluate: %v", err)
			}
			fullValue, err := full.Evaluate()
			if err != nil {
				t.Fatalf("full evaluate: %v", err)
			}
			for _, name := range tc.fields {
				got, found, err := incrementalValue.FieldWithContext(name, NewEvaluationContext())
				if err != nil || !found {
					t.Fatalf("incremental %s: found=%v err=%v", name, found, err)
				}
				want, found, err := fullValue.FieldWithContext(name, NewEvaluationContext())
				if err != nil || !found {
					t.Fatalf("full %s: found=%v err=%v", name, found, err)
				}
				if got.String() != want.String() {
					t.Fatalf("%s incremental=%s full=%s", name, got.String(), want.String())
				}
			}
		})
	}
}
