package runtime

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// TableExecutionStatsSnapshot contains measurements from one concrete table
// traversal. It deliberately reports only values observable at the public
// iterator boundary; it does not estimate rows read by internal operators.
type TableOperatorStats struct {
	RowsIn  uint64 `json:"rowsIn,omitempty"`
	RowsOut uint64 `json:"rowsOut,omitempty"`
	// RowsOutObserved distinguishes a measured zero from absent instrumentation.
	RowsOutObserved      bool   `json:"rowsOutObserved,omitempty"`
	RowsRejected         uint64 `json:"rowsRejected,omitempty"`
	RowsSkipped          uint64 `json:"rowsSkipped,omitempty"`
	PredicateEvaluations uint64 `json:"predicateEvaluations,omitempty"`
	BuildRows            uint64 `json:"buildRows,omitempty"`
	ProbeRows            uint64 `json:"probeRows,omitempty"`
	CandidatePairs       uint64 `json:"candidatePairs,omitempty"`
	// CandidatePairsObserved distinguishes a measured zero from absent planning telemetry.
	CandidatePairsObserved bool `json:"candidatePairsObserved,omitempty"`
	// ShortCircuitProbeRows counts probe rows whose candidate scan stopped
	// early after a decisive match (currently LeftSemi).
	ShortCircuitProbeRows uint64 `json:"shortCircuitProbeRows,omitempty"`
	// ShortCircuitProbeRowsObserved distinguishes a measured zero from absent LeftSemi telemetry.
	ShortCircuitProbeRowsObserved bool `json:"shortCircuitProbeRowsObserved,omitempty"`

	Matches               uint64 `json:"matches,omitempty"`
	UnmatchedLeft         uint64 `json:"unmatchedLeft,omitempty"`
	UnmatchedRight        uint64 `json:"unmatchedRight,omitempty"`
	Groups                uint64 `json:"groups,omitempty"`
	GroupRows             uint64 `json:"groupRows,omitempty"`
	AggregationCalls      uint64 `json:"aggregationCalls,omitempty"`
	AccumulatorAdds       uint64 `json:"accumulatorAdds,omitempty"`
	GroupAccumulatorBytes uint64 `json:"groupAccumulatorBytes,omitempty"`
	// GroupRetainedRows counts source-row values retained in blocking group buckets.
	GroupRetainedRows uint64 `json:"groupRetainedRows,omitempty"`
	// GroupRetainedBytes estimates retained source-row slots in group buckets; temporary key vectors are excluded.
	GroupRetainedBytes uint64 `json:"groupRetainedBytes,omitempty"`
	// GroupHashIndexBytes accounts for hash-key entries and group-index slots.
	JoinHashIndexBytes uint64 `json:"joinHashIndexBytes,omitempty"`
	// JoinHashDistinctKeys counts unique hashable build-side keys retained by the join index.
	JoinHashDistinctKeys uint64 `json:"joinHashDistinctKeys,omitempty"`
	// JoinHashDistinctKeysObserved distinguishes a measured zero from missing NDV telemetry.
	JoinHashDistinctKeysObserved bool `json:"joinHashDistinctKeysObserved,omitempty"`
	// JoinHashDuplicateRows counts hashable build rows beyond the first row per key.
	JoinHashDuplicateRows uint64 `json:"joinHashDuplicateRows,omitempty"`
	// JoinHashDuplicateRowsObserved distinguishes a measured zero from missing duplicate telemetry.
	JoinHashDuplicateRowsObserved bool `json:"joinHashDuplicateRowsObserved,omitempty"`
	// JoinMaxHashBucketRows records the largest build-side hash bucket observed.
	JoinMaxHashBucketRows uint64 `json:"joinMaxHashBucketRows,omitempty"`
	// JoinMaxHashBucketRowsObserved distinguishes an empty measured hash index from missing telemetry.
	JoinMaxHashBucketRowsObserved bool `json:"joinMaxHashBucketRowsObserved,omitempty"`
	// JoinStatisticsDataVersion identifies the table-data generation measured by the Join build.
	JoinStatisticsDataVersion     uint64 `json:"joinStatisticsDataVersion,omitempty"`
	JoinStatisticsVersionObserved bool   `json:"joinStatisticsVersionObserved,omitempty"`
	// JoinCurrentDataVersion is supplied by a caller that can validate the measured generation.
	JoinCurrentDataVersion         uint64 `json:"joinCurrentDataVersion,omitempty"`
	JoinCurrentDataVersionObserved bool   `json:"joinCurrentDataVersionObserved,omitempty"`
	JoinStatisticsVersionConflict  bool   `json:"joinStatisticsVersionConflict,omitempty"`
	// JoinMatchTrackingBytes accounts for right-side match flags and their fixed descriptor estimate.
	JoinMatchTrackingBytes uint64 `json:"joinMatchTrackingBytes,omitempty"`
	// JoinFallbackIndexBytes accounts for retained row indexes with non-hashable composite keys.
	JoinFallbackIndexBytes uint64 `json:"joinFallbackIndexBytes,omitempty"`
	GroupHashIndexBytes    uint64 `json:"groupHashIndexBytes,omitempty"`
	// DistinctHashIndexBytes estimates retained scalar-key hash entries.
	DistinctHashIndexBytes uint64 `json:"distinctHashIndexBytes,omitempty"`
	// DistinctFallbackBytes estimates retained composite rows used for semantic comparisons.
	DistinctFallbackBytes uint64 `json:"distinctFallbackBytes,omitempty"`
	// DistinctFallbackComparisons counts deep equality checks against retained fallback values, including retries.
	DistinctFallbackComparisons uint64 `json:"distinctFallbackComparisons,omitempty"`
	// ElapsedNanoseconds is inclusive wall time spent inside this operator's Next calls.
	// Nested operators therefore overlap; do not sum this field across operator kinds.
	ElapsedNanoseconds uint64 `json:"elapsedNanoseconds,omitempty"`
}

// TablePhysicalNode describes one concrete package-owned iterator in a traversal.
// LogicalNodeIDs are candidates, not an attribution guarantee: MappingStatus
// is "exact", "ambiguous", or "unmapped".
type TablePhysicalNode struct {
	ID                string   `json:"id"`
	Iterator          string   `json:"iterator"`
	LogicalOperations []string `json:"logicalOperations,omitempty"`
	// LogicalNodeIDsByOperation preserves candidates per fused logical operation;
	// the flattened LogicalNodeIDs field is retained for compact consumers.
	LogicalNodeIDsByOperation map[string][]string `json:"logicalNodeIdsByOperation,omitempty"`
	LogicalNodeIDs            []string            `json:"logicalNodeIds,omitempty"`
	MappingStatus             string              `json:"mappingStatus"`
}

