package runtime

import (
	"fmt"
	"math/bits"
	"slices"
	"sync"
	"time"
)

// joinOrderAccuracyObservation keeps each stage's identity and measured error
// together, avoiding parallel temporary slices during Observe preparation.
type joinOrderAccuracyObservation struct {
	fingerprint  string
	errorPercent uint64
}

// JoinOrderAccuracyTracker retains a bounded rolling window of per-stage
// cardinality-estimation errors. It is process-local and dependency-free;
// callers may snapshot its detached summaries for diagnostics or persistence.
type JoinOrderAccuracyTracker struct {
	mu                   sync.RWMutex
	maxSamples           int
	maxStageFingerprints int
	stages               map[string][]uint64
	stageSampleHeads     map[string]int
	stageOrder           []string
	executionIDs         map[string]struct{}
	executionOrder       []string
	executionOrderHead   int
	stageOrderHead       int
}

// NewJoinOrderAccuracyTracker creates a tracker with a bounded number of
// distinct executions. A positive bound is required to cap retained memory.
func NewJoinOrderAccuracyTracker(maxSamples int) (*JoinOrderAccuracyTracker, error) {
	if maxSamples <= 0 {
		return nil, fmt.Errorf("Join accuracy tracker requires a positive sample capacity")
	}
	maxInt := int(^uint(0) >> 1)
	if maxSamples > maxInt/16 {
		return nil, fmt.Errorf("Join accuracy tracker sample capacity is too large")
	}
	return &JoinOrderAccuracyTracker{
		maxSamples:           maxSamples,
		maxStageFingerprints: maxSamples * 16,
		stages:               make(map[string][]uint64),
		stageSampleHeads:     make(map[string]int),
		executionIDs:         make(map[string]struct{}),
	}, nil
}

// Observe records one clean execution against the exact plan that produced it.
// The caller supplies the plan identity; execution IDs are deduplicated within
// the bounded rolling window. Each stage is keyed by the full statistics-aware
// stage fingerprint, so statistics drift naturally starts a new history.
func (tracker *JoinOrderAccuracyTracker) Observe(
	expectedPlanID string,
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	plan JoinOrderPlan,
	feedback JoinExecutionFeedback,
) error {
	if tracker == nil {
		return fmt.Errorf("Join accuracy tracker is nil")
	}
	if expectedPlanID == "" || feedback.PlanID != expectedPlanID {
		return fmt.Errorf("Join accuracy observation plan identity mismatch")
	}
	if feedback.ExecutionID == "" {
		return fmt.Errorf("Join accuracy observation requires a distinct execution ID")
	}
	if len(plan.RelationOrder) < 2 ||
		len(plan.RelationOrder) != len(plan.EstimatedRowsAfterStep)+1 ||
		len(feedback.ActualRowsAfterStep) != len(plan.EstimatedRowsAfterStep) {
		return fmt.Errorf("Join accuracy observation stage shape does not match the optimizer plan")
	}
	observations := make([]joinOrderAccuracyObservation, len(plan.EstimatedRowsAfterStep))
	for stage, estimated := range plan.EstimatedRowsAfterStep {
		fingerprint, err := joinOrderStageFingerprint(relations, predicates, plan.RelationOrder[:stage+2])
		if err != nil {
			return fmt.Errorf("Join accuracy stage %d fingerprint: %w", stage+1, err)
		}
		observations[stage] = joinOrderAccuracyObservation{
			fingerprint: fingerprint,
			errorPercent: joinOrderAccuracyErrorPercent(estimated, feedback.ActualRowsAfterStep[stage]),
		}
	}

	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	if _, exists := tracker.executionIDs[feedback.ExecutionID]; exists {
		return fmt.Errorf("Join accuracy tracker repeats execution ID %q", feedback.ExecutionID)
	}
	var expired string
	tracker.executionOrder, expired = pushJoinAccuracyOrder(
		tracker.executionOrder, &tracker.executionOrderHead,
		feedback.ExecutionID, tracker.maxSamples,
	)
	if expired != "" {
		delete(tracker.executionIDs, expired)
	}
	tracker.executionIDs[feedback.ExecutionID] = struct{}{}
	for _, observation := range observations {
		fingerprint := observation.fingerprint
		if _, exists := tracker.stages[fingerprint]; !exists {
			var expired string
			tracker.stageOrder, expired = pushJoinAccuracyOrder(
				tracker.stageOrder, &tracker.stageOrderHead,
				fingerprint, tracker.maxStageFingerprints,
			)
			if expired != "" {
				delete(tracker.stages, expired)
				delete(tracker.stageSampleHeads, expired)
			}
		}
		samples := tracker.stages[fingerprint]
		if len(samples) < tracker.maxSamples {
			samples = append(samples, observation.errorPercent)
		} else {
			head := tracker.stageSampleHeads[fingerprint]
			samples[head] = observation.errorPercent
			head++
			if head == tracker.maxSamples {
				head = 0
			}
			tracker.stageSampleHeads[fingerprint] = head
		}
		tracker.stages[fingerprint] = samples
	}
	return nil
}

