package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"math/big"
	"slices"
	"time"
)

// JoinOrderStageFeedback is a cardinality observation scoped to one exact
// ordered prefix of a Join graph. WeightPercent bounds its influence on DP.
type JoinOrderStageFeedback struct {
	StageFingerprint string
	SampleCount int
	ObservedRows uint64
	WeightPercent uint64
	// ObservedAt is the oldest contributing sample timestamp. This conservative bound
	// prevents a recent sample from making older aggregate evidence look fresh. A zero value is deliberately treated as unknown.
	ObservedAt time.Time
	// Provenance fields retain the source calibration after stage projection.
	SourcePlanID string
	TimestampedSampleCount int
	LatestObservedAt time.Time
	RelativeSpreadPercent uint64
	MedianRelativeErrorPercent uint64
	CalibrationPolicy JoinExecutionCalibrationPolicy
	CalibrationReason string
}

// JoinOrderStageFeedbackPolicy bounds the lifetime of historical evidence.
// Weight decays linearly to zero at MaxAge; Now is injected for deterministic
// planning and testing rather than read from a global clock.
type JoinOrderStageFeedbackPolicy struct {
	Now time.Time
	MaxAge time.Duration
}

type joinOrderStageRelationIdentity struct {
	Name string
	Rows uint64
	DistinctKeys map[string]uint64
	MaxKeyFrequency map[string]uint64
	KeyFrequencyHistogram map[string][]uint64
	KeyFrequencyByValue map[string]map[string]uint64
}

type joinOrderStagePredicateIdentity struct {
	Index int
	LeftRelation int
	RightRelation int
	LeftKeys []string
	RightKeys []string
	ResidualSelectivityNumerator uint64
	ResidualSelectivityDenominator uint64
	ResidualKeyFrequencyByValue map[string]uint64
}

// joinOrderStageHashWriter streams one JSON record into a hash while
// retaining the final byte. json.Encoder.Encode appends a newline; finishRecord
// validates and discards that delimiter so the hashed bytes match json.Marshal.
type joinOrderStageHashWriter struct {
	target hash.Hash
	last byte
	hasLast bool
	oneByte [1]byte
}

func (w *joinOrderStageHashWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if w.hasLast {
		w.oneByte[0] = w.last
		if _, err := w.target.Write(w.oneByte[:]); err != nil {
			return 0, err
		}
	}
	if len(p) > 1 {
		if _, err := w.target.Write(p[:len(p)-1]); err != nil {
			return 0, err
		}
	}
	w.last = p[len(p)-1]
	w.hasLast = true
	return len(p), nil
}

func (w *joinOrderStageHashWriter) finishRecord() error {
	if !w.hasLast || w.last != '\n' {
		return fmt.Errorf("JSON encoder did not terminate the Join stage record with a newline")
	}
	w.hasLast = false
	return nil
}