// TablePhysicalMappingSummary aggregates mapping confidence for one traversal.
// It describes correspondence coverage, not proof that fused operators execute
// as independent physical stages.
type TablePhysicalMappingSummary struct {
	PhysicalNodes       int      `json:"physicalNodes"`
	Exact               int      `json:"exact"`
	Candidate           int      `json:"candidate"`
	Ambiguous           int      `json:"ambiguous"`
	Unmapped            int      `json:"unmapped"`
	AmbiguousOperations []string `json:"ambiguousOperations,omitempty"`
	UnmappedOperations  []string `json:"unmappedOperations,omitempty"`
}

// SummarizeTablePhysicalMappings derives a stable, detached confidence summary
// from a traversal snapshot. Operation lists are sorted for deterministic output.
func SummarizeTablePhysicalMappings(snapshot TableExecutionStatsSnapshot) TablePhysicalMappingSummary {
	summary := TablePhysicalMappingSummary{PhysicalNodes: len(snapshot.PhysicalNodes)}
	ambiguous := make(map[string]bool)
	unmapped := make(map[string]bool)
	for _, node := range snapshot.PhysicalNodes {
		switch node.MappingStatus {
		case "exact":
			summary.Exact++
		case "candidate":
			summary.Candidate++
		case "ambiguous":
			summary.Ambiguous++
			for operation, ids := range node.LogicalNodeIDsByOperation {
				if len(ids) > 1 {
					ambiguous[operation] = true
				}
			}
		default:
			summary.Unmapped++
			for _, operation := range node.LogicalOperations {
				if len(node.LogicalNodeIDsByOperation[operation]) == 0 {
					unmapped[operation] = true
				}
			}
		}
	}
	for operation := range ambiguous {
		summary.AmbiguousOperations = append(summary.AmbiguousOperations, operation)
	}
	for operation := range unmapped {
		summary.UnmappedOperations = append(summary.UnmappedOperations, operation)
	}
	sort.Strings(summary.AmbiguousOperations)
	sort.Strings(summary.UnmappedOperations)
	return summary
}

type TableExecutionStatsSnapshot struct {
	PlanFingerprint                      string                        `json:"planFingerprint,omitempty"`
	JoinOrderPlanFingerprint             string                        `json:"joinOrderPlanFingerprint,omitempty"`
	JoinOrderExecutionFingerprint        string                        `json:"joinOrderExecutionFingerprint,omitempty"`
	JoinOrderRelationOrder               []int                         `json:"joinOrderRelationOrder,omitempty"`
	JoinOrderExecutionSteps              []JoinOrderExecutionStep      `json:"joinOrderExecutionSteps,omitempty"`
	JoinOrderJoinNodeIDsInExecutionOrder []string                      `json:"joinOrderJoinNodeIdsInExecutionOrder,omitempty"`
	ExecutionID                          string                        `json:"executionId,omitempty"`
	NextCalls                            uint64                        `json:"nextCalls"`
	RowsReturned                         uint64                        `json:"rowsReturned"`
	NextErrors                           uint64                        `json:"nextErrors"`
	Closed                               bool                          `json:"closed"`
	Completed                            bool                          `json:"completed"`
	CloseError                           string                        `json:"closeError,omitempty"`
	LastError                            string                        `json:"lastError,omitempty"`
	Elapsed                              time.Duration                 `json:"elapsedNanoseconds"`
	Operators                            map[string]TableOperatorStats `json:"operators,omitempty"`
	Nodes                                map[string]TableOperatorStats `json:"nodes,omitempty"`
	NodeOperations                       map[string]string             `json:"nodeOperations,omitempty"`
	PhysicalNodes                        []TablePhysicalNode           `json:"physicalNodes,omitempty"`
	UnattributedOperators                []string                      `json:"unattributedOperators,omitempty"`
}

// TableExecutionStats accumulates measurements for one iterator returned by
// Table.IterateWithStats. A snapshot may be read while iteration is running.
type TableExecutionStats struct {
	mu                           sync.Mutex
	started                      time.Time
	planFingerprint              string
	joinOrderPlanFingerprint     string
	joinOrderExecution           *JoinOrderExecutionDescriptor
	joinNodeIDsInPhysicalOrder   []string
	joinNodeInstrumentationIndex int
	executionID                  string
	closedAt                     time.Time
	nextCalls                    uint64
	rowsReturned                 uint64
	nextErrors                   uint64
	closed                       bool
	completed                    bool
	closeError                   string
	lastError                    string
	operators                    map[string]TableOperatorStats
	nodes                        map[string]TableOperatorStats
	nodeOperations               map[string]string
	physicalNodes                []TablePhysicalNode
	nodeByOperator               map[string]string
	ambiguousOperators           map[string]bool
}

var tableExecutionSequence uint64

func newTableExecutionStats(plans ...TablePlanNode) *TableExecutionStats {
	now := time.Now()
	s := &TableExecutionStats{started: now, executionID: fmt.Sprintf("exec-%d-%d", now.UnixNano(), atomic.AddUint64(&tableExecutionSequence, 1)), operators: make(map[string]TableOperatorStats), nodes: make(map[string]TableOperatorStats), nodeOperations: make(map[string]string), nodeByOperator: make(map[string]string), ambiguousOperators: make(map[string]bool)}
	if len(plans) > 0 {
		s.planFingerprint, _ = TablePlanFingerprint(plans[0])
		counts := make(map[string]int)
		var visit func(TablePlanNode)
		visit = func(node TablePlanNode) {
			counts[node.Operation]++
			if node.ID != "" {
				s.nodeByOperator[node.Operation] = node.ID
				s.nodeOperations[node.ID] = node.Operation
			}
			// SelectColumns is the public logical-plan name for the physical
			// Project operator. Keep its logical identity while allowing the
			// existing Project iterator instrumentation to attribute counters
			// to the corresponding SelectColumns node.
			if node.Operation == "SelectColumns" {
				counts["Project"]++
				if node.ID != "" {
					s.nodeByOperator["Project"] = node.ID
				}
			}
			for _, child := range node.Children {
				visit(child)
			}
		}
		visit(plans[0])
		for operation, count := range counts {
			if count > 1 {
				delete(s.nodeByOperator, operation)
				s.ambiguousOperators[operation] = true
			}
		}
	}
	return s
}