// pushJoinAccuracyOrder appends to a bounded FIFO while avoiding a slice
// shift for every eviction. The backing slice is compacted geometrically,
// keeping stale string references and retained capacity bounded.
func pushJoinAccuracyOrder(order []string, head *int, value string, limit int) ([]string, string) {
	var expired string
	if len(order)-*head == limit {
		expired = order[*head]
		order[*head] = ""
		(*head)++
	}
	order = append(order, value)
	if *head >= 1024 || *head*2 >= len(order) {
		copy(order, order[*head:])
		order = order[:len(order)-*head]
		*head = 0
	}
	return order, expired
}

// orderedJoinAccuracySamples returns a detached oldest-to-newest view of a
// per-stage circular sample window. A zero head is the common initial case.
func orderedJoinAccuracySamples(samples []uint64, head int) []uint64 {
	if head == 0 || len(samples) < 2 {
		return append([]uint64(nil), samples...)
	}
	ordered := make([]uint64, 0, len(samples))
	ordered = append(ordered, samples[head:]...)
	ordered = append(ordered, samples[:head]...)
	return ordered
}

// orderedJoinAccuracyStrings returns a detached FIFO view, excluding expired
// entries retained before the queue head.
func orderedJoinAccuracyStrings(order []string, head int) []string {
	return append([]string(nil), order[head:]...)
}

// JoinOrderAccuracySnapshot is a versioned, detached representation of
// tracker state. It contains only bounded counters and stage identities.
var ErrUnsupportedJoinOrderAccuracySnapshotVersion = fmt.Errorf("unsupported Join accuracy snapshot schema version")

const CurrentJoinOrderAccuracySnapshotVersion = 3

type JoinOrderAccuracySnapshot struct {
	Version              int
	Generation           uint64
	IntegritySHA256      string
	MaxSamples           int
	MaxStageFingerprints int
	StageSamples         map[string][]uint64
	StageOrder           []string
	ExecutionOrder       []string
}

// Export returns a deep copy suitable for durable storage or transfer.
func (tracker *JoinOrderAccuracyTracker) Export() (JoinOrderAccuracySnapshot, error) {
	if tracker == nil {
		return JoinOrderAccuracySnapshot{}, fmt.Errorf("Join accuracy tracker is nil")
	}
	tracker.mu.RLock()
	defer tracker.mu.RUnlock()
	snapshot := JoinOrderAccuracySnapshot{
		Version: CurrentJoinOrderAccuracySnapshotVersion,
		MaxSamples: tracker.maxSamples,
		MaxStageFingerprints: tracker.maxStageFingerprints,
		StageSamples: make(map[string][]uint64, len(tracker.stages)),
		StageOrder: orderedJoinAccuracyStrings(tracker.stageOrder, tracker.stageOrderHead),
		ExecutionOrder: orderedJoinAccuracyStrings(tracker.executionOrder, tracker.executionOrderHead),
	}
	for fingerprint, samples := range tracker.stages {
		snapshot.StageSamples[fingerprint] = orderedJoinAccuracySamples(samples, tracker.stageSampleHeads[fingerprint])
	}
	return snapshot, nil
}

