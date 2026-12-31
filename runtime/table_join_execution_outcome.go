package runtime

import (
	"fmt"
	"math/big"
	"sort"
)

// JoinExecutionWork is a measured, overflow-checked summary of physical work
// from a completed builder-backed Join execution. CandidatePairs is the
// primary comparison metric; the other counters provide diagnostic context.
type JoinExecutionWork struct {
	CandidatePairs uint64
	BuildRows uint64
	ProbeRows uint64
	RowsOut uint64
	StageCount int
}

// JoinExecutionOutcomeComparison compares two executions of the same logical
// Join workload but different optimizer plans.
type JoinExecutionOutcomeComparison struct {
	BaselinePlanID string
	CandidatePlanID string
	BaselineExecutionID string
	CandidateExecutionID string
	Baseline JoinExecutionWork
	Candidate JoinExecutionWork
	// ChangePercent is the whole-percent change in candidate pairs when defined.
	// Positive means regression; negative means improvement. A zero-work baseline
	// makes a percentage undefined, which is reported explicitly.
	ChangePercent int64
	ChangePercentDefined bool
	Classification string
	Reason string
}

// JoinExecutionWorkFromReport accepts only complete per-node candidate-pair
// observations. Missing telemetry is not treated as zero work.
func JoinExecutionWorkFromReport(report JoinExecutionReport) (JoinExecutionWork, error) {
	if _, err := JoinExecutionFeedbackFromReport(report); err != nil {
		return JoinExecutionWork{}, fmt.Errorf("invalid Join execution report: %w", err)
	}
	work := JoinExecutionWork{StageCount: len(report.Stages)}
	for i, stage := range report.Stages {
		if !stage.Operator.CandidatePairsObserved {
			return JoinExecutionWork{}, fmt.Errorf("Join execution stage %d has no candidate-pair work observation", i+1)
		}
		if err := addJoinWorkCounter(&work.CandidatePairs, stage.Operator.CandidatePairs); err != nil {
			return JoinExecutionWork{}, fmt.Errorf("candidate-pair total: %w", err)
		}
		if err := addJoinWorkCounter(&work.BuildRows, stage.Operator.BuildRows); err != nil {
			return JoinExecutionWork{}, fmt.Errorf("build-row total: %w", err)
		}
		if err := addJoinWorkCounter(&work.ProbeRows, stage.Operator.ProbeRows); err != nil {
			return JoinExecutionWork{}, fmt.Errorf("probe-row total: %w", err)
		}
		if err := addJoinWorkCounter(&work.RowsOut, stage.Operator.RowsOut); err != nil {
			return JoinExecutionWork{}, fmt.Errorf("output-row total: %w", err)
		}
	}
	return work, nil
}

func addJoinWorkCounter(total *uint64, value uint64) error {
	if ^uint64(0)-*total < value {
		return fmt.Errorf("uint64 overflow")
	}
	*total += value
	return nil
}