func saturatingAddUint64(current, delta uint64) uint64 {
	if ^uint64(0)-current < delta {
		return ^uint64(0)
	}
	return current + delta
}

// mergeTableOperatorStats uses saturating arithmetic so long-running
// traversals never wrap diagnostic counters into deceptively small values.
func mergeTableOperatorStats(current, delta TableOperatorStats) TableOperatorStats {
	current.RowsIn = saturatingAddUint64(current.RowsIn, delta.RowsIn)
	current.RowsOut = saturatingAddUint64(current.RowsOut, delta.RowsOut)
	current.RowsOutObserved = current.RowsOutObserved || delta.RowsOutObserved
	current.RowsRejected = saturatingAddUint64(current.RowsRejected, delta.RowsRejected)
	current.RowsSkipped = saturatingAddUint64(current.RowsSkipped, delta.RowsSkipped)
	current.PredicateEvaluations = saturatingAddUint64(current.PredicateEvaluations, delta.PredicateEvaluations)
	current.BuildRows = saturatingAddUint64(current.BuildRows, delta.BuildRows)
	current.ProbeRows = saturatingAddUint64(current.ProbeRows, delta.ProbeRows)
	current.CandidatePairs = saturatingAddUint64(current.CandidatePairs, delta.CandidatePairs)
	current.CandidatePairsObserved = current.CandidatePairsObserved || delta.CandidatePairsObserved
	current.ShortCircuitProbeRows = saturatingAddUint64(current.ShortCircuitProbeRows, delta.ShortCircuitProbeRows)
	current.ShortCircuitProbeRowsObserved = current.ShortCircuitProbeRowsObserved || delta.ShortCircuitProbeRowsObserved

	current.Matches = saturatingAddUint64(current.Matches, delta.Matches)
	current.UnmatchedLeft = saturatingAddUint64(current.UnmatchedLeft, delta.UnmatchedLeft)
	current.UnmatchedRight = saturatingAddUint64(current.UnmatchedRight, delta.UnmatchedRight)
	current.Groups = saturatingAddUint64(current.Groups, delta.Groups)
	current.GroupRows = saturatingAddUint64(current.GroupRows, delta.GroupRows)
	current.AggregationCalls = saturatingAddUint64(current.AggregationCalls, delta.AggregationCalls)
	current.AccumulatorAdds = saturatingAddUint64(current.AccumulatorAdds, delta.AccumulatorAdds)
	current.GroupAccumulatorBytes = saturatingAddUint64(current.GroupAccumulatorBytes, delta.GroupAccumulatorBytes)
	current.GroupRetainedRows = saturatingAddUint64(current.GroupRetainedRows, delta.GroupRetainedRows)
	current.GroupRetainedBytes = saturatingAddUint64(current.GroupRetainedBytes, delta.GroupRetainedBytes)
	current.GroupHashIndexBytes = saturatingAddUint64(current.GroupHashIndexBytes, delta.GroupHashIndexBytes)
	current.DistinctHashIndexBytes = saturatingAddUint64(current.DistinctHashIndexBytes, delta.DistinctHashIndexBytes)
	current.DistinctFallbackBytes = saturatingAddUint64(current.DistinctFallbackBytes, delta.DistinctFallbackBytes)
	current.DistinctFallbackComparisons = saturatingAddUint64(current.DistinctFallbackComparisons, delta.DistinctFallbackComparisons)
	current.JoinHashIndexBytes = saturatingAddUint64(current.JoinHashIndexBytes, delta.JoinHashIndexBytes)
	current.JoinHashDistinctKeys = saturatingAddUint64(current.JoinHashDistinctKeys, delta.JoinHashDistinctKeys)
	current.JoinHashDistinctKeysObserved = current.JoinHashDistinctKeysObserved || delta.JoinHashDistinctKeysObserved
	current.JoinHashDuplicateRows = saturatingAddUint64(current.JoinHashDuplicateRows, delta.JoinHashDuplicateRows)
	current.JoinHashDuplicateRowsObserved = current.JoinHashDuplicateRowsObserved || delta.JoinHashDuplicateRowsObserved
	if delta.JoinMaxHashBucketRows > current.JoinMaxHashBucketRows {
		current.JoinMaxHashBucketRows = delta.JoinMaxHashBucketRows
	}
	current.JoinMaxHashBucketRowsObserved = current.JoinMaxHashBucketRowsObserved || delta.JoinMaxHashBucketRowsObserved
	if delta.JoinStatisticsVersionObserved {
		if current.JoinStatisticsVersionObserved && current.JoinStatisticsDataVersion != delta.JoinStatisticsDataVersion {
			current.JoinStatisticsVersionConflict = true
		}
		if !current.JoinStatisticsVersionObserved {
			current.JoinStatisticsDataVersion = delta.JoinStatisticsDataVersion
		}
		current.JoinStatisticsVersionObserved = true
	}
	if delta.JoinCurrentDataVersionObserved {
		if current.JoinCurrentDataVersionObserved && current.JoinCurrentDataVersion != delta.JoinCurrentDataVersion {
			current.JoinStatisticsVersionConflict = true
		}
		if !current.JoinCurrentDataVersionObserved {
			current.JoinCurrentDataVersion = delta.JoinCurrentDataVersion
		}
		current.JoinCurrentDataVersionObserved = true
	}
	current.JoinStatisticsVersionConflict = current.JoinStatisticsVersionConflict || delta.JoinStatisticsVersionConflict
	current.JoinMatchTrackingBytes = saturatingAddUint64(current.JoinMatchTrackingBytes, delta.JoinMatchTrackingBytes)
	current.JoinFallbackIndexBytes = saturatingAddUint64(current.JoinFallbackIndexBytes, delta.JoinFallbackIndexBytes)
	current.ElapsedNanoseconds = saturatingAddUint64(current.ElapsedNanoseconds, delta.ElapsedNanoseconds)
	return current
}

