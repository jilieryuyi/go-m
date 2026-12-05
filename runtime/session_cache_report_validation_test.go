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