// CompareJoinExecutionOutcomes compares actual candidate-pair work rather than
// estimated optimizer cost. Reports must describe the same relation and
// predicate sets, but must come from distinct plans and executions.
func CompareJoinExecutionOutcomes(
	baseline JoinExecutionReport,
	candidate JoinExecutionReport,
) (JoinExecutionOutcomeComparison, error) {
	result := JoinExecutionOutcomeComparison{
		BaselinePlanID: baseline.PlanID,
		CandidatePlanID: candidate.PlanID,
		BaselineExecutionID: baseline.ExecutionID,
		CandidateExecutionID: candidate.ExecutionID,
	}
	if baseline.PlanID == "" || candidate.PlanID == "" || baseline.PlanID == candidate.PlanID {
		return result, fmt.Errorf("Join outcome comparison requires two distinct non-empty plan IDs")
	}
	if baseline.ExecutionID == "" || candidate.ExecutionID == "" || baseline.ExecutionID == candidate.ExecutionID {
		return result, fmt.Errorf("Join outcome comparison requires two distinct non-empty execution IDs")
	}
	if err := validateSameJoinWorkload(baseline, candidate); err != nil {
		return result, err
	}
	baselineWork, err := JoinExecutionWorkFromReport(baseline)
	if err != nil { return result, fmt.Errorf("baseline: %w", err) }
	candidateWork, err := JoinExecutionWorkFromReport(candidate)
	if err != nil { return result, fmt.Errorf("candidate: %w", err) }
	result.Baseline, result.Candidate = baselineWork, candidateWork
	if baselineWork.CandidatePairs == 0 {
		if candidateWork.CandidatePairs == 0 {
			result.Classification = "neutral"
			result.Reason = "both executions observed zero candidate pairs"
			return result, nil
		}
		result.Classification = "regression"
		result.Reason = "candidate introduced candidate-pair work from a zero-work baseline"
		return result, nil
	}
	delta := new(big.Int).Sub(
		new(big.Int).SetUint64(candidateWork.CandidatePairs),
		new(big.Int).SetUint64(baselineWork.CandidatePairs),
	)
	absolute := new(big.Int).Mul(new(big.Int).Abs(new(big.Int).Set(delta)), big.NewInt(100))
	divisor := new(big.Int).SetUint64(baselineWork.CandidatePairs)
	quotient, remainder := new(big.Int), new(big.Int)
	quotient.QuoRem(absolute, divisor, remainder)
	// Round regressions up and improvements down so diagnostics never
	// understate added work or overstate saved work.
	if delta.Sign() > 0 && remainder.Sign() > 0 {
		quotient.Add(quotient, big.NewInt(1))
	}
	absolute = quotient
	if !absolute.IsInt64() {
		return result, fmt.Errorf("Join outcome percentage change exceeds int64")
	}
	change := absolute.Int64()
	if delta.Sign() < 0 { change = -change }
	result.ChangePercent = change
	result.ChangePercentDefined = true
	switch {
	case delta.Sign() < 0:
		result.Classification = "improvement"
		result.Reason = "candidate execution used fewer measured candidate pairs"
	case delta.Sign() > 0:
		result.Classification = "regression"
		result.Reason = "candidate execution used more measured candidate pairs"
	default:
		result.Classification = "neutral"
		result.Reason = "candidate execution used the same measured candidate pairs"
	}
	return result, nil
}

func validateSameJoinWorkload(left, right JoinExecutionReport) error {
	if len(left.RelationOrder) != len(right.RelationOrder) || len(left.Stages) != len(right.Stages) {
		return fmt.Errorf("Join outcome reports describe different workload dimensions")
	}
	leftRelations := append([]int(nil), left.RelationOrder...)
	rightRelations := append([]int(nil), right.RelationOrder...)
	for _, order := range [][]int{leftRelations, rightRelations} {
		seen := make(map[int]struct{}, len(order))
		for _, relation := range order {
			if relation < 0 {
				return fmt.Errorf("Join outcome report contains a negative relation index")
			}
			if _, exists := seen[relation]; exists {
				return fmt.Errorf("Join outcome report repeats relation index %d", relation)
			}
			seen[relation] = struct{}{}
		}
	}
	sort.Ints(leftRelations)
	sort.Ints(rightRelations)
	for i := range leftRelations {
		if leftRelations[i] != rightRelations[i] {
			return fmt.Errorf("Join outcome reports describe different relation sets")
		}
	}
	predicateSet := func(report JoinExecutionReport) (map[int]struct{}, error) {
		set := make(map[int]struct{})
		for stageIndex, stage := range report.Stages {
			for _, predicate := range stage.PredicateIndexes {
				if predicate < 0 {
					return nil, fmt.Errorf("Join outcome stage %d has a negative predicate index", stageIndex+1)
				}
				if _, exists := set[predicate]; exists {
					return nil, fmt.Errorf("Join outcome report repeats predicate index %d", predicate)
				}
				set[predicate] = struct{}{}
			}
		}
		return set, nil
	}
	leftPredicates, err := predicateSet(left)
	if err != nil { return err }
	rightPredicates, err := predicateSet(right)
	if err != nil { return err }
	if len(leftPredicates) != len(rightPredicates) {
		return fmt.Errorf("Join outcome reports describe different predicate sets")
	}
	for predicate := range leftPredicates {
		if _, exists := rightPredicates[predicate]; !exists {
			return fmt.Errorf("Join outcome reports describe different predicate sets")
		}
	}
	return nil
}