// Snapshot returns a race-safe copy of the measurements collected so far.
func (s *TableExecutionStats) Snapshot() TableExecutionStatsSnapshot {
	if s == nil {
		return TableExecutionStatsSnapshot{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	elapsed := s.closedAt.Sub(s.started)
	if !s.closed {
		elapsed = time.Since(s.started)
	}
	operators := make(map[string]TableOperatorStats, len(s.operators))
	for name, value := range s.operators {
		operators[name] = value
	}
	nodes := make(map[string]TableOperatorStats, len(s.nodes))
	for id, value := range s.nodes {
		nodes[id] = value
	}
	nodeOperations := make(map[string]string, len(s.nodeOperations))
	for id, operation := range s.nodeOperations {
		nodeOperations[id] = operation
	}
	physicalNodes := make([]TablePhysicalNode, len(s.physicalNodes))
	for i, node := range s.physicalNodes {
		physicalNodes[i] = node
		physicalNodes[i].LogicalOperations = append([]string(nil), node.LogicalOperations...)
		physicalNodes[i].LogicalNodeIDs = append([]string(nil), node.LogicalNodeIDs...)
		if node.LogicalNodeIDsByOperation != nil {
			physicalNodes[i].LogicalNodeIDsByOperation = make(map[string][]string, len(node.LogicalNodeIDsByOperation))
			for operation, ids := range node.LogicalNodeIDsByOperation {
				physicalNodes[i].LogicalNodeIDsByOperation[operation] = append([]string(nil), ids...)
			}
		}
	}
	unattributed := make([]string, 0, len(s.ambiguousOperators))
	for name := range s.ambiguousOperators {
		unattributed = append(unattributed, name)
	}
	sort.Strings(unattributed)
	return TableExecutionStatsSnapshot{
		NextCalls: s.nextCalls, RowsReturned: s.rowsReturned,
		PlanFingerprint:          s.planFingerprint,
		JoinOrderPlanFingerprint: s.joinOrderPlanFingerprint,
		JoinOrderExecutionFingerprint: func() string {
			if s.joinOrderExecution != nil {
				return s.joinOrderExecution.Fingerprint
			}
			return ""
		}(),
		JoinOrderRelationOrder: func() []int {
			if s.joinOrderExecution != nil {
				return append([]int(nil), s.joinOrderExecution.RelationOrder...)
			}
			return nil
		}(),
		JoinOrderExecutionSteps: func() []JoinOrderExecutionStep {
			if s.joinOrderExecution == nil {
				return nil
			}
			return cloneJoinOrderExecutionDescriptor(s.joinOrderExecution).Steps
		}(),
		JoinOrderJoinNodeIDsInExecutionOrder: func() []string {
			if s.joinOrderExecution == nil {
				return nil
			}
			return append([]string(nil), s.joinOrderExecution.JoinNodeIDsInExecutionOrder...)
		}(),
		ExecutionID: s.executionID,
		NextErrors:  s.nextErrors, Closed: s.closed, Completed: s.completed,
		CloseError: s.closeError, LastError: s.lastError, Elapsed: elapsed,
		Operators: operators, Nodes: nodes, NodeOperations: nodeOperations, PhysicalNodes: physicalNodes, UnattributedOperators: unattributed,
	}
}

func (s *TableExecutionStats) beginNext() {
	s.mu.Lock()
	s.nextCalls = saturatingAddUint64(s.nextCalls, 1)
	s.mu.Unlock()
}

func (s *TableExecutionStats) recordNext(rowReturned bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rowReturned && err == nil {
		s.rowsReturned = saturatingAddUint64(s.rowsReturned, 1)
	}
	if !rowReturned && err == nil {
		s.completed = true
	}
	if err != nil {
		s.nextErrors = saturatingAddUint64(s.nextErrors, 1)
		s.lastError = err.Error()
	}
}

func (s *TableExecutionStats) addOperatorAtNode(name, nodeID string, delta TableOperatorStats) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.operators[name] = mergeTableOperatorStats(s.operators[name], delta)
	if nodeID != "" {
		s.nodes[nodeID] = mergeTableOperatorStats(s.nodes[nodeID], delta)
	}
	s.mu.Unlock()
}

func (s *TableExecutionStats) addOperatorElapsedAtNode(name, nodeID string, elapsed time.Duration) {
	if s == nil {
		return
	}
	if elapsed <= 0 {
		elapsed = time.Nanosecond
	}
	s.addOperatorAtNode(name, nodeID, TableOperatorStats{ElapsedNanoseconds: uint64(elapsed)})
}

func (s *TableExecutionStats) operatorNodeIDs(operations ...string) map[string]string {
	result := make(map[string]string, len(operations))
	if s == nil {
		return result
	}
	for _, operation := range operations {
		if id, ok := s.nodeByOperator[operation]; ok {
			result[operation] = id
		}
	}
	return result
}

func (s *TableExecutionStats) addOperator(name string, delta TableOperatorStats) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.operators[name] = mergeTableOperatorStats(s.operators[name], delta)
	if id, ok := s.nodeByOperator[name]; ok {
		s.nodes[id] = mergeTableOperatorStats(s.nodes[id], delta)
	}
	s.mu.Unlock()
}

func (s *TableExecutionStats) addOperatorElapsed(name string, elapsed time.Duration) {
	if s == nil {
		return
	}
	if elapsed <= 0 {
		elapsed = time.Nanosecond
	}
	delta := TableOperatorStats{ElapsedNanoseconds: uint64(elapsed)}
	s.mu.Lock()
	s.operators[name] = mergeTableOperatorStats(s.operators[name], delta)
	if id, ok := s.nodeByOperator[name]; ok {
		s.nodes[id] = mergeTableOperatorStats(s.nodes[id], delta)
	}
	s.mu.Unlock()
}

func (s *TableExecutionStats) finish(closeErr error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// A terminal Next may close the public stats snapshot while a nested
	// iterator still retains a retryable cleanup owner. An explicit Close
	// can complete that cleanup later; allow its more complete diagnostic
	// snapshot to fill in CloseError without reopening the traversal or
	// replacing the original LastError.
	if !s.closed {
		s.closed = true
		s.closedAt = time.Now()
	}
	if closeErr != nil {
		s.closeError = closeErr.Error()
		if s.lastError == "" {
			s.lastError = closeErr.Error()
		}
	}
}

