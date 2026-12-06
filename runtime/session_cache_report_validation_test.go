package runtime

import "testing"

func TestMemberValueCacheRetentionReportValidateAcceptsDirectAndAncestorReports(t *testing.T) {
	direct := MemberValueCacheRetentionReport{
		PreviousValues: 3,
		Retained: 1,
		Invalidated: 1,
		MissingCurrent: 1,
	}
	if err := direct.Validate(); err != nil {
		t.Fatalf("direct retention report validation: %v", err)
	}

	ancestors := MemberValueCacheRetentionReport{
		PreviousValues: 4,
		Retained: 1,
		Invalidated: 1,
		MissingCurrent: 1,
		EnvironmentRejected: 1,
		EnvironmentMatched: true,
		CandidatesExamined: 2,
		CandidateReports: []MemberValueCacheCandidateReport{
			{
				Revision: 8, PreviousValues: 2, Retained: 1,
				Invalidated: 1, Merged: 1, EnvironmentMatched: true,
			},
			{
				Revision: 7, Depth: 1, PreviousValues: 2, Retained: 1,
				MissingCurrent: 1, EnvironmentRejected: 1,
			},
		},
	}
	if err := ancestors.Validate(); err != nil {
		t.Fatalf("ancestor retention report validation: %v", err)
	}
}

func TestMemberValueCacheRetentionReportValidateRejectsInconsistentAccounting(t *testing.T) {
	valid := MemberValueCacheRetentionReport{
		PreviousValues: 2,
		Retained: 1,
		Invalidated: 1,
		EnvironmentMatched: true,
		CandidatesExamined: 1,
		CandidateReports: []MemberValueCacheCandidateReport{{
			PreviousValues: 2, Retained: 1, Invalidated: 1,
			Merged: 1, EnvironmentMatched: true,
		}},
	}
	cases := []struct {
		name string
		mutate func(*MemberValueCacheRetentionReport)
	}{
		{
			name: "negative aggregate counter",
			mutate: func(report *MemberValueCacheRetentionReport) { report.PreviousValues = -1 },
		},
		{
			name: "negative candidate counter",
			mutate: func(report *MemberValueCacheRetentionReport) { report.CandidateReports[0].Merged = -1 },
		},
		{
			name: "candidate count mismatch",
			mutate: func(report *MemberValueCacheRetentionReport) { report.CandidatesExamined++ },
		},
		{
			name: "candidate depth mismatch",
			mutate: func(report *MemberValueCacheRetentionReport) { report.CandidateReports[0].Depth = 1 },
		},
		{
			name: "aggregate environment match mismatch",
			mutate: func(report *MemberValueCacheRetentionReport) { report.EnvironmentMatched = false },
		},
		{
			name: "aggregate merged mismatch",
			mutate: func(report *MemberValueCacheRetentionReport) { report.Retained = 0 },
		},
		{
			name: "candidate categories exceed previous",
			mutate: func(report *MemberValueCacheRetentionReport) { report.CandidateReports[0].MissingCurrent++ },
		},
		{
			name: "merged without environment match",
			mutate: func(report *MemberValueCacheRetentionReport) { report.CandidateReports[0].EnvironmentMatched = false },
		},
		{
			name: "environment rejected despite match",
			mutate: func(report *MemberValueCacheRetentionReport) {
				report.CandidateReports[0].EnvironmentRejected = 1
				report.EnvironmentRejected = 1
			},
		},
		{
			name: "aggregate environment rejection mismatch",
			mutate: func(report *MemberValueCacheRetentionReport) { report.EnvironmentRejected = 1 },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			report := valid
			report.CandidateReports = append([]MemberValueCacheCandidateReport(nil), valid.CandidateReports...)
			tc.mutate(&report)
			if err := report.Validate(); err == nil {
				t.Fatal("Validate() succeeded for inconsistent report")
			}
		})
	}
}

func TestMemberValueCacheRetentionReportValidateAcceptsZeroAndEmptyCandidates(t *testing.T) {
	if err := (MemberValueCacheRetentionReport{}).Validate(); err != nil {
		t.Fatalf("zero-value report validation: %v", err)
	}
	emptyDirect := MemberValueCacheRetentionReport{PreviousValues: 0}
	if err := emptyDirect.Validate(); err != nil {
		t.Fatalf("empty direct report validation: %v", err)
	}
	emptyCandidates := MemberValueCacheRetentionReport{
		CandidatesExamined: 2,
		CandidateReports: []MemberValueCacheCandidateReport{
			{Revision: 2, Depth: 0, EnvironmentMatched: true},
			{Revision: 1, Depth: 1, EnvironmentMatched: true},
		},
	}
	if err := emptyCandidates.Validate(); err != nil {
		t.Fatalf("all-empty candidate report validation: %v", err)
	}
}

func TestIncrementalSessionAcceptsAllEmptyAncestorCacheReports(t *testing.T) {
	environment := NewEnvironment(nil)
	program := parseSessionProgram(t, `section Main; shared A = 1;`)
	parent, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	child, _, childReport, err := NewIncrementalEvaluationSessionWithOptions(
		parent, program, environment, 2, EvaluationSessionOptions{MaxCacheHistoryVersions: 2},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := childReport.Validate(); err != nil {
		t.Fatalf("empty child report validation: %v", err)
	}
	grandchild, _, report, err := NewIncrementalEvaluationSessionWithOptions(
		child, program, environment, 3, EvaluationSessionOptions{MaxCacheHistoryVersions: 2},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.CandidateReports) != 2 || report.CandidatesExamined != 2 {
		t.Fatalf("empty ancestor report = %+v; want two empty candidates", report)
	}
	if report.EnvironmentMatched || report.Retained != 0 || report.PreviousValues != 0 {
		t.Fatalf("empty ancestor aggregate = %+v; want no values and no aggregate environment match", report)
	}
	if err := report.Validate(); err != nil {
		t.Fatalf("empty ancestor report validation: %v", err)
	}
	if _, err := grandchild.Evaluate(); err != nil {
		t.Fatalf("grandchild evaluation: %v", err)
	}
}