// JoinExecutionOutcomePolicy defines when measured execution work is strong
// enough to keep an adaptive candidate. A zero minimum-improvement threshold
// accepts neutral outcomes; regression tolerance is always explicit.
type JoinExecutionOutcomePolicy struct {
	MaxRegressionPercent uint64
	MinImprovementPercent uint64
}

// JoinExecutionOutcomeDecision turns a measured comparison into an explicit
// keep-or-rollback recommendation. It does not mutate the optimizer or store.
type JoinExecutionOutcomeDecision struct {
	AcceptCandidate bool
	RollbackToBaseline bool
	Reason string
}

// DecideJoinExecutionOutcome applies conservative, caller-configured outcome
// thresholds. Undefined percentage comparisons fail closed when candidate
// work is non-zero and the baseline work is zero.
func DecideJoinExecutionOutcome(
	comparison JoinExecutionOutcomeComparison,
	policy JoinExecutionOutcomePolicy,
) (JoinExecutionOutcomeDecision, error) {
	if policy.MaxRegressionPercent > 10000 || policy.MinImprovementPercent > 10000 {
		return JoinExecutionOutcomeDecision{}, fmt.Errorf("Join execution outcome thresholds cannot exceed 10000 percent")
	}
	decision := JoinExecutionOutcomeDecision{AcceptCandidate: true}
	if comparison.Classification == "" {
		return JoinExecutionOutcomeDecision{}, fmt.Errorf("Join execution outcome comparison has no classification")
	}
	if !comparison.ChangePercentDefined {
		if comparison.ChangePercent != 0 {
			return JoinExecutionOutcomeDecision{}, fmt.Errorf("undefined Join outcome percentage must have a zero numeric value")
		}
		if comparison.Classification == "regression" {
			decision.AcceptCandidate = false
			decision.RollbackToBaseline = true
			decision.Reason = "candidate increased measured work from a zero-work baseline; percentage tolerance is undefined"
			return decision, nil
		}
		if comparison.Classification != "neutral" {
			return JoinExecutionOutcomeDecision{}, fmt.Errorf("undefined Join outcome percentage has unsupported classification %q", comparison.Classification)
		}
		decision.Reason = "both plans have equal zero measured candidate-pair work"
		return decision, nil
	}
	switch comparison.Classification {
	case "improvement":
		if comparison.ChangePercent >= 0 || comparison.ChangePercent == -1<<63 {
			return JoinExecutionOutcomeDecision{}, fmt.Errorf("Join improvement must carry a representable negative percentage")
		}
		improvement := uint64(-comparison.ChangePercent)
		if improvement < policy.MinImprovementPercent {
			decision.AcceptCandidate = false
			decision.RollbackToBaseline = true
			decision.Reason = fmt.Sprintf("measured improvement %d%% is below required %d%%", improvement, policy.MinImprovementPercent)
			return decision, nil
		}
		decision.Reason = "measured candidate-pair work improvement meets the configured threshold"
	case "regression":
		if comparison.ChangePercent <= 0 {
			return JoinExecutionOutcomeDecision{}, fmt.Errorf("Join regression must carry a positive percentage")
		}
		if uint64(comparison.ChangePercent) > policy.MaxRegressionPercent {
			decision.AcceptCandidate = false
			decision.RollbackToBaseline = true
			decision.Reason = fmt.Sprintf("measured regression %d%% exceeds allowed %d%%", comparison.ChangePercent, policy.MaxRegressionPercent)
			return decision, nil
		}
		decision.Reason = "measured regression remains within the configured tolerance"
	case "neutral":
		if comparison.ChangePercent != 0 {
			return JoinExecutionOutcomeDecision{}, fmt.Errorf("neutral Join outcome must have zero percentage change")
		}
		decision.Reason = "measured candidate-pair work is unchanged"
	default:
		return JoinExecutionOutcomeDecision{}, fmt.Errorf("unknown Join execution outcome classification %q", comparison.Classification)
	}
	return decision, nil
}