func describePhysicalTableIterators(iterator TableRowIterator, plan TablePlanNode, joinNodeIDsInPhysicalOrder []string) []TablePhysicalNode {
	byOperation := make(map[string][]string)
	var indexPlan func(TablePlanNode)
	indexPlan = func(node TablePlanNode) {
		byOperation[node.Operation] = append(byOperation[node.Operation], node.ID)
		// Physical Project adapters implement the public SelectColumns
		// logical operation; expose that node as a Project candidate too.
		if node.Operation == "SelectColumns" {
			byOperation["Project"] = append(byOperation["Project"], node.ID)
		}
		for _, child := range node.Children {
			indexPlan(child)
		}
	}
	indexPlan(plan)
	nodes := make([]TablePhysicalNode, 0)
	joinPhysicalIndex := 0
	var visit func(TableRowIterator, string)
	visit = func(current TableRowIterator, id string) {
		if current == nil {
			return
		}
		if wrapper, ok := current.(*validatingTableIterator); ok {
			visit(wrapper.inner, id)
			return
		}
		iteratorName := ""
		operations := []string(nil)
		var children []TableRowIterator
		switch it := current.(type) {
		case *fusedFilterTableIterator:
			iteratorName, operations, children = "FusedFilter", []string{"Filter"}, []TableRowIterator{it.inner}
		case *projectFilterTableIterator:
			iteratorName, operations, children = "FusedProjectFilter", []string{"Project", "Filter"}, []TableRowIterator{it.inner}
		case *filterProjectTableIterator:
			iteratorName, operations, children = "FusedFilterProject", []string{"Filter", "Project"}, []TableRowIterator{it.inner}
		case *transformTableIterator:
			iteratorName, children = "Transform", []TableRowIterator{it.inner}
			if it.label == "Table.SelectColumns" {
				operations = []string{"Project"}
			}
		case *windowTableIterator:
			iteratorName, operations, children = "Window", []string{"Window"}, []TableRowIterator{it.inner}
		case *filterTableIterator:
			iteratorName, operations, children = "Filter", []string{"Filter"}, []TableRowIterator{it.inner}
		case *streamJoinIterator:
			iteratorName, operations, children = "StreamJoin", []string{"Join"}, []TableRowIterator{it.left}
		case *localGroupStreamingIterator:
			iteratorName, operations, children = "LocalGroupStreaming", []string{"Group"}, []TableRowIterator{it.inner}
		case *groupLazyIterator:
			iteratorName, operations = "GroupLazy", []string{"Group"}
		case *distinctTableIterator:
			iteratorName, operations, children = "Distinct", []string{"Distinct"}, []TableRowIterator{it.inner}
		case *projectDistinctTableIterator:
			iteratorName, operations, children = "ProjectDistinct", []string{"Project", "Distinct"}, []TableRowIterator{it.inner}
		case *filterProjectDistinctTableIterator:
			iteratorName, operations, children = "FilterProjectDistinct", []string{"Filter", "Project", "Distinct"}, []TableRowIterator{it.inner}
		case *filterThenProjectDistinctTableIterator:
			iteratorName, operations, children = "FilterThenProjectDistinct", []string{"Filter", "Project", "Distinct"}, []TableRowIterator{it.inner}
		}
		if iteratorName == "" {
			return
		}
		node := TablePhysicalNode{
			ID: id, Iterator: iteratorName,
			LogicalOperations:         append([]string(nil), operations...),
			LogicalNodeIDsByOperation: make(map[string][]string, len(operations)),
			MappingStatus:             "unmapped",
		}
		ambiguous := false
		for _, operation := range operations {
			ids := append([]string(nil), byOperation[operation]...)
			node.LogicalNodeIDsByOperation[operation] = ids
			if len(ids) > 1 {
				ambiguous = true
			}
			for _, logicalID := range ids {
				node.LogicalNodeIDs = append(node.LogicalNodeIDs, logicalID)
			}
		}
		sort.Strings(node.LogicalNodeIDs)
		if iteratorName == "StreamJoin" && joinPhysicalIndex < len(joinNodeIDsInPhysicalOrder) {
			logicalID := joinNodeIDsInPhysicalOrder[joinPhysicalIndex]
			joinPhysicalIndex++
			node.LogicalNodeIDsByOperation["Join"] = []string{logicalID}
			node.LogicalNodeIDs = []string{logicalID}
			node.MappingStatus = "exact"
		} else if len(node.LogicalNodeIDs) > 0 {
			// A physical iterator can fuse several logical operators. Even when
			// every operation has one candidate node, that is not an exact
			// one-to-one attribution. Reserve "exact" for a single operation
			// mapped to a single logical node.
			node.MappingStatus = "candidate"
			if len(operations) == 1 && len(node.LogicalNodeIDs) == 1 && !ambiguous {
				node.MappingStatus = "exact"
			}
			if ambiguous {
				node.MappingStatus = "ambiguous"
			}
		}
		nodes = append(nodes, node)
		for i, child := range children {
			visit(child, fmt.Sprintf("%s.%d", id, i))
		}
	}
	visit(iterator, "p0")
	return nodes
}

// instrumentTableIterator attaches one traversal's observer to supported
// operator nodes. It walks only iterator nodes created by this package; unknown
// host iterators remain opaque and are measured at the public boundary.
func instrumentTableIterator(iterator TableRowIterator, stats *TableExecutionStats) {
	switch it := iterator.(type) {
	case *validatingTableIterator:
		instrumentTableIterator(it.inner, stats)
	case *fusedFilterTableIterator:
		it.stats = stats
		it.nodeIDs = stats.operatorNodeIDs("Filter")
		instrumentTableIterator(it.inner, stats)
	case *projectFilterTableIterator:
		it.stats = stats
		it.nodeIDs = stats.operatorNodeIDs("Project", "Filter")
		instrumentTableIterator(it.inner, stats)
	case *filterProjectTableIterator:
		it.stats = stats
		it.nodeIDs = stats.operatorNodeIDs("Filter", "Project")
		instrumentTableIterator(it.inner, stats)
	case *transformTableIterator:
		if it.label == "Table.SelectColumns" {
			it.stats = stats
		}
		instrumentTableIterator(it.inner, stats)
	case *windowTableIterator:
		it.stats = stats
		instrumentTableIterator(it.inner, stats)
	case *filterTableIterator:
		instrumentTableIterator(it.inner, stats)
	case *streamJoinIterator:
		it.stats = stats
		if stats.joinNodeInstrumentationIndex < len(stats.joinNodeIDsInPhysicalOrder) {
			it.nodeID = stats.joinNodeIDsInPhysicalOrder[stats.joinNodeInstrumentationIndex]
			stats.joinNodeInstrumentationIndex++
		} else {
			it.nodeID = stats.operatorNodeIDs("Join")["Join"]
		}
		instrumentTableIterator(it.left, stats)
	case *localGroupStreamingIterator:
		it.stats = stats
		it.nodeID = stats.operatorNodeIDs("Group")["Group"]
		instrumentTableIterator(it.inner, stats)
	case *groupLazyIterator:
		it.stats = stats
		it.nodeID = stats.operatorNodeIDs("Group")["Group"]
	case *distinctTableIterator:
		it.stats = stats
		it.nodeID = stats.operatorNodeIDs("Distinct")["Distinct"]
	case *projectDistinctTableIterator:
		it.stats = stats
		it.distinct.stats = stats
		it.distinct.nodeID = stats.operatorNodeIDs("Distinct")["Distinct"]
		instrumentTableIterator(it.inner, stats)
	case *filterProjectDistinctTableIterator:
		it.stats = stats
		it.nodeIDs = stats.operatorNodeIDs("Filter", "Project", "Distinct")
		it.distinct.stats = stats
		it.distinct.nodeID = stats.operatorNodeIDs("Distinct")["Distinct"]
		instrumentTableIterator(it.inner, stats)
	case *filterThenProjectDistinctTableIterator:
		it.stats = stats
		it.nodeIDs = stats.operatorNodeIDs("Filter", "Project", "Distinct")
		it.distinct.stats = stats
		it.distinct.nodeID = stats.operatorNodeIDs("Distinct")["Distinct"]
		instrumentTableIterator(it.inner, stats)
	}
}

