package runtime

import (
	"fmt"
	"reflect"
	"testing"
)

var joinOrderFrontierReservationOverlapBenchmarkSink map[string]joinOrderDPState

// joinOrderFrontierReservationOverlapStates creates controlled reservation
// winner overlap. For each equality key, one designated candidate has both
// the greatest NDV and the lowest max-frequency/rows ratio. winnerCount
// controls how many distinct candidates win across all keys.
func joinOrderFrontierReservationOverlapStates(count, keyCount, winnerCount int) []joinOrderDPState {
	if winnerCount < 1 {
		winnerCount = 1
	}
	if winnerCount > keyCount {
		winnerCount = keyCount
	}
	states := make([]joinOrderDPState, count)
	for index := range states {
		state := joinOrderDPState{
			rows:         100000,
			work:         uint64((index*104729)%1000003 + 1),
			order:        []int{index % 31, (index * 7) % 31, (index * 13) % 31},
			distinct:     make(map[string]uint64, keyCount),
			maxFrequency: make(map[string]uint64, keyCount),
		}
		for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
			key := fmt.Sprintf("join-key-%03d", keyIndex)
			winnerIndex := keyIndex % winnerCount
			if index == winnerIndex {
				state.distinct[key] = 4093
				state.maxFrequency[key] = 1
				continue
			}
			// Keep every non-winner strictly below the designated NDV
			// winner and strictly above its skew ratio.
			state.distinct[key] = uint64(1 + (index*3571+keyIndex*7919)%4092)
			state.maxFrequency[key] = 5000
		}
		states[index] = state
	}
	return states
}

// BenchmarkJoinOrderFrontierReservationWinnerOverlap measures the reservation
// path while varying how many distinct candidates win across the key set.
// One winner means maximal overlap; keyCount winners means no overlap.
func BenchmarkJoinOrderFrontierReservationWinnerOverlap(b *testing.B) {
	for _, count := range []int{256, 1024, 4096} {
		for _, keyCount := range []int{4, 32, 128} {
			for _, requestedWinners := range []int{1, 4, 16, 64} {
				winnerCount := requestedWinners
				if winnerCount > keyCount {
					winnerCount = keyCount
				}
				states := joinOrderFrontierReservationOverlapStates(count, keyCount, winnerCount)
				for _, workspaceMode := range []string{"reused", "none"} {
					name := fmt.Sprintf("states_%04d/keys_%03d/winners_%03d/%s",
						count, keyCount, winnerCount, workspaceMode)
					b.Run(name, func(b *testing.B) {
						source := joinOrderFrontierCandidateSource{states: states}
						if workspaceMode == "reused" {
							source.workspace = new(joinOrderSignatureWorkspace)
						}
						b.ReportAllocs()
						b.ResetTimer()
						for iteration := 0; iteration < b.N; iteration++ {
							joinOrderFrontierReservationOverlapBenchmarkSink =
								retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
									source, 64, true, nil,
								)
						}
					})
				}
			}
		}
	}
}

func TestJoinOrderFrontierReservationOverlapFixtureControlsWinnerCount(t *testing.T) {
	const candidateCount = 256
	const keyCount = 32
	for _, winnerCount := range []int{1, 4, 16, 32} {
		states := joinOrderFrontierReservationOverlapStates(candidateCount, keyCount, winnerCount)
		uniqueWinners := make(map[int]struct{}, winnerCount)
		for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
			key := fmt.Sprintf("join-key-%03d", keyIndex)
			wantWinner := keyIndex % winnerCount
			highestNDVWinner := 0
			leastSkewWinner := 0
			for candidateIndex := 1; candidateIndex < len(states); candidateIndex++ {
				if states[candidateIndex].distinct[key] > states[highestNDVWinner].distinct[key] {
					highestNDVWinner = candidateIndex
				}
				if compareJoinOrderSkewRatio(
					states[candidateIndex].maxFrequency[key],
					states[candidateIndex].distinct[key],
					states[candidateIndex].rows,
					states[leastSkewWinner].maxFrequency[key],
					states[leastSkewWinner].distinct[key],
					states[leastSkewWinner].rows,
				) < 0 {
					leastSkewWinner = candidateIndex
				}
			}
			if highestNDVWinner != wantWinner || leastSkewWinner != wantWinner {
				t.Fatalf("winnerCount=%d key=%s: NDV winner=%d skew winner=%d, want=%d",
					winnerCount, key, highestNDVWinner, leastSkewWinner, wantWinner)
			}
			uniqueWinners[wantWinner] = struct{}{}
		}
		if len(uniqueWinners) != winnerCount {
			t.Fatalf("winnerCount=%d produced %d distinct winners", winnerCount, len(uniqueWinners))
		}
	}
}

