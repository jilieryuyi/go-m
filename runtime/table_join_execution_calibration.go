package runtime

import (
	"fmt"
	"sort"
	"time"
)

// JoinExecutionCalibration summarizes independent executions of one exact
// optimizer plan. MedianRowsAfterStep is a robust per-stage observation;
// samples are never merged across plan fingerprints or repeated execution IDs.
type JoinExecutionCalibration struct {
	PlanID string
	SampleCount int
	// TimestampedSampleCount counts samples with a caller-supplied observation time.
	// It remains meaningful when the timestamp window is incomplete.
	TimestampedSampleCount int
	ExecutionIDs []string
	MedianRowsAfterStep []uint64
	MinRowsAfterStep []uint64
	MaxRowsAfterStep []uint64
	// Timestamp bounds are populated only when every contributing sample has
	// a non-zero observation timestamp.
	OldestObservedAt time.Time
	LatestObservedAt time.Time
}

// CalibrateJoinExecutionFeedback builds a detached calibration from successful
// execution feedback snapshots. Every sample must identify a distinct execution
// of the same plan and contain exactly the same number of stages.
func CalibrateJoinExecutionFeedback(samples []JoinExecutionFeedback) (JoinExecutionCalibration, error) {
	if len(samples) == 0 {
		return JoinExecutionCalibration{}, fmt.Errorf("Join execution calibration requires at least one sample")
	}
	planID := samples[0].PlanID
	if planID == "" {
		return JoinExecutionCalibration{}, fmt.Errorf("Join execution calibration requires a non-empty plan ID")
	}
	stageCount := len(samples[0].ActualRowsAfterStep)
	if stageCount == 0 {
		return JoinExecutionCalibration{}, fmt.Errorf("Join execution calibration requires at least one observed stage")
	}

	seen := make(map[string]struct{}, len(samples))
	ids := make([]string, 0, len(samples))
	values := make([][]uint64, stageCount)
	allTimestamped := true
	timestampedSampleCount := 0
	var oldestObservedAt, latestObservedAt time.Time
	for stage := range values {
		values[stage] = make([]uint64, 0, len(samples))
	}
	for sampleIndex, sample := range samples {
		if sample.PlanID != planID {
			return JoinExecutionCalibration{}, fmt.Errorf("Join execution calibration sample %d belongs to plan %q; expected %q", sampleIndex, sample.PlanID, planID)
		}
		if sample.ExecutionID == "" {
			return JoinExecutionCalibration{}, fmt.Errorf("Join execution calibration sample %d has no execution ID", sampleIndex)
		}
		if _, exists := seen[sample.ExecutionID]; exists {
			return JoinExecutionCalibration{}, fmt.Errorf("Join execution calibration repeats execution ID %q", sample.ExecutionID)
		}
		seen[sample.ExecutionID] = struct{}{}
		if len(sample.ActualRowsAfterStep) != stageCount {
			return JoinExecutionCalibration{}, fmt.Errorf("Join execution calibration sample %d has %d stages; expected %d", sampleIndex, len(sample.ActualRowsAfterStep), stageCount)
		}
		ids = append(ids, sample.ExecutionID)
		if sample.ObservedAt.IsZero() {
			allTimestamped = false
		} else {
			timestampedSampleCount++
			if oldestObservedAt.IsZero() || sample.ObservedAt.Before(oldestObservedAt) { oldestObservedAt = sample.ObservedAt }
			if latestObservedAt.IsZero() || sample.ObservedAt.After(latestObservedAt) { latestObservedAt = sample.ObservedAt }
		}
		for stage, rows := range sample.ActualRowsAfterStep {
			values[stage] = append(values[stage], rows)
		}
	}

	// Sort execution IDs for deterministic serialized diagnostics. The values
	// are independently sorted per stage below; no caller-owned slices mutate.
	sort.Strings(ids)
	calibration := JoinExecutionCalibration{
		PlanID: planID,
		SampleCount: len(samples),
		ExecutionIDs: ids,
		TimestampedSampleCount: timestampedSampleCount,
		MedianRowsAfterStep: make([]uint64, stageCount),
		MinRowsAfterStep: make([]uint64, stageCount),
		MaxRowsAfterStep: make([]uint64, stageCount),
	}
	if allTimestamped {
		calibration.OldestObservedAt = oldestObservedAt
		calibration.LatestObservedAt = latestObservedAt
	}
	for stage := range values {
		sort.Slice(values[stage], func(i, j int) bool { return values[stage][i] < values[stage][j] })
		ordered := values[stage]
		calibration.MinRowsAfterStep[stage] = ordered[0]
		calibration.MaxRowsAfterStep[stage] = ordered[len(ordered)-1]
		middle := len(ordered) / 2
		if len(ordered)%2 == 1 {
			calibration.MedianRowsAfterStep[stage] = ordered[middle]
		} else {
			// Use a difference-based midpoint to avoid uint64 addition overflow.
			lower, upper := ordered[middle-1], ordered[middle]
			calibration.MedianRowsAfterStep[stage] = lower + (upper-lower)/2
		}
	}
	return calibration, nil
}
