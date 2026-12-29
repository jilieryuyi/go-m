package runtime

import (
	"fmt"
	"math/big"
	"sort"
	"time"
)

// JoinOrderStageFeedbackDiagnosticStatus describes how one feedback item
// relates to a specific candidate plan under the freshness application policy.
type JoinOrderStageFeedbackDiagnosticStatus string

const (
	JoinFeedbackDiagnosticApplied JoinOrderStageFeedbackDiagnosticStatus = "applied"
	JoinFeedbackDiagnosticDecayed JoinOrderStageFeedbackDiagnosticStatus = "decayed"
	JoinFeedbackDiagnosticUnmatched JoinOrderStageFeedbackDiagnosticStatus = "unmatched"
	JoinFeedbackDiagnosticExpired JoinOrderStageFeedbackDiagnosticStatus = "expired"
	JoinFeedbackDiagnosticUnknownTime JoinOrderStageFeedbackDiagnosticStatus = "unknown-time"
	JoinFeedbackDiagnosticFutureTime JoinOrderStageFeedbackDiagnosticStatus = "future-time"
	JoinFeedbackDiagnosticZeroWeight JoinOrderStageFeedbackDiagnosticStatus = "zero-weight"
)

// JoinOrderStageFeedbackDiagnostic explains the application decision for one
// evidence item. EffectiveWeightPercent is zero unless the item is applicable.
type JoinOrderStageFeedbackDiagnostic struct {
	StageFingerprint string
	Status JoinOrderStageFeedbackDiagnosticStatus
	OriginalWeightPercent uint64
	EffectiveWeightPercent uint64
	// OptimizerWeightPercent is the post-accuracy confidence weight. It is
	// populated by repository-backed orchestration after historical accuracy
	// has been evaluated; standalone freshness diagnostics leave it at zero.
	OptimizerWeightPercent uint64
	RejectedByAccuracy bool
	Age time.Duration
	MatchedPlanStage int
}

// JoinOrderStageFeedbackDiagnosticSummary counts each mutually exclusive
// outcome. Matched includes applied, decayed, expired, unknown-time,
// future-time, and zero-weight items.
type JoinOrderStageFeedbackDiagnosticSummary struct {
	Total int
	Matched int
	Applied int
	Decayed int
	Unmatched int
	Expired int
	UnknownTime int
	FutureTime int
	ZeroWeight int
}

// DiagnoseJoinOrderStageFeedbackForPlan projects feedback onto one explicit
// plan. It mirrors the freshness decay contract without running the optimizer
// or changing plan selection. Results are sorted by fingerprint.
func DiagnoseJoinOrderStageFeedbackForPlan(
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	plan JoinOrderPlan,
	feedback []JoinOrderStageFeedback,
	policy JoinOrderStageFeedbackPolicy,
) ([]JoinOrderStageFeedbackDiagnostic, JoinOrderStageFeedbackDiagnosticSummary, error) {
	if policy.Now.IsZero() {
		return nil, JoinOrderStageFeedbackDiagnosticSummary{}, fmt.Errorf("Join feedback diagnostic policy requires an explicit current time")
	}
	if policy.MaxAge <= 0 {
		return nil, JoinOrderStageFeedbackDiagnosticSummary{}, fmt.Errorf("Join feedback diagnostic maximum age must be positive")
	}
	if len(relations) < 2 || len(plan.RelationOrder) != len(relations) {
		return nil, JoinOrderStageFeedbackDiagnosticSummary{}, fmt.Errorf("Join feedback diagnostic plan relation count mismatch")
	}
	matchedStages := make(map[string]int, len(plan.RelationOrder)-1)
	for stage := 0; stage < len(plan.RelationOrder)-1; stage++ {
		fingerprint, err := joinOrderStageFingerprint(relations, predicates, plan.RelationOrder[:stage+2])
		if err != nil {
			return nil, JoinOrderStageFeedbackDiagnosticSummary{}, fmt.Errorf("fingerprint plan stage %d: %w", stage, err)
		}
		matchedStages[fingerprint] = stage
	}

	seen := make(map[string]struct{}, len(feedback))
	diagnostics := make([]JoinOrderStageFeedbackDiagnostic, 0, len(feedback))
	summary := JoinOrderStageFeedbackDiagnosticSummary{Total: len(feedback)}
	for index, item := range feedback {
		if item.StageFingerprint == "" || item.SampleCount <= 0 || item.WeightPercent > 100 {
			return nil, JoinOrderStageFeedbackDiagnosticSummary{}, fmt.Errorf("invalid Join feedback at index %d", index)
		}
		if _, exists := seen[item.StageFingerprint]; exists {
			return nil, JoinOrderStageFeedbackDiagnosticSummary{}, fmt.Errorf("duplicate Join feedback fingerprint %q", item.StageFingerprint)
		}
		seen[item.StageFingerprint] = struct{}{}
		entry := JoinOrderStageFeedbackDiagnostic{
			StageFingerprint: item.StageFingerprint,
			OriginalWeightPercent: item.WeightPercent,
			MatchedPlanStage: -1,
			Status: JoinFeedbackDiagnosticUnmatched,
		}
		stage, matched := matchedStages[item.StageFingerprint]
		if matched {
			entry.MatchedPlanStage = stage
			summary.Matched++
			switch {
			case item.ObservedAt.IsZero():
				entry.Status = JoinFeedbackDiagnosticUnknownTime
				summary.UnknownTime++
			case item.ObservedAt.After(policy.Now):
				entry.Status = JoinFeedbackDiagnosticFutureTime
				summary.FutureTime++
			default:
				entry.Age = policy.Now.Sub(item.ObservedAt)
				if entry.Age >= policy.MaxAge {
					entry.Status = JoinFeedbackDiagnosticExpired
					summary.Expired++
				} else {
					remaining := policy.MaxAge - entry.Age
					weight := new(big.Int).Mul(new(big.Int).SetUint64(item.WeightPercent), big.NewInt(int64(remaining)))
					weight.Quo(weight, big.NewInt(int64(policy.MaxAge)))
					if !weight.IsUint64() {
						return nil, JoinOrderStageFeedbackDiagnosticSummary{}, fmt.Errorf("Join feedback diagnostic weight overflow")
					}
					entry.EffectiveWeightPercent = weight.Uint64()
					switch {
					case entry.EffectiveWeightPercent == 0:
						entry.Status = JoinFeedbackDiagnosticZeroWeight
						summary.ZeroWeight++
					case entry.EffectiveWeightPercent < item.WeightPercent:
						entry.Status = JoinFeedbackDiagnosticDecayed
						summary.Decayed++
					default:
						entry.Status = JoinFeedbackDiagnosticApplied
						summary.Applied++
					}
				}
			}
		} else {
			summary.Unmatched++
		}
		diagnostics = append(diagnostics, entry)
	}
	sort.Slice(diagnostics, func(i, j int) bool {
		return diagnostics[i].StageFingerprint < diagnostics[j].StageFingerprint
	})
	return diagnostics, summary, nil
}