// RestoreJoinOrderAccuracyTracker validates and restores a detached snapshot.
func RestoreJoinOrderAccuracyTracker(snapshot JoinOrderAccuracySnapshot) (*JoinOrderAccuracyTracker, error) {
	if snapshot.Version != CurrentJoinOrderAccuracySnapshotVersion {
		return nil, fmt.Errorf("%w: got %d, current %d", ErrUnsupportedJoinOrderAccuracySnapshotVersion, snapshot.Version, CurrentJoinOrderAccuracySnapshotVersion)
	}
	if snapshot.MaxSamples <= 0 || snapshot.MaxSamples > int(^uint(0)>>1)/16 ||
		snapshot.MaxStageFingerprints != snapshot.MaxSamples*16 {
		return nil, fmt.Errorf("invalid Join accuracy snapshot capacities")
	}
	if len(snapshot.ExecutionOrder) > snapshot.MaxSamples ||
		len(snapshot.StageOrder) > snapshot.MaxStageFingerprints ||
		len(snapshot.StageSamples) != len(snapshot.StageOrder) {
		return nil, fmt.Errorf("Join accuracy snapshot exceeds configured bounds")
	}
	// Stage histories may be explicitly pruned while execution IDs remain
	// retained for deduplication. The inverse is invalid: stage evidence without
	// any recorded execution cannot have been produced by this tracker.
	if len(snapshot.StageOrder) > 0 && len(snapshot.ExecutionOrder) == 0 {
		return nil, fmt.Errorf("Join accuracy snapshot has stage history without execution history")
	}
	tracker, err := NewJoinOrderAccuracyTracker(snapshot.MaxSamples)
	if err != nil {
		return nil, err
	}
	stageSeen := make(map[string]struct{}, len(snapshot.StageOrder))
	for _, fingerprint := range snapshot.StageOrder {
		if fingerprint == "" {
			return nil, fmt.Errorf("Join accuracy snapshot contains an empty stage fingerprint")
		}
		if _, exists := stageSeen[fingerprint]; exists {
			return nil, fmt.Errorf("Join accuracy snapshot repeats stage fingerprint %q", fingerprint)
		}
		stageSeen[fingerprint] = struct{}{}
		samples, exists := snapshot.StageSamples[fingerprint]
		if !exists || len(samples) == 0 || len(samples) > snapshot.MaxSamples {
			return nil, fmt.Errorf("Join accuracy snapshot has invalid samples for stage %q", fingerprint)
		}
		tracker.stages[fingerprint] = append([]uint64(nil), samples...)
		tracker.stageSampleHeads[fingerprint] = 0
	}
	for fingerprint := range snapshot.StageSamples {
		if _, exists := stageSeen[fingerprint]; !exists {
			return nil, fmt.Errorf("Join accuracy snapshot contains unordered stage %q", fingerprint)
		}
	}
	executionSeen := make(map[string]struct{}, len(snapshot.ExecutionOrder))
	for _, executionID := range snapshot.ExecutionOrder {
		if executionID == "" {
			return nil, fmt.Errorf("Join accuracy snapshot contains an empty execution ID")
		}
		if _, exists := executionSeen[executionID]; exists {
			return nil, fmt.Errorf("Join accuracy snapshot repeats execution ID %q", executionID)
		}
		executionSeen[executionID] = struct{}{}
		tracker.executionIDs[executionID] = struct{}{}
	}
	tracker.stageOrder = append([]string(nil), snapshot.StageOrder...)
	tracker.executionOrder = append([]string(nil), snapshot.ExecutionOrder...)
	return tracker, nil
}

// ObserveStats maps a completed execution snapshot's explicit logical Join
// node order to optimizer stages and records its measured cardinalities. The
// caller supplies the observation time because the snapshot itself records
// elapsed duration, not a wall-clock completion timestamp.
func (tracker *JoinOrderAccuracyTracker) ObserveStats(
	expectedPlanID string,
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	plan JoinOrderPlan,
	snapshot TableExecutionStatsSnapshot,
	observedAt time.Time,
) error {
	if observedAt.IsZero() {
		return fmt.Errorf("Join accuracy stats observation requires a non-zero timestamp")
	}
	if snapshot.JoinOrderPlanFingerprint == "" || snapshot.JoinOrderPlanFingerprint != expectedPlanID {
		return fmt.Errorf("Join execution snapshot plan fingerprint does not match expected plan ID")
	}
	if len(snapshot.JoinOrderRelationOrder) != len(plan.RelationOrder) {
		return fmt.Errorf("Join execution snapshot relation order does not match optimizer plan")
	}
	for i, relation := range plan.RelationOrder {
		if snapshot.JoinOrderRelationOrder[i] != relation {
			return fmt.Errorf("Join execution snapshot relation order differs at position %d", i)
		}
	}
	if len(snapshot.JoinOrderJoinNodeIDsInExecutionOrder) != len(plan.EstimatedRowsAfterStep) {
		return fmt.Errorf("Join execution snapshot node mapping does not match optimizer stages")
	}
	feedback, err := JoinExecutionFeedbackFromStatsInPlanOrder(
		expectedPlanID, plan, snapshot, snapshot.JoinOrderJoinNodeIDsInExecutionOrder,
	)
	if err != nil {
		return err
	}
	feedback.ObservedAt = observedAt
	return tracker.Observe(expectedPlanID, relations, predicates, plan, feedback)
}

// joinOrderAccuracyPercentile uses the nearest-rank definition (ceil(p*n)).
// The input must be sorted in ascending order.
func joinOrderAccuracyPercentile(sorted []uint64, percentile int) uint64 {
	if len(sorted) == 0 || percentile <= 0 || percentile > 100 {
		return 0
	}
	// Split the multiplication so percentile*len cannot overflow int
	// for large (but valid) configured rolling windows.
	rank := (len(sorted)/100)*percentile + ((len(sorted)%100)*percentile+99)/100
	return sorted[rank-1]
}

