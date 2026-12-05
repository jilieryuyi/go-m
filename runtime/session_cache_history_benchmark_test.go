package runtime

import (\n\t"fmt"\n\t"testing"\n)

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


// BenchmarkIncrementalSessionBoundedHistoryConstruction measures the
// allocation and construction cost of projecting a populated parent cache
// while retaining different prefixes of an existing ancestor chain.
func BenchmarkIncrementalSessionBoundedHistoryConstruction(b *testing.B) {
	const members = 128
	program := benchmarkSessionProgram(b, members)
	environment := NewEnvironment(nil)
	parent, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil {
		b.Fatal(err)
	}
	forceBenchmarkMembers(b, parent, members)
	for revision := uint64(2); revision <= 9; revision++ {
		parent, _, _, err = NewIncrementalEvaluationSessionWithOptions(
			parent, program, environment, revision,
			EvaluationSessionOptions{MaxCacheHistoryVersions: 8},
		)
		if err != nil {
			b.Fatal(err)
		}
		forceBenchmarkMembers(b, parent, members)
	}

	for _, limit := range []int{0, 1, 8} {
		b.Run(fmt.Sprintf("HistoryLimit-%d", limit), func(b *testing.B) {
			options := EvaluationSessionOptions{MaxCacheHistoryVersions: limit}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, _, _, err := NewIncrementalEvaluationSessionWithOptions(
					parent, program, environment, uint64(i+10), options,
				); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