type statsTableIterator struct {
	inner TableRowIterator
	stats *TableExecutionStats
}

func (it *statsTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	it.stats.beginNext()
	row, ok, err := it.inner.Next(context)
	if err != nil && isTransientEvaluationError(err) {
		// Budget, cancellation and deadline failures are retryable: the wrapped
		// iterator keeps its checkpoint so the caller can resume it with a fresh
		// context. Closing here would destroy that checkpoint before the retry.
		it.stats.recordNext(ok, err)
		return row, ok, err
	}
	if err != nil || !ok {
		// The validating iterator normally closes itself on every terminal path.
		// Repeat Close at this boundary to give deferred child cleanup a final
		// attempt before inspecting nested cleanup state: a Close failure can be
		// created by this very call and must be visible as the EOF Next error.
		_ = it.inner.Close()
		if err == nil && !ok {
			if closeErr := tableIteratorNestedStatsCloseError(it.inner); closeErr != nil {
				err = closeErr
			}
		}
		it.stats.recordNext(ok, err)
		it.stats.finish(tableIteratorStatsCloseError(it.inner, err))
		return row, ok, err
	}
	it.stats.recordNext(ok, err)
	return row, ok, err
}
func (it *statsTableIterator) Close() error {
	err := it.inner.Close()
	it.stats.finish(tableIteratorStatsCloseError(it.inner, err))
	return err
}

// tableIteratorCleanupPending forwards the owned iterator's cleanup state.
// ExecuteTablePlan materializes through statsTableIterator, so the EOF retry
// boundary must observe the same completion signal as the wrapped public
// iterator rather than conservatively treating this instrumentation wrapper
// as permanently pending.
func (it *statsTableIterator) tableIteratorCleanupPending() bool {
	if it == nil || it.inner == nil {
		return false
	}
	pending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
	return pending || stateErr != nil
}

// tableIteratorClearCloseAttemptedFromNext forwards an explicit EOF retry
// boundary through the instrumentation wrapper to the actual ownership chain.
func (it *statsTableIterator) tableIteratorClearCloseAttemptedFromNext() {
	if it == nil {
		return
	}
	clearTableIteratorCloseAttemptedFromNext(it.inner)
}

// tableIteratorStatsCloseError separates cleanup diagnostics from the terminal
// Next error. A validating wrapper can retain child cleanup failures separately
// from its own Close attempt; both contribute to the public CloseError field.
func tableIteratorStatsCloseError(iterator TableRowIterator, fallback error) error {
	if cleanupErr := tableIteratorNestedStatsCloseError(iterator); cleanupErr != nil {
		return cleanupErr
	}
	// Cleanup-only EOF is an attempt-local diagnostic. statsTableIterator
	// retries Close before reaching this point, so when no nested cleanup
	// diagnostic remains the cleanup has recovered and must not be copied
	// into the durable CloseError snapshot. LastError still records the
	// original Next result independently.
	var cleanupOnly joinCleanupOnlyError
	if errors.As(fallback, &cleanupOnly) {
		return nil
	}
	// Next may already have published terminal and cleanup causes together.
	// Use the innermost stable source error rather than the outer validating
	// wrapper's terminalErr, which can itself contain the child's Close error.
	terminalErr := tableIteratorStableTerminalError(iterator)
	if terminalErr == nil {
		if validating, ok := iterator.(*validatingTableIterator); ok {
			terminalErr = validating.terminalErr
		}
	}
	return removeTableIteratorCloseCause(fallback, terminalErr)
}

