package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"
)

// JoinAdaptiveDecisionJournalPolicy requires repeated measured improvement
// before switching the incumbent plan and optionally enforces a post-switch
// cooldown. All time is caller-supplied for deterministic replay.
type JoinAdaptiveDecisionJournalPolicy struct {
	OutcomePolicy JoinExecutionOutcomePolicy
	MinConsecutiveWins int
	Cooldown time.Duration
	MaxHistory int
}

// JoinAdaptiveDecisionRecord is an immutable audit entry for one challenger
// execution. It preserves the exact plan/execution identities and the
// measured outcome used by the hysteresis decision.
type JoinAdaptiveDecisionRecord struct {
	WorkloadID string
	Sequence uint64
	ObservedAt time.Time
	IncumbentPlanID string
	CandidatePlanID string
	IncumbentExecutionID string
	CandidateExecutionID string
	Comparison JoinExecutionOutcomeComparison
	OutcomeDecision JoinExecutionOutcomeDecision
	Accepted bool
	Switched bool
	ConsecutiveWins int
	Reason string
}

// JoinAdaptiveDecisionJournal is a concurrency-safe in-memory incumbent and
// decision history, partitioned by a canonical logical workload fingerprint.
// The zero value is ready for use.
type JoinAdaptiveDecisionJournal struct {
	mu sync.RWMutex
	byWorkload map[string]*joinAdaptiveDecisionState
}

type joinAdaptiveDecisionState struct {
	incumbentPlanID string
	lastSwitchAt time.Time
	lastObservedAt time.Time
	pendingCandidateID string
	consecutiveWins int
	nextSequence uint64
	history []JoinAdaptiveDecisionRecord
}

