package runtime

import (
	"fmt"
	"testing"
)

func BenchmarkMemberValueCacheRetentionReportValidate(b *testing.B) {
	const valuesPerCandidate = 1000
	for _, candidates := range []int{1, 8, 32} {
		b.Run(fmt.Sprintf("candidates_%d", candidates), func(b *testing.B) {
			report := MemberValueCacheRetentionReport{
				PreviousValues: candidates * valuesPerCandidate,
				Retained: valuesPerCandidate,
				CandidatesExamined: candidates,
				CandidateReports: make([]MemberValueCacheCandidateReport, candidates),
			}
			for index := range report.CandidateReports {
				report.CandidateReports[index] = MemberValueCacheCandidateReport{
					Revision: uint64(candidates - index),
					Depth: index,
					PreviousValues: valuesPerCandidate,
					Retained: valuesPerCandidate,
					EnvironmentMatched: true,
				}
			}
			report.CandidateReports[0].Merged = valuesPerCandidate
			b.ReportAllocs()
			b.ResetTimer()
			for index := 0; index < b.N; index++ {
				if err := report.Validate(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
