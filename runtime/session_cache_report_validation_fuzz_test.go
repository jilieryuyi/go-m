package runtime

import "testing"

func validCacheRetentionReportForFuzz() MemberValueCacheRetentionReport {
	return MemberValueCacheRetentionReport{
		PreviousValues: 6,
		Retained: 2,
		Invalidated: 1,
		MissingCurrent: 2,
		EnvironmentRejected: 1,
		EnvironmentMatched: true,
		CandidatesExamined: 2,
		CandidateReports: []MemberValueCacheCandidateReport{
			{
				Revision: 4, Depth: 0, PreviousValues: 3,
				Retained: 2, Invalidated: 1, Merged: 2,
				EnvironmentMatched: true,
			},
			{
				Revision: 3, Depth: 1, PreviousValues: 3,
				Retained: 1, MissingCurrent: 2,
				EnvironmentRejected: 1,
			},
		},
	}
}

func FuzzMemberValueCacheRetentionReportValidation(f *testing.F) {
	for mode := byte(0); mode < 13; mode++ {
		f.Add(mode, byte(1))
	}
	f.Fuzz(func(t *testing.T, mode, delta byte) {
		report := validCacheRetentionReportForFuzz()
		if err := report.Validate(); err != nil {
			t.Fatalf("valid seed report rejected: %v", err)
		}
		increment := int(delta%7) + 1
		switch mode % 13 {
		case 0:
			report.CandidatesExamined += increment
		case 1:
			report.CandidateReports[1].Depth += increment
		case 2:
			report.PreviousValues += increment
		case 3:
			report.Retained += increment
		case 4:
			report.Invalidated += increment
		case 5:
			report.EnvironmentRejected += increment
		case 6:
			report.CandidateReports[0].Merged += increment
		case 7:
			report.CandidateReports[1].EnvironmentMatched = true
		case 8:
			report.CandidateReports[1].EnvironmentRejected = 0
		case 9:
			report.CandidateReports[0].Retained += increment
		case 10:
			report.EnvironmentMatched = false
		case 11:
			report.CandidateReports[0].PreviousValues += increment
		case 12:
			report.PreviousValues = -increment
		}
		if err := report.Validate(); err == nil {
			t.Fatalf("validator accepted corrupted report (mode=%d delta=%d): %+v", mode, delta, report)
		}
	})
}