func joinExecutionWorkloadFingerprint(report JoinExecutionReport) (string, error) {
	if report.PlanID == "" || report.ExecutionID == "" {
		return "", fmt.Errorf("Join workload fingerprint requires plan and execution identities")
	}
	if len(report.RelationOrder) < 2 || len(report.Stages) != len(report.RelationOrder)-1 {
		return "", fmt.Errorf("Join workload fingerprint requires a complete multi-stage report")
	}
	relations := append([]int(nil), report.RelationOrder...)
	seenRelations := make(map[int]struct{}, len(relations))
	for _, relation := range relations {
		if relation < 0 {
			return "", fmt.Errorf("Join workload fingerprint contains a negative relation index")
		}
		if _, exists := seenRelations[relation]; exists {
			return "", fmt.Errorf("Join workload fingerprint repeats relation index %d", relation)
		}
		seenRelations[relation] = struct{}{}
	}
	sort.Ints(relations)
	predicates := make([]int, 0)
	seenPredicates := make(map[int]struct{})
	for stageIndex, stage := range report.Stages {
		if stage.Ordinal != stageIndex+1 || stage.RelationIndex < 0 ||
			stage.RelationIndex != report.RelationOrder[stageIndex+1] {
			return "", fmt.Errorf("Join workload fingerprint has invalid stage metadata at %d", stageIndex+1)
		}
		for _, predicate := range stage.PredicateIndexes {
			if predicate < 0 {
				return "", fmt.Errorf("Join workload fingerprint has a negative predicate index")
			}
			if _, exists := seenPredicates[predicate]; exists {
				return "", fmt.Errorf("Join workload fingerprint repeats predicate index %d", predicate)
			}
			seenPredicates[predicate] = struct{}{}
			predicates = append(predicates, predicate)
		}
	}
	sort.Ints(predicates)
	if len(predicates) == 0 {
		return "", fmt.Errorf("Join workload fingerprint has no predicates")
	}
	payload := struct {
		Relations []int
		Predicates []int
	}{Relations: relations, Predicates: predicates}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal Join workload identity: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// Observe compares one completed challenger execution with the current
// incumbent. The first call establishes the baseline plan; subsequent calls
// must execute that incumbent as the comparison baseline. A candidate is
// promoted only after the configured number of consecutive measured wins.
func (journal *JoinAdaptiveDecisionJournal) Observe(
	incumbent JoinExecutionReport,
	candidate JoinExecutionReport,
	observedAt time.Time,
	policy JoinAdaptiveDecisionJournalPolicy,
) (JoinAdaptiveDecisionRecord, error) {
	return journal.observe(incumbent, candidate, observedAt, policy, nil)
}

// ObserveAndPersist records the decision through the repository before
// mutating in-memory incumbent state. Repository failure leaves the journal
// unchanged and safe to retry with the same execution evidence.
func (journal *JoinAdaptiveDecisionJournal) ObserveAndPersist(
	incumbent JoinExecutionReport,
	candidate JoinExecutionReport,
	observedAt time.Time,
	policy JoinAdaptiveDecisionJournalPolicy,
	repository JoinAdaptiveDecisionRepository,
) (JoinAdaptiveDecisionRecord, error) {
	if repository == nil {
		return JoinAdaptiveDecisionRecord{}, fmt.Errorf("Join adaptive decision repository is nil")
	}
	return journal.observe(incumbent, candidate, observedAt, policy, repository.Append)
}

func (journal *JoinAdaptiveDecisionJournal) observe(
	incumbent JoinExecutionReport,
	candidate JoinExecutionReport,
	observedAt time.Time,
	policy JoinAdaptiveDecisionJournalPolicy,
	persist func(JoinAdaptiveDecisionRecord) error,
) (JoinAdaptiveDecisionRecord, error) {
	if journal == nil {
		return JoinAdaptiveDecisionRecord{}, fmt.Errorf("Join adaptive decision journal is nil")
	}
	if observedAt.IsZero() {
		return JoinAdaptiveDecisionRecord{}, fmt.Errorf("Join adaptive decision requires an explicit observation time")
	}
	if policy.MinConsecutiveWins < 1 {
		return JoinAdaptiveDecisionRecord{}, fmt.Errorf("Join adaptive decision requires at least one consecutive win")
	}
	if policy.Cooldown < 0 || policy.MaxHistory < 0 {
		return JoinAdaptiveDecisionRecord{}, fmt.Errorf("Join adaptive decision cooldown and history limit cannot be negative")
	}
	workloadID, err := joinExecutionWorkloadFingerprint(incumbent)
	if err != nil { return JoinAdaptiveDecisionRecord{}, fmt.Errorf("incumbent workload: %w", err) }
	candidateWorkloadID, err := joinExecutionWorkloadFingerprint(candidate)
	if err != nil { return JoinAdaptiveDecisionRecord{}, fmt.Errorf("candidate workload: %w", err) }
	if workloadID != candidateWorkloadID {
		return JoinAdaptiveDecisionRecord{}, fmt.Errorf("Join adaptive decision reports describe different workloads")
	}
	comparison, err := CompareJoinExecutionOutcomes(incumbent, candidate)
	if err != nil { return JoinAdaptiveDecisionRecord{}, err }
	outcome, err := DecideJoinExecutionOutcome(comparison, policy.OutcomePolicy)
	if err != nil { return JoinAdaptiveDecisionRecord{}, err }

	journal.mu.Lock()
	defer journal.mu.Unlock()
	if journal.byWorkload == nil {
		journal.byWorkload = make(map[string]*joinAdaptiveDecisionState)
	}
	state := journal.byWorkload[workloadID]
	if state == nil {
		state = &joinAdaptiveDecisionState{incumbentPlanID: incumbent.PlanID}
		journal.byWorkload[workloadID] = state
	}
	if state.incumbentPlanID != incumbent.PlanID {
		return JoinAdaptiveDecisionRecord{}, fmt.Errorf("Join decision baseline %q is not current incumbent %q", incumbent.PlanID, state.incumbentPlanID)
	}
	if state.lastObservedAt.After(observedAt) {
		return JoinAdaptiveDecisionRecord{}, fmt.Errorf("Join decision observation time is older than the latest recorded observation")
	}
	for _, previous := range state.history {
		if previous.CandidatePlanID == candidate.PlanID &&
			previous.CandidateExecutionID == candidate.ExecutionID {
			return JoinAdaptiveDecisionRecord{}, fmt.Errorf("Join candidate execution %q for plan %q was already journaled", candidate.ExecutionID, candidate.PlanID)
		}
	}

	record := JoinAdaptiveDecisionRecord{
		WorkloadID: workloadID,
		Sequence: state.nextSequence + 1,
		ObservedAt: observedAt,
		IncumbentPlanID: incumbent.PlanID,
		CandidatePlanID: candidate.PlanID,
		IncumbentExecutionID: incumbent.ExecutionID,
		CandidateExecutionID: candidate.ExecutionID,
		Comparison: comparison,
		OutcomeDecision: outcome,
	}
	if !outcome.AcceptCandidate {
		state.pendingCandidateID = ""
		state.consecutiveWins = 0
		record.Reason = "candidate rejected by measured outcome policy: " + outcome.Reason
	} else if comparison.Classification != "improvement" {
		state.pendingCandidateID = ""
		state.consecutiveWins = 0
		record.Reason = "candidate did not demonstrate a measured improvement; incumbent retained"
	} else {
		if state.pendingCandidateID == candidate.PlanID {
			state.consecutiveWins++
		} else {
			state.pendingCandidateID = candidate.PlanID
			state.consecutiveWins = 1
		}
		record.ConsecutiveWins = state.consecutiveWins
		if state.consecutiveWins < policy.MinConsecutiveWins {
			record.Reason = fmt.Sprintf("candidate improvement requires %d consecutive wins; observed %d", policy.MinConsecutiveWins, state.consecutiveWins)
		} else if !state.lastSwitchAt.IsZero() && observedAt.Sub(state.lastSwitchAt) < policy.Cooldown {
			record.Reason = "candidate improvement confirmed but plan-switch cooldown is active"
		} else {
			record.Accepted = true
			record.Switched = true
			record.Reason = "candidate promoted after consecutive measured improvements"
			state.incumbentPlanID = candidate.PlanID
			state.lastSwitchAt = observedAt
			state.pendingCandidateID = ""
			state.consecutiveWins = 0
		}
	}
	if persist != nil {
		if err := persist(record); err != nil {
			return JoinAdaptiveDecisionRecord{}, fmt.Errorf("persist Join adaptive decision: %w", err)
		}
	}
	state.nextSequence = record.Sequence
	state.lastObservedAt = observedAt
	state.history = append(state.history, record)
	if policy.MaxHistory > 0 && len(state.history) > policy.MaxHistory {
		state.history = append([]JoinAdaptiveDecisionRecord(nil), state.history[len(state.history)-policy.MaxHistory:]...)
	}
	return record, nil
}

// Snapshot returns a detached audit history in decision order.
func (journal *JoinAdaptiveDecisionJournal) Snapshot(workloadID string) ([]JoinAdaptiveDecisionRecord, error) {
	if journal == nil || workloadID == "" {
		return nil, fmt.Errorf("Join adaptive decision snapshot requires a journal and workload ID")
	}
	journal.mu.RLock()
	state := journal.byWorkload[workloadID]
	if state == nil {
		journal.mu.RUnlock()
		return []JoinAdaptiveDecisionRecord{}, nil
	}
	history := append([]JoinAdaptiveDecisionRecord(nil), state.history...)
	journal.mu.RUnlock()
	return history, nil
}

// Incumbent returns the currently selected plan for a workload, if one has
// been established by the first Observe call.
func (journal *JoinAdaptiveDecisionJournal) Incumbent(workloadID string) (string, bool, error) {
	if journal == nil || workloadID == "" {
		return "", false, fmt.Errorf("Join adaptive decision incumbent lookup requires a journal and workload ID")
	}
	journal.mu.RLock()
	state := journal.byWorkload[workloadID]
	if state == nil {
		journal.mu.RUnlock()
		return "", false, nil
	}
	planID := state.incumbentPlanID
	journal.mu.RUnlock()
	return planID, planID != "", nil
}
