package runtime

// TableLineageOutputRevisionEvent records one output's state transition at a
// single revision boundary. Revision indexes are zero-based; TransitionIndex
// identifies the edge from BeforeRevision to AfterRevision. ChangeKind is an
// explicit output change kind (added, removed, changed), or "structural" when
// the output is affected through its dependency graph without an OutputChange.
type TableLineageOutputRevisionEvent struct {
	OutputName string `json:"outputName"`
	TransitionIndex int `json:"transitionIndex"`
	BeforeRevision int `json:"beforeRevision"`
	AfterRevision int `json:"afterRevision"`
	PresentBefore bool `json:"presentBefore"`
	PresentAfter bool `json:"presentAfter"`
	ChangeKind string `json:"changeKind"`
}

// TableLineageGraphRevisionEvents expands a revision impact into a stable,
// transition-major event stream. Each output appears at most once per
// transition, even if it is listed in both AffectedOutputs and OutputChanges.
// The returned events are detached values.
func TableLineageGraphRevisionEvents(impact TableLineageGraphRevisionImpact) []TableLineageOutputRevisionEvent {
	names := append([]string(nil), impact.AffectedOutputs...)
	seen := make(map[string]struct{}, len(names))
	for _, name := range names { seen[name] = struct{}{} }
	for _, diff := range impact.Transitions {
		for _, name := range diff.AffectedOutputs {
			if _, ok := seen[name]; !ok { seen[name] = struct{}{}; names = append(names, name) }
		}
		for _, change := range diff.OutputChanges {
			if _, ok := seen[change.OutputName]; !ok { seen[change.OutputName] = struct{}{}; names = append(names, change.OutputName) }
		}
	}
	present := make(map[string]bool, len(names))
	for _, name := range names { present[name] = lineageGraphHasOutput(impact.Before, name) }
	events := make([]TableLineageOutputRevisionEvent, 0)
	for transitionIndex, diff := range impact.Transitions {
		touched := make(map[string]struct{}, len(diff.AffectedOutputs)+len(diff.OutputChanges))
		for _, name := range diff.AffectedOutputs { touched[name] = struct{}{} }
		changes := make(map[string]string, len(diff.OutputChanges))
		for _, change := range diff.OutputChanges {
			touched[change.OutputName] = struct{}{}
			changes[change.OutputName] = change.ChangeKind
		}
		for _, name := range names {
			if _, ok := touched[name]; !ok { continue }
			before := present[name]
			after := before
			kind := "structural"
			switch changes[name] {
			case "added":
				after, kind = true, "added"
			case "removed":
				after, kind = false, "removed"
			case "changed":
				kind = "changed"
			}
			events = append(events, TableLineageOutputRevisionEvent{
				OutputName: name,
				TransitionIndex: transitionIndex,
				BeforeRevision: transitionIndex,
				AfterRevision: transitionIndex + 1,
				PresentBefore: before,
				PresentAfter: after,
				ChangeKind: kind,
			})
			present[name] = after
		}
	}
	return events
}
