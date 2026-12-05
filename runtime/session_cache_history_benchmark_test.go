package runtime

import "testing"

func BenchmarkEvaluationSessionCachedHistoryFootprints(b *testing.B) {
	const members = 512
	program := benchmarkSessionProgram(b, members)
	environment := NewEnvironment(nil)
	session, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil {
		b.Fatal(err)
	}
	forceBenchmarkMembers(b, session, members)
	for revision := uint64(2); revision <= 10; revision++ {
		session, _, _, err = NewIncrementalEvaluationSessionWithOptions(session, program, environment, revision, EvaluationSessionOptions{MaxCacheHistoryVersions: 8})
		if err != nil {
			b.Fatal(err)
		}
		forceBenchmarkMembers(b, session, members)
	}
	b.Run("CacheHistory", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_ = session.CacheHistory()
		}
	})
	b.Run("Stats", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_ = session.Stats()
		}
	})
}
