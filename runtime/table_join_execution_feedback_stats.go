package runtime

import (
	"fmt"
	"sort"
)

// JoinOperatorFeedback is the execution telemetry attributed to one logical
// Join plan node. RowsOut is counted at the iterator emission boundary and
// is not inferred from Matches because outer/semi/anti joins have different
// emission semantics.
type JoinOperatorFeedback struct {
	NodeID string
	BuildRows uint64
	RowsOut uint64
	RowsOutObserved bool
	ProbeRows uint64
	CandidatePairs uint64
	CandidatePairsObserved bool
	Matches uint64
	UnmatchedLeft uint64
	UnmatchedRight uint64
}

// JoinExecutionFeedbackFromStats converts an ExplainAnalyze snapshot into
// stable, node-attributed Join telemetry. Only exact logical Join node
// mappings are included; ambiguous aggregate operator totals are not assigned
// to arbitrary nodes.
func JoinExecutionFeedbackFromStats(planID string, snapshot TableExecutionStatsSnapshot) (JoinExecutionFeedback, []JoinOperatorFeedback, error) {
	if planID == "" {
		return JoinExecutionFeedback{}, nil, fmt.Errorf("join execution feedback requires a non-empty plan ID")
	}
	ids := make([]string, 0, len(snapshot.Nodes))
	for id := range snapshot.Nodes {
		if snapshot.NodeOperations[id] == "Join" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	operators := make([]JoinOperatorFeedback, 0, len(ids))
	for _, id := range ids {
		stats := snapshot.Nodes[id]
		operators = append(operators, JoinOperatorFeedback{
			NodeID: id,
			BuildRows: stats.BuildRows,
			RowsOut: stats.RowsOut,
			RowsOutObserved: stats.RowsOutObserved,
			ProbeRows: stats.ProbeRows,
			CandidatePairs: stats.CandidatePairs,
			CandidatePairsObserved: stats.CandidatePairsObserved,
			Matches: stats.Matches,
			UnmatchedLeft: stats.UnmatchedLeft,
			UnmatchedRight: stats.UnmatchedRight,
		})
	}
	feedback, err := NewJoinExecutionFeedback(planID, nil)
	if err != nil {
		return JoinExecutionFeedback{}, nil, err
	}
	return feedback, operators, nil
}