// tableIteratorNestedStatsCloseError walks the iterator wrappers that own
// independent cleanup state. The public validating wrapper can defer a child
// Close retry after a terminal Next error, so its own closeErr may be empty
// while a Window/Filter/Project descendant still owns the source Close error.
func tableIteratorNestedStatsCloseError(iterator TableRowIterator) error {
	if iterator == nil {
		return nil
	}
	var local error
	var child TableRowIterator
	switch it := iterator.(type) {
	case *validatingTableIterator:
		// A validating iterator may cache the aggregate returned by a
		// terminal Next, which can include both the source read error and
		// the subsequent child Close error. Stats.CloseError must expose
		// only the cleanup portion; LastError retains the full Next result.
		terminalErr := tableIteratorStableTerminalError(it)
		if terminalErr == nil {
			// A detached validator may have only the aggregate Next diagnostic
			// left in terminalErr after its pending child Close result was
			// subtracted by the stable-error walker. Keep that original read
			// cause as the exclusion key when splitting the detached Close
			// aggregate below.
			terminalErr = it.terminalErr
		}
		local = joinTableIteratorCloseErrors(
			removeTableIteratorCloseCause(it.closeErr, terminalErr),
			it.indexReleaseErr,
			it.pendingRowReleaseErr,
		)
		// A detached child has completed its Close attempt. Its cleanup
		// diagnostic is then permanent and must be exposed separately from
		// the validating iterator's terminal Next error. While the child is
		// still attached, pendingChildErr remains attempt-local and is retried
		// by the next Close rather than published as a stable CloseError.
		if it.inner == nil {
			// The detached child's completed Close result may replay the
			// terminal Next+Close aggregate. Keep only its cleanup portion in
			// CloseError; LastError already owns the stable terminal read cause.
			pendingCloseErr := it.pendingChildErr
			if terminalErr != nil && isTableIteratorJoinedError(pendingCloseErr) {
				// pendingChildErr is the original errors.Join(terminal Next,
				// child Close) aggregate. Split only this genuine Join so a
				// detached terminal read cause cannot leak into CloseError;
				// contextual multi-errors remain indivisible diagnostics.
				var cleanupOnlyErr error
				for _, cause := range pendingCloseErr.(interface{ Unwrap() []error }).Unwrap() {
					if sameTableIteratorCloseCauses(cause, terminalErr) {
						continue
					}
					cleanupOnlyErr = appendTableIteratorCloseError(cleanupOnlyErr, cause)
				}
				pendingCloseErr = cleanupOnlyErr
			} else {
				pendingCloseErr = removeTableIteratorCloseCause(pendingCloseErr, terminalErr)
			}
			local = appendTableIteratorCloseError(local, pendingCloseErr)
		}
		child = it.inner
	case *windowTableIterator:
		// Window may retain a joined terminal Next+Close result in closeErr
		// after a child Close completes. Stats.CloseError reports cleanup only;
		// remove the stable terminal read cause while preserving independent
		// source Close diagnostics.
		local = removeTableIteratorCloseCause(it.closeErr, tableIteratorStableTerminalError(it))
		child = it.inner
	case *filterTableIterator:
		local = removeTableIteratorCloseCause(it.closeErr, tableIteratorStableTerminalError(it))
		child = it.inner
	case *transformTableIterator:
		local = joinTableIteratorCloseErrors(
			removeTableIteratorCloseCause(it.closeErr, tableIteratorStableTerminalError(it)),
			it.workingSetReleaseErr,
			it.pendingSourceRowReleaseErr,
		)
		child = it.inner
	case *projectFilterTableIterator:
		local = joinTableIteratorCloseErrors(
			removeTableIteratorCloseCause(it.closeErr, tableIteratorStableTerminalError(it)),
			it.workingSetReleaseErr,
		)
		child = it.inner
	case *filterProjectTableIterator:
		local = joinTableIteratorCloseErrors(
			removeTableIteratorCloseCause(it.closeErr, tableIteratorStableTerminalError(it)),
			it.workingSetReleaseErr,
		)
		child = it.inner
	case *fusedFilterTableIterator:
		local = removeTableIteratorCloseCause(it.closeErr, tableIteratorStableTerminalError(it))
		child = it.inner
	case *transformColumnsTableIterator:
		// SelectColumns caches the completed child Close result in closeErr
		// before dropping its child reference. Preserve that diagnostic while
		// stripping only the stable source read cause.
		local = joinTableIteratorCloseErrors(
			removeTableIteratorCloseCause(it.closeErr, tableIteratorStableTerminalError(it)),
			it.workingSetReleaseErr,
			it.pendingResultReleaseErr,
		)
		child = it.inner
	case *conditionTableIterator:
		// Condition is a transparent adapter, but after its child is detached
		// its cached Close result is the only remaining source of cleanup data.
		local = joinTableIteratorCloseErrors(
			removeTableIteratorCloseCause(it.closeErr, it.terminalErr),
			func() error {
				if it.inner != nil {
					return nil
				}
				return removeTableIteratorCloseCause(it.pendingChildErr, it.terminalErr)
			}(),
		)
		child = it.inner
	case *streamJoinIterator:
		// Join retains completed probe-source Close diagnostics separately
		// from attempt-local reservation/equality cleanup. A parent wrapper
		// may detach Join after its Close returns nil while a nested wrapper
		// still exposes the completed leaf diagnostic through this snapshot.
		local = removeTableIteratorCloseCause(it.closeErr, it.terminalErr)
		child = it.left
	case *distinctTableIterator:
		local = removeTableIteratorCloseCause(it.closeErr, it.terminalErr)
		// A detached child has finished its Close attempt, so its diagnostic
		// is permanent even if Distinct still owns an independent reservation
		// or comparer cleanup retry. Resource-release errors remain
		// attempt-local until every cleanup owner has completed.
		if it.inner == nil {
			// A detached child may retain its joined terminal Next + Close
			// result. CloseError owns only the cleanup cause; LastError
			// already publishes the stable terminal read cause.
			local = appendTableIteratorCloseError(
				local,
				removeTableIteratorCloseCause(it.pendingChildErr, it.terminalErr),
			)
		}
		if !it.tableIteratorCleanupPending() {
			local = appendTableIteratorCloseError(local, it.resourceReleaseErr)
		}
		child = it.inner
	case *projectDistinctTableIterator:
		local = removeTableIteratorCloseCause(it.closeErr, it.terminalErr)
		if it.inner == nil {
			// A detached child may retain its joined terminal Next + Close
			// result. CloseError owns only the cleanup cause; LastError
			// already publishes the stable terminal read cause.
			local = appendTableIteratorCloseError(
				local,
				removeTableIteratorCloseCause(it.pendingChildErr, it.terminalErr),
			)
		}
		if !it.tableIteratorCleanupPending() {
			local = appendTableIteratorCloseError(local, it.distinct.resourceReleaseErr)
		}
		child = it.inner
	case *filterProjectDistinctTableIterator:
		local = removeTableIteratorCloseCause(it.closeErr, it.terminalErr)
		if it.inner == nil {
			// A detached child may retain its completed Next+Close aggregate.
			// Split that genuine Join explicitly so the stable read cause stays
			// in LastError while the independent child Close cause reaches
			// Stats.CloseError, alongside Distinct's resource-release failure.
			pendingCloseErr := it.pendingChildErr
			if it.terminalErr != nil && isTableIteratorJoinedError(pendingCloseErr) {
				var cleanupOnlyErr error
				for _, cause := range pendingCloseErr.(interface{ Unwrap() []error }).Unwrap() {
					if sameTableIteratorCloseCauses(cause, it.terminalErr) {
						continue
					}
					cleanupOnlyErr = appendTableIteratorCloseError(cleanupOnlyErr, cause)
				}
				pendingCloseErr = cleanupOnlyErr
			} else {
				pendingCloseErr = removeTableIteratorCloseCause(pendingCloseErr, it.terminalErr)
			}
			local = appendTableIteratorCloseError(local, pendingCloseErr)
		}
		if !it.tableIteratorCleanupPending() {
			local = appendTableIteratorCloseError(local, it.distinct.resourceReleaseErr)
		}
		child = it.inner
	case *filterThenProjectDistinctTableIterator:
		local = removeTableIteratorCloseCause(it.closeErr, it.terminalErr)
		if it.inner == nil {
			// Keep the detached child's independent Close cause separate from
			// its stable terminal read cause, matching the other Distinct owners.
			pendingCloseErr := it.pendingChildErr
			if it.terminalErr != nil && isTableIteratorJoinedError(pendingCloseErr) {
				var cleanupOnlyErr error
				for _, cause := range pendingCloseErr.(interface{ Unwrap() []error }).Unwrap() {
					if sameTableIteratorCloseCauses(cause, it.terminalErr) {
						continue
					}
					cleanupOnlyErr = appendTableIteratorCloseError(cleanupOnlyErr, cause)
				}
				pendingCloseErr = cleanupOnlyErr
			} else {
				pendingCloseErr = removeTableIteratorCloseCause(pendingCloseErr, it.terminalErr)
			}
			local = appendTableIteratorCloseError(local, pendingCloseErr)
		}
		if !it.tableIteratorCleanupPending() {
			local = appendTableIteratorCloseError(local, it.distinct.resourceReleaseErr)
		}
		child = it.inner
	case *lastNTableIterator:
		// LastN stores source cleanup diagnostics in dedicated fields, but a
		// child's Close result can replay the stable terminal read cause along
		// with an independent cleanup failure. Stats.CloseError must retain
		// only the cleanup portion; EOF-time Close failures remain present
		// because they are not part of terminalErr.
		local = joinTableIteratorCloseErrors(
			removeTableIteratorCloseCause(it.closeErr, it.terminalErr),
			removeTableIteratorCloseCause(it.pendingChildErr, it.terminalErr),
		)
		child = it.inner
	default:
		return nil
	}
	return appendTableIteratorCloseError(local, tableIteratorNestedStatsCloseError(child))
}

