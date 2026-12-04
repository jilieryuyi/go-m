package runtime

import "fmt"

// TableLineageGraphRevisionImpact summarizes a sequence of adjacent immutable
// graph snapshots. AffectedOutputs is the stable first-seen union of every
// transition's affected outputs; Transitions preserves each exact revision
// diff so callers do not lose intermediate add/remove/update semantics.
type TableLineageGraphRevisionImpact struct {
	AffectedOutputs []string              `json:"affectedOutputs,omitempty"`
	Before           TableLineageGraph     `json:"before"`
	After            TableLineageGraph     `json:"after"`
	Transitions      []TableLineageGraphDiff `json:"transitions"`
	FinalStateDiff TableLineageGraphDiff `json:"finalStateDiff"`
	FinalStateAffectedOutputs []string `json:"finalStateAffectedOutputs,omitempty"`
}

// BuildTableLineageGraphRevisionImpact coalesces a sequence of two or more
// indexed snapshots into one output impact window. The output set is the union
// of affected outputs across adjacent transitions, ordered by first appearance.
// Intermediate transition diffs remain available for consumers that need to
// distinguish add-then-remove from a no-op. FinalStateDiff and
// FinalStateAffectedOutputs separately describe only the net first-to-last
// change, while AffectedOutputs remains the union of everything touched.
func BuildTableLineageGraphRevisionImpact(indexes []*TableLineageGraphIndex) (TableLineageGraphRevisionImpact, error) {
	if len(indexes) < 2 {
		return TableLineageGraphRevisionImpact{}, fmt.Errorf("at least two lineage graph indexes are required")
	}
	for position, index := range indexes {
		if index == nil || !index.initialized {
			return TableLineageGraphRevisionImpact{}, fmt.Errorf("lineage graph index at position %d must be initialized", position)
		}
	}
	result := TableLineageGraphRevisionImpact{
		Transitions: make([]TableLineageGraphDiff, 0, len(indexes)-1),
	}
	seen := make(map[string]struct{})
	for position := 1; position < len(indexes); position++ {
		diff, err := DiffTableLineageGraphIndexes(indexes[position-1], indexes[position])
		if err != nil {
			return TableLineageGraphRevisionImpact{}, fmt.Errorf("diff lineage revisions %d to %d: %w", position-1, position, err)
		}
		result.Transitions = append(result.Transitions, diff)
		for _, name := range diff.AffectedOutputs {
			if _, exists := seen[name]; exists { continue }
			seen[name] = struct{}{}
			result.AffectedOutputs = append(result.AffectedOutputs, name)
		}
		for _, change := range diff.OutputChanges {
			if _, exists := seen[change.OutputName]; exists { continue }
			seen[change.OutputName] = struct{}{}
			result.AffectedOutputs = append(result.AffectedOutputs, change.OutputName)
		}
	}
	finalDiff, err := DiffTableLineageGraphIndexes(indexes[0], indexes[len(indexes)-1])
	if err != nil { return TableLineageGraphRevisionImpact{}, fmt.Errorf("diff first and final lineage revisions: %w", err) }
	result.FinalStateDiff = finalDiff
	result.FinalStateAffectedOutputs = append(result.FinalStateAffectedOutputs, finalDiff.AffectedOutputs...)
	finalSeen := make(map[string]struct{}, len(result.FinalStateAffectedOutputs))
	for _, name := range result.FinalStateAffectedOutputs { finalSeen[name] = struct{}{} }
	for _, change := range finalDiff.OutputChanges {
		if _, exists := finalSeen[change.OutputName]; exists { continue }
		finalSeen[change.OutputName] = struct{}{}
		result.FinalStateAffectedOutputs = append(result.FinalStateAffectedOutputs, change.OutputName)
	}
	firstNames := existingLineageOutputNames(indexes[0].graph, result.AffectedOutputs)
	lastNames := existingLineageOutputNames(indexes[len(indexes)-1].graph, result.AffectedOutputs)
	var err error
	if len(firstNames) > 0 {
		result.Before, err = indexes[0].SubgraphForOutputs(firstNames)
		if err != nil { return TableLineageGraphRevisionImpact{}, fmt.Errorf("extract first revision impact: %w", err) }
	}
	if len(lastNames) > 0 {
		result.After, err = indexes[len(indexes)-1].SubgraphForOutputs(lastNames)
		if err != nil { return TableLineageGraphRevisionImpact{}, fmt.Errorf("extract final revision impact: %w", err) }
	}
	return result, nil
}