func TestJoinOrderFrontierReservationOverlapFixtureCoversBenchmarkMatrix(t *testing.T) {
	const candidateCount = 256
	for _, keyCount := range []int{4, 32, 128} {
		for _, requestedWinners := range []int{1, 4, 16, 64} {
			winnerCount := requestedWinners
			if winnerCount > keyCount {
				winnerCount = keyCount
			}
			states := joinOrderFrontierReservationOverlapStates(candidateCount, keyCount, requestedWinners)
			uniqueWinners := make(map[int]struct{}, winnerCount)
			for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
				key := fmt.Sprintf("join-key-%03d", keyIndex)
				wantWinner := keyIndex % winnerCount
				ndvWinner, skewWinner := 0, 0
				for candidateIndex := 1; candidateIndex < len(states); candidateIndex++ {
					candidate, current := states[candidateIndex], states[ndvWinner]
					if candidate.distinct[key] > current.distinct[key] {
						ndvWinner = candidateIndex
					}
					candidate, current = states[candidateIndex], states[skewWinner]
					if compareJoinOrderSkewRatio(
						candidate.maxFrequency[key], candidate.distinct[key], candidate.rows,
						current.maxFrequency[key], current.distinct[key], current.rows,
					) < 0 {
						skewWinner = candidateIndex
					}
				}
				if ndvWinner != wantWinner || skewWinner != wantWinner {
					t.Fatalf("keys=%d requestedWinners=%d key=%s: NDV winner=%d skew winner=%d, want=%d",
						keyCount, requestedWinners, key, ndvWinner, skewWinner, wantWinner)
				}
				uniqueWinners[wantWinner] = struct{}{}
			}
			if len(uniqueWinners) != winnerCount {
				t.Fatalf("keys=%d requestedWinners=%d: got %d distinct winners, want %d",
					keyCount, requestedWinners, len(uniqueWinners), winnerCount)
			}
		}
	}
}

func TestJoinOrderFrontierReservationOverlapMatchesReference(t *testing.T) {
	const candidateCount = 128
	for _, keyCount := range []int{4, 32, 128} {
		for _, requestedWinners := range []int{1, 4, 16, 64} {
			states := joinOrderFrontierReservationOverlapStates(candidateCount, keyCount, requestedWinners)
			ranked := make([]joinOrderDPRankedState, len(states))
			for index, state := range states {
				ranked[index] = joinOrderDPRankedState{
					signature: joinOrderStateSignature(state),
					state:     state,
				}
			}
			for _, capacity := range []int{8, 64} {
				for _, reserveBaseline := range []bool{false, true} {
					want := referenceJoinOrderReservation(ranked, capacity, reserveBaseline, nil)
					for _, workspaceMode := range []string{"reused", "none"} {
						source := joinOrderFrontierCandidateSource{states: states}
						if workspaceMode == "reused" {
							source.workspace = new(joinOrderSignatureWorkspace)
						}
						got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
							source, capacity, reserveBaseline, nil,
						)
						if !reflect.DeepEqual(got, want) {
							t.Fatalf("keys=%d requestedWinners=%d capacity=%d baseline=%t workspace=%s: optimized reservation differs from reference",
								keyCount, requestedWinners, capacity, reserveBaseline, workspaceMode)
						}
					}
				}
			}
		}
	}
}

