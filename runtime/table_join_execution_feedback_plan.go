package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// JoinNodeIDsInExecutionOrder returns stable logical Join node IDs in
// bottom-up execution order. TablePlanNode IDs must already be assigned,
// normally by Table.Plan(). Children execute before their parent operator.
func JoinNodeIDsInExecutionOrder(root TablePlanNode) ([]string, error) {
	type frame struct {
		node TablePlanNode
		visited bool
	}
	stack := []frame{{node: root}}
	ids := make([]string, 0)
	seen := make(map[string]struct{})
	for len(stack) > 0 {
		last := len(stack) - 1
		current := stack[last]
		stack = stack[:last]
		if current.visited {
			if current.node.Operation != "Join" {
				continue
			}
			if current.node.ID == "" {
				return nil, fmt.Errorf("Join plan node has no stable ID")
			}
			if _, exists := seen[current.node.ID]; exists {
				return nil, fmt.Errorf("duplicate Join plan node ID %q", current.node.ID)
			}
			seen[current.node.ID] = struct{}{}
			ids = append(ids, current.node.ID)
			continue
		}
		stack = append(stack, frame{node: current.node, visited: true})
		for i := len(current.node.Children) - 1; i >= 0; i-- {
			stack = append(stack, frame{node: current.node.Children[i]})
		}
	}
	return ids, nil
}