// joinOrderAccuracyErrorPercent computes ceil(abs(estimated-actual)*100/actual)
// without allocating big integers. Overflow saturates at MaxUint64.
func joinOrderAccuracyErrorPercent(estimated, actual uint64) uint64 {
	if actual == 0 {
		if estimated == 0 {
			return 0
		}
		return ^uint64(0)
	}
	difference := estimated
	if actual > estimated {
		difference = actual - estimated
	} else {
		difference = estimated - actual
	}
	hi, lo := bits.Mul64(difference, 100)
	if hi >= actual {
		return ^uint64(0)
	}
	quotient, remainder := bits.Div64(hi, lo, actual)
	if remainder != 0 {
		if quotient == ^uint64(0) {
			return ^uint64(0)
		}
		quotient++
	}
	return quotient
}

// joinOrderAccuracyMeanPercent computes a conservatively rounded-up mean.
// The 128-bit accumulator avoids overflow even when every sample is MaxUint64.
func joinOrderAccuracyMeanPercent(samples []uint64) uint64 {
	if len(samples) == 0 {
		return 0
	}
	var hi, lo uint64
	for _, sample := range samples {
		var carry uint64
		lo, carry = bits.Add64(lo, sample, 0)
		hi += carry
	}
	quotient, remainder := bits.Div64(hi, lo, uint64(len(samples)))
	if remainder != 0 && quotient != ^uint64(0) {
		quotient++
	}
	return quotient
}

// Snapshot returns detached mean-error summaries for all retained stage
// fingerprints. Sample slices are copied while holding the read lock; sorting
// and aggregation happen after releasing it so readers do not block writers
// for O(stages * samples log samples) work.
func (tracker *JoinOrderAccuracyTracker) Snapshot() map[string]JoinOrderStageAccuracy {
	if tracker == nil {
		return nil
	}
	tracker.mu.RLock()
	samplesByStage := make(map[string][]uint64, len(tracker.stages))
	for fingerprint, samples := range tracker.stages {
		samplesByStage[fingerprint] = orderedJoinAccuracySamples(samples, tracker.stageSampleHeads[fingerprint])
	}
	tracker.mu.RUnlock()

	out := make(map[string]JoinOrderStageAccuracy, len(samplesByStage))
	for fingerprint, samples := range samplesByStage {
		// samples is already detached from tracker state, so sort it in place
		// instead of allocating a second copy for percentile calculation.
		slices.Sort(samples)
		out[fingerprint] = JoinOrderStageAccuracy{
			SampleCount:              len(samples),
			MeanAbsoluteErrorPercent: joinOrderAccuracyMeanPercent(samples),
			P50AbsoluteErrorPercent:  joinOrderAccuracyPercentile(samples, 50),
			P95AbsoluteErrorPercent:  joinOrderAccuracyPercentile(samples, 95),
			MaxAbsoluteErrorPercent:  samples[len(samples)-1],
		}
	}
	return out
}

// OptimizeInnerJoinOrderWithAccuracyTracker uses automatically accumulated
// stage accuracy evidence while retaining the adaptive optimizer's freshness
// and baseline-regression safeguards.
func OptimizeInnerJoinOrderWithAccuracyTracker(
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	feedback []JoinOrderStageFeedback,
	tracker *JoinOrderAccuracyTracker,
	freshness JoinOrderStageFeedbackPolicy,
	policy JoinOrderAdaptiveFeedbackPolicy,
) (JoinOrderPlan, error) {
	if tracker == nil {
		return JoinOrderPlan{}, fmt.Errorf("adaptive Join optimization requires an accuracy tracker")
	}
	return OptimizeInnerJoinOrderWithAdaptiveFeedback(
		relations, predicates, feedback, tracker.Snapshot(), freshness, policy,
	)
}

 
// RetainStageFingerprints removes stage histories that are not present in the
// caller's active statistics generation. Execution IDs are deliberately kept:
// pruning estimation evidence must not make a previously observed execution
// eligible for ingestion again. The returned count is the number of removed
// stage fingerprints. An empty keep list explicitly clears all stage history.
func (tracker *JoinOrderAccuracyTracker) RetainStageFingerprints(keep []string) (int, error) {
	if tracker == nil {
		return 0, fmt.Errorf("Join accuracy tracker is nil")
	}
	retained := make(map[string]struct{}, len(keep))
	for _, fingerprint := range keep {
		if fingerprint == "" {
			return 0, fmt.Errorf("Join accuracy stage retention contains an empty fingerprint")
		}
		retained[fingerprint] = struct{}{}
	}

	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	removed := 0
	order := make([]string, 0, len(tracker.stageOrder))
	for _, fingerprint := range tracker.stageOrder[tracker.stageOrderHead:] {
		if _, exists := retained[fingerprint]; !exists {
			delete(tracker.stages, fingerprint)
			delete(tracker.stageSampleHeads, fingerprint)
			removed++
			continue
		}
		order = append(order, fingerprint)
	}
	tracker.stageOrder = order
	tracker.stageOrderHead = 0
	return removed, nil
}
