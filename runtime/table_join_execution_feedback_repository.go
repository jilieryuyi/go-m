package runtime

import (
	"fmt"
	"time"
)

// JoinExecutionFeedbackRepository is the persistence boundary used by
// execution-report ingestion and optimizer calibration. Implementations must
// preserve plan-scoped execution identity, idempotent identical writes,
// conflicting-identity rejection, and detached snapshots.
type JoinExecutionFeedbackRepository interface {
	Add(JoinExecutionFeedback) (bool, error)
	AddBatch([]JoinExecutionFeedback) (int, error)
	Snapshot(planID string) ([]JoinExecutionFeedback, error)
	Retain(planID string, policy JoinExecutionFeedbackRetentionPolicy) (JoinExecutionFeedbackRetentionResult, error)
	Count(planID string) (int, error)
	Delete(planID, executionID string) (bool, error)
	ClearPlan(planID string) (int, error)
	Stats() JoinExecutionFeedbackStoreStats
}

// Compile-time contract: the in-memory implementation satisfies the repository.
var _ JoinExecutionFeedbackRepository = (*JoinExecutionFeedbackStore)(nil)

// RecordJoinExecutionReport validates a completed execution report, attaches
// the caller's observation timestamp, and persists it through the repository.
// Timestamp provenance is supplied by the caller and is never inferred here.
func RecordJoinExecutionReport(
	repository JoinExecutionFeedbackRepository,
	report JoinExecutionReport,
	observedAt time.Time,
) (bool, error) {
	if repository == nil {
		return false, fmt.Errorf("Join execution feedback repository is nil")
	}
	feedback, err := JoinExecutionFeedbackFromReport(report)
	if err != nil {
		return false, err
	}
	feedback.ObservedAt = observedAt
	return repository.Add(feedback)
}

// CalibrateJoinExecutionFeedbackRepository applies the bounded retention
// policy through the repository, then calibrates only the detached retained
// evidence. The returned retention result makes exclusions observable.
func CalibrateJoinExecutionFeedbackRepository(
	repository JoinExecutionFeedbackRepository,
	planID string,
	policy JoinExecutionFeedbackRetentionPolicy,
) (JoinExecutionCalibration, JoinExecutionFeedbackRetentionResult, error) {
	if repository == nil {
		return JoinExecutionCalibration{}, JoinExecutionFeedbackRetentionResult{}, fmt.Errorf("Join execution feedback repository is nil")
	}
	retained, err := repository.Retain(planID, policy)
	if err != nil {
		return JoinExecutionCalibration{}, JoinExecutionFeedbackRetentionResult{}, err
	}
	if len(retained.Retained) == 0 {
		return JoinExecutionCalibration{}, retained, fmt.Errorf("Join feedback repository has no retained samples for plan %q", planID)
	}
	calibration, err := CalibrateJoinExecutionFeedback(retained.Retained)
	if err != nil {
		return JoinExecutionCalibration{}, retained, err
	}
	return calibration, retained, nil
}
