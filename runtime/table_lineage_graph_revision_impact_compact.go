package runtime

// TableLineageGraphRevisionImpactSummary is a compact, lossy representation
// of a revision impact window. It intentionally omits graph subtrees and
// per-transition diffs while retaining the output sets needed for scheduling
// and the number of transitions represented by the summary.
type TableLineageGraphRevisionImpactSummary struct {
	TransitionCount int      `json:"transitionCount"`
	TouchedOutputs []string `json:"touchedOutputs,omitempty"`
	NetAffectedOutputs []string `json:"netAffectedOutputs,omitempty"`
	TransientOnlyOutputs []string `json:"transientOnlyOutputs,omitempty"`
}

// CompactTableLineageGraphRevisionImpact drops the potentially large graph
// closures and transition diffs from an impact result. Output ordering is
// preserved, and the returned slices are detached from the input. An output
// is transient-only when it was affected during the revision window but does
// not differ between the first and final snapshots.
func CompactTableLineageGraphRevisionImpact(impact TableLineageGraphRevisionImpact) TableLineageGraphRevisionImpactSummary {
	result := TableLineageGraphRevisionImpactSummary{
		TransitionCount: len(impact.Transitions),
		TouchedOutputs: append([]string(nil), impact.AffectedOutputs...),
		NetAffectedOutputs: append([]string(nil), impact.FinalStateAffectedOutputs...),
	}
	net := make(map[string]struct{}, len(result.NetAffectedOutputs))
	for _, name := range result.NetAffectedOutputs { net[name] = struct{}{} }
	for _, name := range result.TouchedOutputs {
		if _, exists := net[name]; !exists {
			result.TransientOnlyOutputs = append(result.TransientOnlyOutputs, name)
		}
	}
	return result
}