// joinOrderStageFingerprint identifies a logical prefix, not merely its
// ordinal. Relation order and every predicate whose endpoints are in the
// prefix participate, so feedback from a different join shape cannot match.
func joinOrderStageFingerprint(relations []JoinOrderRelation, predicates []JoinOrderPredicate, order []int) (string, error) {
	if len(order) < 2 {
		return "", fmt.Errorf("Join stage fingerprint requires at least two relations")
	}
	position := make([]int, len(relations))
	for i := range position { position[i] = -1 }
	stageRelations := make([]joinOrderStageRelationIdentity, len(order))
	for ordinal, relationIndex := range order {
		if relationIndex < 0 || relationIndex >= len(relations) {
			return "", fmt.Errorf("Join stage fingerprint relation index %d is out of range", relationIndex)
		}
		if position[relationIndex] >= 0 {
			return "", fmt.Errorf("Join stage fingerprint repeats relation index %d", relationIndex)
		}
		position[relationIndex] = ordinal
		relation := relations[relationIndex]
		if relation.Name == "" {
			return "", fmt.Errorf("Join stage fingerprint relation %d has an empty name", relationIndex)
		}
		histograms := make(map[string][]uint64, len(relation.KeyFrequencyHistogram))
		for key, buckets := range relation.KeyFrequencyHistogram {
			canonical := append([]uint64(nil), buckets...)
			slices.Sort(canonical)
			histograms[key] = canonical
		}
		stageRelations[ordinal] = joinOrderStageRelationIdentity{
			Name: relation.Name, Rows: relation.Rows,
			DistinctKeys: cloneJoinDistinct(relation.DistinctKeys),
			MaxKeyFrequency: cloneJoinDistinct(relation.MaxKeyFrequency),
			KeyFrequencyHistogram: histograms,
			KeyFrequencyByValue: cloneJoinValueFrequencies(relation.KeyFrequencyByValue),
		}
	}
	identities := make([]joinOrderStagePredicateIdentity, 0)
	for index, predicate := range predicates {
		if predicate.LeftRelation < 0 || predicate.LeftRelation >= len(relations) ||
			predicate.RightRelation < 0 || predicate.RightRelation >= len(relations) {
			return "", fmt.Errorf("Join stage fingerprint predicate %d has an invalid relation index", index)
		}
		if position[predicate.LeftRelation] < 0 || position[predicate.RightRelation] < 0 {
			continue
		}
		leftKeys, rightKeys, valid := joinOrderPredicateKeys(predicate)
		if !valid {
			return "", fmt.Errorf("Join stage fingerprint predicate %d has invalid keys", index)
		}
		identities = append(identities, joinOrderStagePredicateIdentity{
			Index: index,
			LeftRelation: predicate.LeftRelation,
			RightRelation: predicate.RightRelation,
			LeftKeys: append([]string(nil), leftKeys...),
			RightKeys: append([]string(nil), rightKeys...),
			ResidualSelectivityNumerator: predicate.ResidualSelectivityNumerator,
			ResidualSelectivityDenominator: predicate.ResidualSelectivityDenominator,
			ResidualKeyFrequencyByValue: cloneJoinDistinct(predicate.ResidualKeyFrequencyByValue),
		})
	}
	if len(identities) == 0 {
		return "", fmt.Errorf("Join stage fingerprint has no predicate within its relation prefix")
	}
	payload := struct {
		Relations []joinOrderStageRelationIdentity
		Predicates []joinOrderStagePredicateIdentity
	}{Relations: stageRelations, Predicates: identities}
	encoded, err := json.Marshal(payload)
	if err != nil { return "", fmt.Errorf("marshal Join stage identity: %w", err) }
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// joinOrderStageFingerprints computes every ordered-prefix fingerprint while
// preparing each relation's statistics identity only once. The resulting JSON
// payload for each stage is byte-for-byte equivalent to
// joinOrderStageFingerprint; only invariant cloning and histogram sorting are
// hoisted out of the per-stage loop.
func joinOrderStageFingerprints(
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	order []int,
) ([]string, error) {
	if len(order) < 2 {
		// A zero- or one-relation plan has no Join stages and therefore no
		// stage fingerprints. Match the legacy per-stage loop's empty result.
		return []string{}, nil
	}
	position := make([]int, len(relations))
	for i := range position {
		position[i] = -1
	}
	identitiesByRelation := make([]joinOrderStageRelationIdentity, len(relations))
	for ordinal, relationIndex := range order {
		if relationIndex < 0 || relationIndex >= len(relations) {
			return nil, fmt.Errorf("Join stage fingerprint relation index %d is out of range", relationIndex)
		}
		if position[relationIndex] >= 0 {
			return nil, fmt.Errorf("Join stage fingerprint repeats relation index %d", relationIndex)
		}
		position[relationIndex] = ordinal
		relation := relations[relationIndex]
		if relation.Name == "" {
			return nil, fmt.Errorf("Join stage fingerprint relation %d has an empty name", relationIndex)
		}
		histograms := make(map[string][]uint64, len(relation.KeyFrequencyHistogram))
		for key, buckets := range relation.KeyFrequencyHistogram {
			canonical := append([]uint64(nil), buckets...)
			slices.Sort(canonical)
			histograms[key] = canonical
		}
		// These maps are borrowed read-only for the duration of this call.
		// The payload is encoded synchronously before the function returns, so
		// cloning map entries here only adds allocation and copy work.
		identitiesByRelation[relationIndex] = joinOrderStageRelationIdentity{
			Name: relation.Name,
			Rows: relation.Rows,
			DistinctKeys: relation.DistinctKeys,
			MaxKeyFrequency: relation.MaxKeyFrequency,
			KeyFrequencyHistogram: histograms,
			KeyFrequencyByValue: relation.KeyFrequencyByValue,
		}
	}

	predicateIdentities := make([]joinOrderStagePredicateIdentity, len(predicates))
	predicateIncluded := make([]bool, len(predicates))
	for index, predicate := range predicates {
		if predicate.LeftRelation < 0 || predicate.LeftRelation >= len(relations) ||
			predicate.RightRelation < 0 || predicate.RightRelation >= len(relations) {
			return nil, fmt.Errorf("Join stage fingerprint predicate %d has an invalid relation index", index)
		}
		if position[predicate.LeftRelation] < 0 || position[predicate.RightRelation] < 0 {
			continue
		}
		leftKeys, rightKeys, valid := joinOrderPredicateKeys(predicate)
		if !valid {
			return nil, fmt.Errorf("Join stage fingerprint predicate %d has invalid keys", index)
		}
		predicateIdentities[index] = joinOrderStagePredicateIdentity{
			Index: index,
			LeftRelation: predicate.LeftRelation,
			RightRelation: predicate.RightRelation,
			LeftKeys: append([]string(nil), leftKeys...),
			RightKeys: append([]string(nil), rightKeys...),
			ResidualSelectivityNumerator: predicate.ResidualSelectivityNumerator,
			ResidualSelectivityDenominator: predicate.ResidualSelectivityDenominator,
			// Borrow the residual map read-only until synchronous encoding ends.
			ResidualKeyFrequencyByValue: predicate.ResidualKeyFrequencyByValue,
		}
		predicateIncluded[index] = true
	}

	// Bucket eligible predicate indexes by the last relation position needed
	// by each predicate. Indexes in each bucket are naturally source-ordered.
	predicateIndexesByLastPosition := make([][]int, len(order))
	for index, predicate := range predicates {
		if !predicateIncluded[index] {
			continue
		}
		lastPosition := position[predicate.LeftRelation]
		if rightPosition := position[predicate.RightRelation]; rightPosition > lastPosition {
			lastPosition = rightPosition
		}
		predicateIndexesByLastPosition[lastPosition] = append(
			predicateIndexesByLastPosition[lastPosition], index,
		)
	}

	fingerprints := make([]string, 0, len(order)-1)
	// The encoder consumes these slices synchronously. Reuse their backing
	// arrays across stages instead of allocating two new slices per prefix.
	stagePredicates := make([]joinOrderStagePredicateIdentity, 0, len(predicates))
	stageRelations := make([]joinOrderStageRelationIdentity, 0, len(order))
	stageHash := sha256.New()
	hashWriter := &joinOrderStageHashWriter{target: stageHash}
	stageEncoder := json.NewEncoder(hashWriter)
	activePredicateIndexes := append(
		make([]int, 0, len(predicates)), predicateIndexesByLastPosition[0]...,
	)
	nextPredicateIndexes := make([]int, 0, len(predicates))
	for end := 1; end < len(order); end++ {
		// Merge newly eligible indexes into the active source-ordered set.
		// This avoids rescanning predicates that belong to later prefixes.
		newIndexes := predicateIndexesByLastPosition[end]
		nextPredicateIndexes = nextPredicateIndexes[:0]
		activeIndex, newIndex := 0, 0
		for activeIndex < len(activePredicateIndexes) && newIndex < len(newIndexes) {
			if activePredicateIndexes[activeIndex] < newIndexes[newIndex] {
				nextPredicateIndexes = append(nextPredicateIndexes, activePredicateIndexes[activeIndex])
				activeIndex++
			} else {
				nextPredicateIndexes = append(nextPredicateIndexes, newIndexes[newIndex])
				newIndex++
			}
		}
		nextPredicateIndexes = append(nextPredicateIndexes, activePredicateIndexes[activeIndex:]...)
		nextPredicateIndexes = append(nextPredicateIndexes, newIndexes[newIndex:]...)
		activePredicateIndexes, nextPredicateIndexes = nextPredicateIndexes, activePredicateIndexes

		stagePredicates = stagePredicates[:0]
		for _, index := range activePredicateIndexes {
			stagePredicates = append(stagePredicates, predicateIdentities[index])
		}
		if len(stagePredicates) == 0 {
			return nil, fmt.Errorf("Join stage fingerprint has no predicate within its relation prefix")
		}
		stageRelations = stageRelations[:0]
		for ordinal := 0; ordinal <= end; ordinal++ {
			stageRelations = append(stageRelations, identitiesByRelation[order[ordinal]])
		}
		payload := struct {
			Relations []joinOrderStageRelationIdentity
			Predicates []joinOrderStagePredicateIdentity
		}{Relations: stageRelations, Predicates: stagePredicates}
		stageHash.Reset()
		if err := stageEncoder.Encode(payload); err != nil {
			return nil, fmt.Errorf("encode Join stage identity: %w", err)
		}
		if err := hashWriter.finishRecord(); err != nil {
			return nil, err
		}
		var sum [sha256.Size]byte
		digest := stageHash.Sum(sum[:0])
		fingerprints = append(fingerprints, hex.EncodeToString(digest))
	}
	return fingerprints, nil
}

// JoinOrderStageFeedbackFromCalibration translates an accepted plan-level
// calibration into stage identities that can be reused only by matching DP
// prefixes. expectedPlanID must be the exact identity used to collect samples.
func JoinOrderStageFeedbackFromCalibration(
	expectedPlanID string,
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	plan JoinOrderPlan,
	calibration JoinExecutionCalibration,
	assessmentPolicy JoinExecutionCalibrationPolicy,
	applicationPolicy JoinExecutionCalibrationApplicationPolicy,
) ([]JoinOrderStageFeedback, JoinExecutionCalibrationAssessment, error) {
	blended, assessment, err := BlendJoinExecutionCalibration(
		expectedPlanID, plan, calibration, assessmentPolicy, applicationPolicy,
	)
	if err != nil { return nil, JoinExecutionCalibrationAssessment{}, err }
	if !assessment.Accepted { return nil, assessment, nil }
	if len(plan.RelationOrder) != len(relations) || len(calibration.MedianRowsAfterStep) != len(relations)-1 {
		return nil, JoinExecutionCalibrationAssessment{}, fmt.Errorf("Join calibration stage count does not match relation order")
	}
	fingerprints, fingerprintErr := joinOrderStageFingerprints(relations, predicates, plan.RelationOrder)
	if fingerprintErr != nil {
		return nil, JoinExecutionCalibrationAssessment{}, fingerprintErr
	}
	feedback := make([]JoinOrderStageFeedback, len(calibration.MedianRowsAfterStep))
	for stage := range feedback {
		feedback[stage] = JoinOrderStageFeedback{
			StageFingerprint: fingerprints[stage],
			SampleCount: calibration.SampleCount,
			ObservedRows: calibration.MedianRowsAfterStep[stage],
			WeightPercent: blended.ObservedWeightPercent,
			ObservedAt: calibration.OldestObservedAt,
			SourcePlanID: assessment.Provenance.PlanID,
			TimestampedSampleCount: assessment.Provenance.TimestampedSampleCount,
			LatestObservedAt: assessment.Provenance.LatestObservedAt,
			RelativeSpreadPercent: assessment.RelativeSpreadPercent[stage],
			MedianRelativeErrorPercent: assessment.MedianRelativeErrorPercent[stage],
			CalibrationPolicy: assessment.Policy,
			CalibrationReason: assessment.Reason,
		}
	}
	return feedback, assessment, nil
}

// OptimizeInnerJoinOrderWithFreshExecutionFeedback applies only non-expired,
// timestamped stage observations. Unknown timestamps and expired observations
// are ignored; future timestamps are rejected because they indicate a clock or
// provenance error. Weight decays linearly from WeightPercent to zero at MaxAge.
func OptimizeInnerJoinOrderWithFreshExecutionFeedback(
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	feedback []JoinOrderStageFeedback,
	policy JoinOrderStageFeedbackPolicy,
) (JoinOrderPlan, error) {
	if policy.Now.IsZero() {
		return JoinOrderPlan{}, fmt.Errorf("fresh Join feedback policy requires an explicit current time")
	}
	if policy.MaxAge <= 0 {
		return JoinOrderPlan{}, fmt.Errorf("fresh Join feedback policy maximum age must be positive")
	}
	seen := make(map[string]struct{}, len(feedback))
	fresh := make([]JoinOrderStageFeedback, 0, len(feedback))
	for index, item := range feedback {
		if item.StageFingerprint == "" || item.SampleCount <= 0 || item.WeightPercent > 100 {
			return JoinOrderPlan{}, fmt.Errorf("invalid Join stage feedback at index %d", index)
		}
		if _, exists := seen[item.StageFingerprint]; exists {
			return JoinOrderPlan{}, fmt.Errorf("Join stage feedback repeats fingerprint %q", item.StageFingerprint)
		}
		seen[item.StageFingerprint] = struct{}{}
		if item.ObservedAt.IsZero() {
			continue
		}
		if item.ObservedAt.After(policy.Now) {
			return JoinOrderPlan{}, fmt.Errorf("Join stage feedback timestamp is in the future")
		}
		age := policy.Now.Sub(item.ObservedAt)
		if age >= policy.MaxAge {
			continue
		}
		remaining := policy.MaxAge - age
		weight := new(big.Int).Mul(new(big.Int).SetUint64(item.WeightPercent), big.NewInt(int64(remaining)))
		weight.Quo(weight, big.NewInt(int64(policy.MaxAge)))
		if !weight.IsUint64() {
			return JoinOrderPlan{}, fmt.Errorf("Join stage feedback decayed weight overflow")
		}
		item.WeightPercent = weight.Uint64()
		if item.WeightPercent == 0 {
			continue
		}
		fresh = append(fresh, item)
	}
	return OptimizeInnerJoinOrderWithExecutionFeedback(relations, predicates, fresh)
}

// blendJoinCardinalityRows computes a weighted average without overflowing
// uint64. The caller validates WeightPercent is at most 100.
func blendJoinCardinalityRows(estimated, observed, weightPercent uint64) uint64 {
	if weightPercent == 0 { return estimated }
	if weightPercent >= 100 { return observed }
	numerator := new(big.Int).Mul(new(big.Int).SetUint64(estimated), new(big.Int).SetUint64(100-weightPercent))
	numerator.Add(numerator, new(big.Int).Mul(new(big.Int).SetUint64(observed), new(big.Int).SetUint64(weightPercent)))
	numerator.Quo(numerator, big.NewInt(100))
	if !numerator.IsUint64() { return ^uint64(0) }
	return numerator.Uint64()
}

// cloneJoinDistinct copies a join frequency map so stage fingerprints and
// callers cannot observe later mutations of the optimizer's cached maps.
func cloneJoinDistinct(src map[string]uint64) map[string]uint64 {
	if src == nil { return nil }
	dst := make(map[string]uint64, len(src))
	for key, value := range src { dst[key] = value }
	return dst
}

// cloneJoinValueFrequencies copies the nested per-key value distributions.
func cloneJoinValueFrequencies(src map[string]map[string]uint64) map[string]map[string]uint64 {
	if src == nil { return nil }
	dst := make(map[string]map[string]uint64, len(src))
	for key, buckets := range src {
		copied := make(map[string]uint64, len(buckets))
		for value, count := range buckets { copied[value] = count }
		dst[key] = copied
	}
	return dst
}