// IterateWithStats opens an independent traversal and returns its iterator
// together with live, race-safe statistics for that traversal. RowsReturned
// counts rows delivered to this caller, not rows scanned or discarded by
// internal filters, windows, joins, or other operators.
func (t *Table) IterateWithStats() (TableRowIterator, *TableExecutionStats, error) {
	return t.iterateWithStats(nil)
}

// IterateWithJoinPlanStats preserves the metadata-binding API for callers
// that construct Join pipelines outside BuildInnerJoinPipeline. When a
// builder-produced descriptor is attached, the supplied relation order is
// checked and the descriptor is copied into the execution snapshot. Callers
// requiring that guarantee should use IterateWithBuiltJoinPlanStats.
func (t *Table) IterateWithJoinPlanStats(joinPlan JoinOrderPlan) (TableRowIterator, *TableExecutionStats, error) {
	return t.iterateWithStats(&joinPlan)
}

// IterateWithBuiltJoinPlanStats opens an instrumented traversal only when the
// Table carries the descriptor attached by BuildInnerJoinPipeline. The
// snapshot then records that descriptor alongside the optimizer-plan
// fingerprint and the concrete traversal's ExecutionID.
func (t *Table) IterateWithBuiltJoinPlanStats(joinPlan JoinOrderPlan) (TableRowIterator, *TableExecutionStats, error) {
	if t == nil || t.joinOrderExecution == nil {
		return nil, nil, fmt.Errorf("table has no builder-produced Join execution descriptor")
	}
	return t.iterateWithStats(&joinPlan)
}

func (t *Table) iterateWithStats(joinPlan *JoinOrderPlan) (TableRowIterator, *TableExecutionStats, error) {
	inner, err := t.Iterate()
	if err != nil {
		return nil, nil, err
	}
	plan := t.Plan()
	stats := newTableExecutionStats(plan)
	stats.joinOrderExecution = cloneJoinOrderExecutionDescriptor(t.joinOrderExecution)
	if stats.joinOrderExecution != nil {
		ids := stats.joinOrderExecution.JoinNodeIDsInExecutionOrder
		stats.joinNodeIDsInPhysicalOrder = make([]string, len(ids))
		for i := range ids {
			stats.joinNodeIDsInPhysicalOrder[i] = ids[len(ids)-1-i]
		}
	}
	if joinPlan != nil {
		if stats.joinOrderExecution != nil && !equalJoinOrderRelationIndexes(stats.joinOrderExecution.RelationOrder, joinPlan.RelationOrder) {
			_ = inner.Close()
			return nil, nil, fmt.Errorf("supplied JoinOrderPlan relation order does not match the order consumed by the pipeline builder")
		}
		stats.joinOrderPlanFingerprint, err = JoinExecutionPlanFingerprint(plan, *joinPlan)
		if err != nil {
			_ = inner.Close()
			return nil, nil, fmt.Errorf("bind Join optimizer plan to execution statistics: %w", err)
		}
	}
	instrumentTableIterator(inner, stats)
	stats.physicalNodes = describePhysicalTableIterators(inner, plan, stats.joinNodeIDsInPhysicalOrder)
	return &statsTableIterator{inner: inner, stats: stats}, stats, nil
}

// TableExplainAnalyzeResult combines the deterministic logical plan with
// measurements from one complete traversal. Operator timings are inclusive;
// nested operator durations can overlap.
type TableExplainAnalyzeResult struct {
	Plan  TablePlanNode               `json:"plan"`
	Stats TableExecutionStatsSnapshot `json:"stats"`
}

// ExplainAnalyze executes the table to completion without retaining its rows,
// then returns the plan and the measurements from that exact traversal.
// The report is returned alongside an execution error when partial statistics
// are available (for example, after cancellation or a row-budget failure).
func (t *Table) ExecuteExplainAnalyze(context *EvaluationContext) (report TableExplainAnalyzeResult, resultErr error) {
	if t == nil {
		return report, fmt.Errorf("nil table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	report.Plan = t.Plan()
	iterator, stats, err := t.IterateWithStats()
	if err != nil {
		return report, err
	}
	defer func() {
		if closeErr := iterator.Close(); closeErr != nil && !errors.Is(resultErr, closeErr) {
			resultErr = errors.Join(resultErr, fmt.Errorf("Table.ExecuteExplainAnalyze iterator close: %w", closeErr))
		}
		report.Stats = stats.Snapshot()
	}()
	for {
		if err := context.HostContext().Err(); err != nil {
			return report, err
		}
		_, ok, nextErr := iterator.Next(context)
		if nextErr != nil {
			return report, nextErr
		}
		if !ok {
			return report, nil
		}
	}
}
