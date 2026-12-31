package runtime

// TableLineageOutputRevisionSpan describes an output's presence and impact
// across a multi-revision lineage window. Revision indexes are zero-based;
// transition indexes identify the edge between revision i and i+1. PresentRevisions
// records every snapshot containing the output, while OutputChangeTransitions
// distinguishes explicit output changes from broader structural touches.
type TableLineageOutputRevisionSpan struct {
	OutputName string   `json:"outputName"`
	FirstRevision int   `json:"firstRevision"`
	LastRevision int    `json:"lastRevision"`
	PresentInFirst bool `json:"presentInFirst"`
	PresentInLast bool  `json:"presentInLast"`
	PresentRevisions []int `json:"presentRevisions,omitempty"`
	TouchedTransitions []int `json:"touchedTransitions,omitempty"`
	OutputChangeTransitions []int `json:"outputChangeTransitions,omitempty"`
	Lifecycle string `json:"lifecycle"`
}

// TableLineageOutputLifecycle classifies an output over a revision window.
type TableLineageOutputLifecycle string

const (
	TableLineageOutputAdded TableLineageOutputLifecycle = "added"
	TableLineageOutputRemoved TableLineageOutputLifecycle = "removed"
	TableLineageOutputChanged TableLineageOutputLifecycle = "changed"
	TableLineageOutputTransient TableLineageOutputLifecycle = "transient"
)

type tableLineageOutputRevisionState struct {
	present bool
	first int
	last int
	touched []int
	outputChanges []int
	presentRevisions []int
}

// TableLineageGraphRevisionSpans derives per-output presence spans and
// lifecycle classifications from a revision impact. It preserves the first
// appearance order in AffectedOutputs and returns detached transition slices.
// Added/removed/changed describe endpoint state; transient means the output
// was touched during the window but the first and final snapshots agree. The
// returned presence and transition slices are detached from the impact.
func TableLineageGraphRevisionSpans(impact TableLineageGraphRevisionImpact) []TableLineageOutputRevisionSpan {
	names := append([]string(nil), impact.AffectedOutputs...)
	seen := make(map[string]struct{}, len(names))
	for _, name := range names { seen[name] = struct{}{} }
	for _, change := range impact.FinalStateDiff.OutputChanges {
		if _, ok := seen[change.OutputName]; !ok {
			seen[change.OutputName] = struct{}{}
			names = append(names, change.OutputName)
		}
	}
	states := make(map[string]*tableLineageOutputRevisionState, len(names))
	for _, name := range names {
		present := lineageGraphHasOutput(impact.Before, name)
		first := -1
		if present { first = 0 }
		state := &tableLineageOutputRevisionState{present:present, first:first, last:first}
		if present { state.presentRevisions = append(state.presentRevisions, 0) }
		states[name] = state
	}
	for transitionIndex, diff := range impact.Transitions {
		for _, state := range states {
			if state.present {
				if state.first < 0 { state.first = transitionIndex }
				state.last = transitionIndex
			}
		}
		for _, name := range diff.AffectedOutputs {
			state := states[name]
			if state == nil { state = &tableLineageOutputRevisionState{first:-1,last:-1}; states[name] = state; names = append(names,name) }
			state.touched = appendUniqueLineageRevisionTransition(state.touched, transitionIndex)
		}
		for _, change := range diff.OutputChanges {
			state := states[change.OutputName]
			if state == nil { state = &tableLineageOutputRevisionState{first:-1,last:-1}; states[change.OutputName] = state; names = append(names,change.OutputName) }
			state.touched = appendUniqueLineageRevisionTransition(state.touched, transitionIndex)
			state.outputChanges = appendUniqueLineageRevisionTransition(state.outputChanges, transitionIndex)
			switch change.ChangeKind {
			case "added":
				state.present = true
			case "removed":
				state.present = false
			}
			if state.present {
				if state.first < 0 { state.first = transitionIndex + 1 }
				state.last = transitionIndex + 1
			}
		}
		// An output can be structurally affected without an OutputChange entry.
		// Its presence is carried forward unchanged across that transition.
		for _, name := range names {
			state := states[name]
			if state.present {
				if state.first < 0 { state.first = transitionIndex + 1 }
				state.last = transitionIndex + 1
				state.presentRevisions = appendUniqueLineageRevisionTransition(state.presentRevisions, transitionIndex+1)
			}
		}
	}
	finalRevision := len(impact.Transitions)
	for _, name := range names {
		state := states[name]
		finalPresent := lineageGraphHasOutput(impact.After, name)
		state.present = finalPresent
		if finalPresent {
			if state.first < 0 { state.first = finalRevision }
			state.last = finalRevision
			state.presentRevisions = appendUniqueLineageRevisionTransition(state.presentRevisions, finalRevision)
		}
	}
	result := make([]TableLineageOutputRevisionSpan, 0, len(names))
	for _, name := range names {
		state := states[name]
		firstPresent := lineageGraphHasOutput(impact.Before, name)
		lastPresent := lineageGraphHasOutput(impact.After, name)
		lifecycle := TableLineageOutputTransient
		switch {
		case !firstPresent && lastPresent: lifecycle = TableLineageOutputAdded
		case firstPresent && !lastPresent: lifecycle = TableLineageOutputRemoved
		case firstPresent && lastPresent && lineageRevisionContainsOutput(impact.FinalStateAffectedOutputs, name): lifecycle = TableLineageOutputChanged
		}
		result = append(result, TableLineageOutputRevisionSpan{
			OutputName:name, FirstRevision:state.first, LastRevision:state.last,
			PresentInFirst:firstPresent, PresentInLast:lastPresent,
			PresentRevisions:append([]int(nil), state.presentRevisions...),
			TouchedTransitions:append([]int(nil), state.touched...),
			OutputChangeTransitions:append([]int(nil), state.outputChanges...), Lifecycle:string(lifecycle),
		})
	}
	return result
}

func lineageGraphHasOutput(graph TableLineageGraph, name string) bool {
	for _, root := range graph.Roots { if root.OutputName == name { return true } }
	return false
}

func appendUniqueLineageRevisionTransition(values []int, value int) []int {
	if len(values) > 0 && values[len(values)-1] == value { return values }
	return append(values, value)
}

func lineageRevisionContainsOutput(values []string, value string) bool {
	for _, candidate := range values { if candidate == value { return true } }
	return false
}