// TablePlanFingerprint creates a deterministic identity for the logical
// table plan used to create an execution-statistics snapshot.
func TablePlanFingerprint(tablePlan TablePlanNode) (string, error) {
	encoded, err := json.Marshal(tablePlan)
	if err != nil {
		return "", fmt.Errorf("marshal table plan fingerprint: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// JoinExecutionPlanFingerprint creates a deterministic identity for the
// logical table plan and optimizer JoinOrderPlan. It is a content fingerprint,
// not a security signature or a globally unique execution identifier.
func JoinExecutionPlanFingerprint(tablePlan TablePlanNode, joinPlan JoinOrderPlan) (string, error) {
	payload := struct {
		TablePlan TablePlanNode
		JoinPlan JoinOrderPlan
	}{TablePlan: tablePlan, JoinPlan: joinPlan}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal Join execution plan fingerprint: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// AnalyzeJoinExecutionFeedbackFromPlan derives the Join node sequence from
// the stable logical plan and analyzes a completed execution snapshot.
func AnalyzeJoinExecutionFeedbackFromPlan(planID string, joinPlan JoinOrderPlan, tablePlan TablePlanNode, snapshot TableExecutionStatsSnapshot) ([]JoinCardinalityError, JoinCardinalitySummary, error) {
	fingerprint, err := TablePlanFingerprint(tablePlan)
	if err != nil {
		return nil, JoinCardinalitySummary{}, err
	}
	if snapshot.ExecutionID == "" {
		return nil, JoinCardinalitySummary{}, fmt.Errorf("execution snapshot has no execution ID")
	}
	if !snapshot.Closed || !snapshot.Completed || snapshot.NextErrors != 0 || snapshot.CloseError != "" {
		return nil, JoinCardinalitySummary{}, fmt.Errorf("execution snapshot is not a clean, completed execution")
	}
	if snapshot.PlanFingerprint == "" || snapshot.PlanFingerprint != fingerprint {
		return nil, JoinCardinalitySummary{}, fmt.Errorf("execution snapshot plan fingerprint does not match the supplied table plan")
	}
	joinFingerprint, err := JoinExecutionPlanFingerprint(tablePlan, joinPlan)
	if err != nil {
		return nil, JoinCardinalitySummary{}, err
	}
	if snapshot.JoinOrderPlanFingerprint == "" || snapshot.JoinOrderPlanFingerprint != joinFingerprint {
		return nil, JoinCardinalitySummary{}, fmt.Errorf("execution snapshot Join optimizer plan fingerprint does not match the supplied JoinOrderPlan")
	}
	nodeIDs, err := JoinNodeIDsInExecutionOrder(tablePlan)
	if err != nil {
		return nil, JoinCardinalitySummary{}, err
	}
	return AnalyzeJoinExecutionFeedbackFromStats(planID, joinPlan, snapshot, nodeIDs)
}


// AnalyzeJoinExecutionFeedbackForPlan fingerprints the supplied plan content
// and uses that fingerprint as the feedback identity, avoiding a caller-owned
// PlanID that could accidentally be reused for a different plan version.
func AnalyzeJoinExecutionFeedbackForPlan(joinPlan JoinOrderPlan, tablePlan TablePlanNode, snapshot TableExecutionStatsSnapshot) (string, []JoinCardinalityError, JoinCardinalitySummary, error) {
	planID, err := JoinExecutionPlanFingerprint(tablePlan, joinPlan)
	if err != nil {
		return "", nil, JoinCardinalitySummary{}, err
	}
	errors, summary, err := AnalyzeJoinExecutionFeedbackFromPlan(planID, joinPlan, tablePlan, snapshot)
	if err != nil {
		return planID, nil, JoinCardinalitySummary{}, err
	}
	return planID, errors, summary, nil
}


// AnalyzeJoinExecutionFeedbackFromBuiltPlan is the strict feedback entry point
// for pipelines created by BuildInnerJoinPipeline. In addition to the logical
// and optimizer-plan fingerprints, it requires the builder-produced execution
// descriptor to be present and internally consistent in the completed snapshot.
func AnalyzeJoinExecutionFeedbackFromBuiltPlan(planID string, joinPlan JoinOrderPlan, tablePlan TablePlanNode, snapshot TableExecutionStatsSnapshot) ([]JoinCardinalityError, JoinCardinalitySummary, error) {
	if err := ValidateJoinOrderExecutionSnapshot(joinPlan, snapshot); err != nil {
		return nil, JoinCardinalitySummary{}, err
	}
	expectedNodeIDs, err := JoinNodeIDsInExecutionOrder(tablePlan)
	if err != nil {
		return nil, JoinCardinalitySummary{}, err
	}
	if len(expectedNodeIDs) != len(snapshot.JoinOrderJoinNodeIDsInExecutionOrder) {
		return nil, JoinCardinalitySummary{}, fmt.Errorf("builder Join node mapping does not match the supplied table plan")
	}
	for i, expectedID := range expectedNodeIDs {
		if snapshot.JoinOrderJoinNodeIDsInExecutionOrder[i] != expectedID {
			return nil, JoinCardinalitySummary{}, fmt.Errorf("builder Join node mapping at execution step %d does not match the supplied table plan", i+1)
		}
	}
	return AnalyzeJoinExecutionFeedbackFromPlan(planID, joinPlan, tablePlan, snapshot)
}


// AnalyzeJoinExecutionFeedbackForBuiltPlan is the strict counterpart of
// AnalyzeJoinExecutionFeedbackForPlan. Its feedback identity is derived from
// the logical and optimizer plans, while acceptance additionally requires the
// builder-produced execution descriptor captured by the completed snapshot.
func AnalyzeJoinExecutionFeedbackForBuiltPlan(joinPlan JoinOrderPlan, tablePlan TablePlanNode, snapshot TableExecutionStatsSnapshot) (string, []JoinCardinalityError, JoinCardinalitySummary, error) {
	planID, err := JoinExecutionPlanFingerprint(tablePlan, joinPlan)
	if err != nil {
		return "", nil, JoinCardinalitySummary{}, err
	}
	errors, summary, err := AnalyzeJoinExecutionFeedbackFromBuiltPlan(planID, joinPlan, tablePlan, snapshot)
	if err != nil {
		return planID, nil, JoinCardinalitySummary{}, err
	}
	return planID, errors, summary, nil
}
