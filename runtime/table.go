package runtime

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/jilieryuyi/go-m/semantic"
)

// TableColumn describes one column in a table's stable schema. TypeName is
// retained for compatibility with older callers; Type carries an optional,
// structurally checked M type annotation.
type TableColumn struct {
	Name     string
	TypeName string
	Type     *semantic.Type
	Optional bool
}

type columnLineageCloneStorage struct {
	strings         []string
	references      []ColumnDependencyReference
	sources         []ColumnLineageSource
	stringOffset    int
	referenceOffset int
	sourceOffset    int
}

func countColumnLineageStorage(lineage []ColumnLineage, storage *columnLineageCloneStorage) {
	for i := range lineage {
		storage.stringOffset += len(lineage[i].SourcePath) + len(lineage[i].SourceColumns)
		storage.referenceOffset += len(lineage[i].References)
		storage.sourceOffset += len(lineage[i].Sources)
		for j := range lineage[i].Sources {
			storage.stringOffset += len(lineage[i].Sources[j].Path)
		}
	}
}

func (storage *columnLineageCloneStorage) allocate() {
	if storage.stringOffset > 0 {
		storage.strings = make([]string, storage.stringOffset)
	}
	if storage.referenceOffset > 0 {
		storage.references = make([]ColumnDependencyReference, storage.referenceOffset)
	}
	if storage.sourceOffset > 0 {
		storage.sources = make([]ColumnLineageSource, storage.sourceOffset)
	}
	storage.stringOffset = 0
	storage.referenceOffset = 0
	storage.sourceOffset = 0
}

func (storage *columnLineageCloneStorage) copyStrings(source []string) []string {
	if len(source) == 0 {
		return nil
	}
	end := storage.stringOffset + len(source)
	target := storage.strings[storage.stringOffset:end:end]
	copy(target, source)
	storage.stringOffset = end
	return target
}

// cloneColumnLineageInto writes a detached copy into caller-owned result
// storage. The shared nested arrays let a whole plan tree be cloned without
// first flattening all source lineage records into a temporary slice.
func cloneColumnLineageInto(lineage, result []ColumnLineage, storage *columnLineageCloneStorage) {
	for i := range lineage {
		result[i] = lineage[i]
		result[i].SourcePath = storage.copyStrings(lineage[i].SourcePath)
		result[i].SourceColumns = storage.copyStrings(lineage[i].SourceColumns)

		if len(lineage[i].References) == 0 {
			result[i].References = nil
		} else {
			end := storage.referenceOffset + len(lineage[i].References)
			result[i].References = storage.references[storage.referenceOffset:end:end]
			copy(result[i].References, lineage[i].References)
			storage.referenceOffset = end
		}

		if len(lineage[i].Sources) == 0 {
			result[i].Sources = nil
			continue
		}
		end := storage.sourceOffset + len(lineage[i].Sources)
		result[i].Sources = storage.sources[storage.sourceOffset:end:end]
		copy(result[i].Sources, lineage[i].Sources)
		storage.sourceOffset = end
		for j := range result[i].Sources {
			result[i].Sources[j].Path = storage.copyStrings(lineage[i].Sources[j].Path)
		}
	}
}

func cloneColumnLineage(lineage []ColumnLineage) []ColumnLineage {
	if len(lineage) == 0 {
		return nil
	}
	var storage columnLineageCloneStorage
	countColumnLineageStorage(lineage, &storage)
	result := make([]ColumnLineage, len(lineage))
	storage.allocate()
	cloneColumnLineageInto(lineage, result, &storage)
	return result
}

func cloneTableColumns(columns []TableColumn) []TableColumn {
	if len(columns) == 0 {
		return nil
	}
	// Allocate the exact retained length. Snapshot callers reserve by slot
	// count, so append's implementation-dependent capacity growth must not
	// silently make the backing allocation larger than that reservation.
	result := make([]TableColumn, len(columns))
	copy(result, columns)
	for i := range result {
		if columns[i].Type != nil {
			copied := cloneType(*columns[i].Type)
			result[i].Type = &copied
		}
	}
	return result
}

// TablePlanNode is a read-only description of the operators represented by a
// Table. It describes the implemented execution pipeline; it is not a promise
// that arbitrary M expressions have been statically optimized.
// ColumnLineageSource identifies one contributing input for an output field.
// Multiple entries express a true multi-input dependency (for example Combine).
type ColumnLineageSource struct {
	InputIndex int      `json:"inputIndex"`
	ColumnName string   `json:"columnName"`
	Operation  string   `json:"operation,omitempty"`
	Path       []string `json:"path,omitempty"`
}

type ColumnLineage struct {
	OutputName      string `json:"outputName"`
	SourceName      string `json:"sourceName"`
	SourceOperation string `json:"sourceOperation,omitempty"`
	// SourceInputIndex identifies the child input for legacy single-source mappings.
	SourceInputIndex int `json:"sourceInputIndex,omitempty"`
	// SourcePath identifies nested record/table fields below SourceName.
	SourcePath []string `json:"sourcePath,omitempty"`
	// SourceColumns lists all declared input columns used by an aggregate output.
	SourceColumns []string `json:"sourceColumns,omitempty"`
	// Sources is the canonical multi-input dependency representation.
	// Legacy single-source fields remain populated for backwards compatibility.
	Sources []ColumnLineageSource `json:"sources,omitempty"`
	// References retains expression-level provenance for generated columns.
	References []ColumnDependencyReference `json:"references,omitempty"`
}

type TablePlanNode struct {
	ID            string          `json:"id"`
	Operation     string          `json:"operation"`
	Details       string          `json:"details,omitempty"`
	OutputColumns []string        `json:"outputColumns,omitempty"`
	ColumnLineage []ColumnLineage `json:"columnLineage,omitempty"`
	Children      []TablePlanNode `json:"children,omitempty"`
}

// Plan returns a detached, deterministic description of the table pipeline.
// Predicate closures are intentionally opaque: the plan reports their count,
// never attempts to infer column dependencies from function internals.
func (t *Table) Plan() TablePlanNode {
	node := t.planNode()
	assignTablePlanNodeIDs(&node, "n0")
	return node
}

func tablePlanChildNodeID(parent string, childIndex int) string {
	// Avoid fmt's formatting machinery for this hot, deterministic path. The
	// local digit buffer keeps the decimal conversion allocation-free; the
	// builder performs the single allocation needed for the retained ID.
	var digits [20]byte
	encodedIndex := strconv.AppendInt(digits[:0], int64(childIndex), 10)
	var builder strings.Builder
	builder.Grow(len(parent) + 1 + len(encodedIndex))
	builder.WriteString(parent)
	builder.WriteByte('.')
	builder.Write(encodedIndex)
	return builder.String()
}

func assignTablePlanNodeIDs(node *TablePlanNode, id string) {
	if node == nil {
		return
	}
	type pendingNode struct {
		node *TablePlanNode
		id   string
	}
	stack := make([]pendingNode, 1, len(node.Children)+1)
	stack[0] = pendingNode{node: node, id: id}
	for len(stack) > 0 {
		last := len(stack) - 1
		current := stack[last]
		stack = stack[:last]
		current.node.ID = current.id
		for i := len(current.node.Children) - 1; i >= 0; i-- {
			stack = append(stack, pendingNode{
				node: &current.node.Children[i],
				id:   tablePlanChildNodeID(current.id, i),
			})
		}
	}
}

func cloneTablePlanNode(node TablePlanNode) TablePlanNode {
	clone := node

	// Collect source nodes in breadth-first order and count all metadata in
	// the same pass. The destination node array and metadata storage can then
	// be allocated at their final sizes before any destination slices point
	// into them.
	pairs := make([]*TablePlanNode, 1, len(node.Children)+1)
	pairs[0] = &node
	outputColumnCount := 0
	lineageCount := 0
	var lineageStorage columnLineageCloneStorage
	for cursor := 0; cursor < len(pairs); cursor++ {
		source := pairs[cursor]
		outputColumnCount += len(source.OutputColumns)
		lineageCount += len(source.ColumnLineage)
		countColumnLineageStorage(source.ColumnLineage, &lineageStorage)
		for i := range source.Children {
			pairs = append(pairs, &source.Children[i])
		}
	}

	nodeStorage := make([]TablePlanNode, len(pairs)-1)
	var allOutputColumns []string
	if outputColumnCount > 0 {
		allOutputColumns = make([]string, outputColumnCount)
	}
	var ownedLineage []ColumnLineage
	if lineageCount > 0 {
		ownedLineage = make([]ColumnLineage, lineageCount)
	}
	lineageStorage.allocate()

	// Copy nodes, assign their disjoint child ranges, and clone metadata in
	// one pass. All destination backing arrays already have final sizes.
	childOffset, outputOffset, lineageOffset := 0, 0, 0
	for i, source := range pairs {
		target := &clone
		if i > 0 {
			target = &nodeStorage[i-1]
			*target = *source
		}

		childCount := len(source.Children)
		if childCount == 0 {
			target.Children = nil
		} else {
			childEnd := childOffset + childCount
			target.Children = nodeStorage[childOffset:childEnd:childEnd]
			childOffset = childEnd
		}

		outputEnd := outputOffset + len(source.OutputColumns)
		if outputOffset == outputEnd {
			target.OutputColumns = nil
		} else {
			copy(allOutputColumns[outputOffset:outputEnd], source.OutputColumns)
			target.OutputColumns = allOutputColumns[outputOffset:outputEnd:outputEnd]
		}
		outputOffset = outputEnd

		lineageEnd := lineageOffset + len(source.ColumnLineage)
		if lineageOffset == lineageEnd {
			target.ColumnLineage = nil
		} else {
			cloneColumnLineageInto(
				source.ColumnLineage,
				ownedLineage[lineageOffset:lineageEnd],
				&lineageStorage,
			)
			target.ColumnLineage = ownedLineage[lineageOffset:lineageEnd:lineageEnd]
		}
		lineageOffset = lineageEnd
	}

	return clone
}
func tablePlanNodeHeader(t *Table) (TablePlanNode, []*Table) {
	if t == nil {
		return TablePlanNode{Operation: "NilTable"}, nil
	}
	columns := make([]string, len(t.columns))
	for i, column := range t.columns {
		columns[i] = column.Name
	}
	node := TablePlanNode{
		OutputColumns: columns,
		ColumnLineage: cloneColumnLineage(t.columnLineage),
	}
	var sources []*Table
	switch {
	case t.planOperation != "":
		// Explicit wrapper operations (for example, an eager snapshot of a
		// lazy projection) describe the public node and take precedence over
		// the projection metadata retained by the wrapped table.
		node.Operation = t.planOperation
		node.Details = t.planDetails
		sources = append(sources, t.planSources...)
	case t.distinctSource != nil:
		node.Operation = "Distinct"
		node.Details = "stable first-seen deduplication"
		sources = []*Table{t.distinctSource}
	case t.windowSource != nil:
		node.Operation = "Window"
		node.Details = fmt.Sprintf("offset=%d, limit=%d", t.windowOffset, t.windowLimit)
		sources = []*Table{t.windowSource}
	case t.filterSource != nil:
		node.Operation = "Filter"
		node.Details = fmt.Sprintf("predicates=%d", len(t.filterPredicates))
		sources = []*Table{t.filterSource}
	case t.projectionSource != nil:
		// SelectColumnsLazy remains an explicit logical operation even when
		// its source is a Filter. The fused Project operator is represented by
		// the fused execution pipeline's operator attribution, not by
		// rewriting the public table-plan boundary.
		node.Operation = "SelectColumns"
		node.Details = "columns=" + strings.Join(columns, ",")
		sources = []*Table{t.projectionSource}
	case t.renameSource != nil:
		node.Operation = "Rename"
		node.Details = fmt.Sprintf("columns=%d", len(t.renameNames))
		sources = []*Table{t.renameSource}
	case t.iteratorFactory != nil:
		node.Operation = "LazySource"
		node.Details = "repeatable iterator factory"
	default:
		node.Operation = "Materialized"
		node.Details = fmt.Sprintf("rows=%d", len(t.rows))
	}
	return node, sources
}

func (t *Table) planNode() TablePlanNode {
	root, rootSources := tablePlanNodeHeader(t)
	type pendingTable struct {
		table *Table
		node  *TablePlanNode
		exit  bool
	}
	// Track only the current DFS ancestry. A shared source referenced by two
	// sibling edges is rendered twice, while a back-edge is represented as a
	// terminal Cycle node instead of causing unbounded traversal.
	// Most materialized tables have no live source edges. Avoid allocating
	// an ancestry map for those plans; a live source graph necessarily starts
	// with at least one root edge and enables cycle tracking here.
	var active map[*Table]bool
	if len(rootSources) > 0 {
		active = make(map[*Table]bool)
		if t != nil {
			active[t] = true
		}
	}
	var rootDetached []TablePlanNode
	if t != nil {
		rootDetached = t.planSourceNodes
	}
	if len(rootSources)+len(rootDetached) > 0 {
		root.Children = make([]TablePlanNode, len(rootSources)+len(rootDetached))
	}
	for i := range rootDetached {
		root.Children[len(rootSources)+i] = cloneTablePlanNode(rootDetached[i])
	}
	stack := make([]pendingTable, 0, len(rootSources)+1)
	stack = append(stack, pendingTable{table: t, exit: true})
	for i := len(rootSources) - 1; i >= 0; i-- {
		stack = append(stack, pendingTable{table: rootSources[i], node: &root.Children[i]})
	}
	for len(stack) > 0 {
		last := len(stack) - 1
		current := stack[last]
		stack = stack[:last]
		if current.exit {
			delete(active, current.table)
			continue
		}
		if active[current.table] {
			*current.node = TablePlanNode{
				Operation: "Cycle",
				Details:   "source table cycle",
			}
			continue
		}
		active[current.table] = true
		header, sources := tablePlanNodeHeader(current.table)
		*current.node = header
		var detached []TablePlanNode
		if current.table != nil {
			detached = current.table.planSourceNodes
		}
		if len(sources)+len(detached) > 0 {
			current.node.Children = make([]TablePlanNode, len(sources)+len(detached))
		}
		for i := range detached {
			current.node.Children[len(sources)+i] = cloneTablePlanNode(detached[i])
		}
		// The exit marker stays below this node's children on the LIFO stack,
		// keeping the ancestry set scoped to this branch only.
		stack = append(stack, pendingTable{table: current.table, exit: true})
		for i := len(sources) - 1; i >= 0; i-- {
			stack = append(stack, pendingTable{table: sources[i], node: &current.node.Children[i]})
		}
	}
	return root
}

// ExplainAnalyze renders the static plan, aggregate operator totals, and
// unambiguous plan-node totals. Repeated operation kinds remain unattributed
// rather than being assigned to an arbitrary node.
func (t *Table) ExplainAnalyze(stats *TableExecutionStats) string {
	var builder strings.Builder
	builder.WriteString("Execution plan:\n")
	type renderFrame struct {
		node  TablePlanNode
		depth int
	}
	plan := t.Plan()
	stack := []renderFrame{{node: plan}}
	for len(stack) > 0 {
		last := len(stack) - 1
		frame := stack[last]
		stack = stack[:last]
		node, depth := frame.node, frame.depth
		builder.WriteString(strings.Repeat("  ", depth))
		fmt.Fprintf(&builder, "%s %s", node.ID, node.Operation)
		if node.Details != "" {
			fmt.Fprintf(&builder, " (%s)", node.Details)
		}
		if len(node.OutputColumns) > 0 {
			fmt.Fprintf(&builder, " [%s]", strings.Join(node.OutputColumns, ", "))
		}
		if len(node.ColumnLineage) > 0 {
			parts := make([]string, len(node.ColumnLineage))
			for i, item := range node.ColumnLineage {
				parts[i] = item.OutputName + "<-" + item.SourceName
				if len(item.SourcePath) > 0 {
					parts[i] += "." + strings.Join(item.SourcePath, ".")
				}
			}
			fmt.Fprintf(&builder, " {lineage: %s}", strings.Join(parts, ", "))
		}
		builder.WriteByte('\n')
		for i := len(node.Children) - 1; i >= 0; i-- {
			stack = append(stack, renderFrame{node: node.Children[i], depth: depth + 1})
		}
	}
	if stats == nil {
		builder.WriteString("Observed operator totals: unavailable")
		return strings.TrimSuffix(builder.String(), "\n")
	}
	snapshot := stats.Snapshot()
	builder.WriteString("Observed operator totals (aggregated by kind):\n")
	names := make([]string, 0, len(snapshot.Operators))
	for name := range snapshot.Operators {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		value := snapshot.Operators[name]
		fmt.Fprintf(&builder, "  %s: in=%d out=%d rejected=%d skipped=%d predicates=%d build=%d probe=%d candidates=%d matches=%d unmatched_left=%d unmatched_right=%d groups=%d group_rows=%d aggregations=%d accumulator_adds=%d retained_rows=%d retained_bytes=%d accumulator_bytes=%d group_hash_bytes=%d distinct_hash_bytes=%d distinct_fallback_bytes=%d join_hash_bytes=%d join_match_bytes=%d join_fallback_bytes=%d elapsed_ns=%d\n",
			name, value.RowsIn, value.RowsOut, value.RowsRejected, value.RowsSkipped,
			value.PredicateEvaluations, value.BuildRows, value.ProbeRows, value.CandidatePairs,
			value.Matches, value.UnmatchedLeft, value.UnmatchedRight, value.Groups,
			value.GroupRows, value.AggregationCalls, value.AccumulatorAdds,
			value.GroupRetainedRows, value.GroupRetainedBytes, value.GroupAccumulatorBytes,
			value.GroupHashIndexBytes, value.DistinctHashIndexBytes, value.DistinctFallbackBytes,
			value.JoinHashIndexBytes, value.JoinMatchTrackingBytes, value.JoinFallbackIndexBytes,
			value.ElapsedNanoseconds)
	}
	if len(snapshot.Nodes) > 0 {
		builder.WriteString("Observed plan-node totals (unambiguous mappings):\n")
		ids := make([]string, 0, len(snapshot.Nodes))
		for id := range snapshot.Nodes {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			value := snapshot.Nodes[id]
			operation := snapshot.NodeOperations[id]
			if operation == "" {
				operation = "Unknown"
			}
			fmt.Fprintf(&builder, "  %s %s: in=%d out=%d rejected=%d skipped=%d predicates=%d elapsed_ns=%d\n",
				id, operation, value.RowsIn, value.RowsOut, value.RowsRejected, value.RowsSkipped,
				value.PredicateEvaluations, value.ElapsedNanoseconds)
		}
	}
	if len(snapshot.UnattributedOperators) > 0 {
		fmt.Fprintf(&builder, "Unattributed operator kinds (multiple matching plan nodes): %s\n",
			strings.Join(snapshot.UnattributedOperators, ", "))
	}
	fmt.Fprintf(&builder, "Traversal: calls=%d rows=%d errors=%d elapsed=%s closed=%t",
		snapshot.NextCalls, snapshot.RowsReturned, snapshot.NextErrors, snapshot.Elapsed, snapshot.Closed)
	return strings.TrimSuffix(builder.String(), "\n")
}

func formatColumnLineage(lineage []ColumnLineage) string {
	parts := make([]string, len(lineage))
	for i, item := range lineage {
		parts[i] = item.OutputName + "<-" + item.SourceName
		if len(item.SourcePath) > 0 {
			parts[i] += "." + strings.Join(item.SourcePath, ".")
		}
		if len(item.SourceColumns) > 0 {
			parts[i] = item.OutputName + "<-[" + strings.Join(item.SourceColumns, ",") + "]"
		}
	}
	return strings.Join(parts, ", ")
}

// Explain renders Plan as a stable indented tree suitable for logs and tests.
func (t *Table) Explain() string {
	var builder strings.Builder
	type renderFrame struct {
		node  TablePlanNode
		depth int
	}
	plan := t.Plan()
	stack := []renderFrame{{node: plan}}
	for len(stack) > 0 {
		last := len(stack) - 1
		frame := stack[last]
		stack = stack[:last]
		node, depth := frame.node, frame.depth
		builder.WriteString(strings.Repeat("  ", depth))
		builder.WriteString(node.Operation)
		if node.Details != "" {
			builder.WriteString(" (")
			builder.WriteString(node.Details)
			builder.WriteByte(')')
		}
		if len(node.OutputColumns) > 0 {
			builder.WriteString(" [")
			builder.WriteString(strings.Join(node.OutputColumns, ", "))
			builder.WriteByte(']')
		}
		if len(node.ColumnLineage) > 0 {
			builder.WriteString(" {lineage: ")
			builder.WriteString(formatColumnLineage(node.ColumnLineage))
			builder.WriteByte('}')
		}
		builder.WriteByte('\n')
		for i := len(node.Children) - 1; i >= 0; i-- {
			stack = append(stack, renderFrame{node: node.Children[i], depth: depth + 1})
		}
	}
	return strings.TrimSuffix(builder.String(), "\n")
}

// Table is an immutable-by-convention table snapshot. It may hold materialized
// rows or a repeatable iterator factory; transformations return new snapshots.
type Table struct {
	columns          []TableColumn
	versionState     *tableVersionState
	changeSet        *TableChangeSet
	viewHandlers     *tableViewHandlers
	rows             []Value
	iteratorFactory  TableIteratorFactory
	distinctSource   *Table
	filterSource     *Table
	filterPredicates []Value
	projectionSource *Table
	projectionNames  []string
	renameSource     *Table
	renameNames      map[string]string
	windowSource     *Table
	windowOffset     int
	windowLimit      int
	planOperation    string
	planDetails      string
	planSources      []*Table
	// planSourceNodes retain detached plan metadata without retaining source
	// Table values and their potentially large row/callback graphs.
	planSourceNodes    []TablePlanNode
	joinOrderExecution *JoinOrderExecutionDescriptor
	columnLineage      []ColumnLineage
	// preserveSparseOptionalRows marks public snapshots whose operator contract
	// intentionally keeps omitted optional fields absent (for example Unpivot).
	preserveSparseOptionalRows bool
}

// NewTable validates a table schema and materialized row records.
func NewTable(columns []TableColumn, rows []Value) (*Table, error) {
	return newTableWithContext(columns, rows, NewEvaluationContext())
}

// newTableWithContext validates and normalizes rows using the caller's shared
// evaluation context so nested type checks cannot escape cancellation or budgets.
func newTableWithContext(columns []TableColumn, rows []Value, context *EvaluationContext, deferredTypeValidationColumns ...string) (_ *Table, resultErr error) {
	return newTableWithContextAndFinalize(columns, rows, context, nil, deferredTypeValidationColumns...)
}

// newTableWithContextAndFinalize keeps the constructor reservation attached
// until finalize succeeds. Callers that own temporary state used to build rows
// can close that state after normalization but before the table charge is
// detached, so a failing finalizer rolls the unpublished table back.
func newTableWithContextAndFinalize(columns []TableColumn, rows []Value, context *EvaluationContext, finalize func() error, deferredTypeValidationColumns ...string) (*Table, error) {
	return newTableWithContextAndFinalizeMode(columns, rows, context, finalize, false, deferredTypeValidationColumns...)
}

// newTableWithContextAndFinalizeTransient validates and builds an eager result
// under the caller's budget, but refunds the constructor's temporary schema and
// row staging charge before publishing the result. It is used by eager
// operators whose returned materialized table is not a retained iterator owner.
func newTableWithContextAndFinalizeTransient(columns []TableColumn, rows []Value, context *EvaluationContext, finalize func() error, deferredTypeValidationColumns ...string) (*Table, error) {
	return newTableWithContextAndFinalizeMode(columns, rows, context, finalize, true, deferredTypeValidationColumns...)
}

func newTableWithContextAndFinalizeMode(columns []TableColumn, rows []Value, context *EvaluationContext, finalize func() error, releaseOnPublish bool, deferredTypeValidationColumns ...string) (_ *Table, resultErr error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	reservation := newRetainedByteReservation(context)
	published := false
	defer func() {
		if !published {
			releaseReservationAndJoin(reservation, "Table constructor rollback", &resultErr)
		}
	}()
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	if len(columns) == 0 && len(rows) != 0 {
		return nil, fmt.Errorf("table with rows requires at least one column")
	}

	// Reserve the schema snapshot and its temporary lookup index before
	// allocating either structure.
	if err := reservation.ReserveSchema(int64(len(columns)), "Table constructor schema lookup"); err != nil {
		return nil, err
	}
	// The detached schema snapshot includes each nested semantic type graph.
	if err := reserveTableColumnsSchema(reservation, columns, "Table constructor schema snapshot"); err != nil {
		return nil, err
	}
	indexes := make(map[string]int, len(columns))
	for i, column := range columns {
		if column.Name == "" {
			return nil, fmt.Errorf("table column name must not be empty")
		}
		if _, exists := indexes[column.Name]; exists {
			return nil, fmt.Errorf("duplicate table column %q", column.Name)
		}
		indexes[column.Name] = i
	}

	// This constructor owns a detached schema and row slice. Charge both
	// retained containers before allocating either one. Per-row normalized
	// records are charged separately immediately before their construction.
	if err := reserveTableResultSlotsWithReservation(reservation, int64(len(rows)), "Table constructor rows"); err != nil {
		return nil, err
	}
	columnCopy := cloneTableColumns(columns)
	for i := range columnCopy {
		// The structural Type is authoritative when supplied. Keep the legacy
		// TypeName field synchronized at the schema boundary so downstream
		// operators cannot observe contradictory descriptions of one column.
		if columnCopy[i].Type != nil {
			columnCopy[i].TypeName = columnCopy[i].Type.String()
		}
	}

	// Some operators publish a fully typed schema while deliberately deferring
	// validation of a nested payload until it is consumed. Keep the complete
	// schema in the retained table and account for it above, but validate rows
	// against a shallow schema view with only those payload types omitted.
	validationColumns := columnCopy
	var validationSchemaBytes int64
	if len(deferredTypeValidationColumns) > 0 {
		if int64(len(columnCopy)) > int64(^uint64(0)>>1)/24 {
			return nil, fmt.Errorf("Table constructor deferred validation schema size overflow")
		}
		validationSchemaBytes = int64(len(columnCopy)) * 24
		if err := reservation.Reserve(validationSchemaBytes); err != nil {
			return nil, fmt.Errorf("Table constructor deferred validation schema: %w", err)
		}
		validationColumns = append([]TableColumn(nil), columnCopy...)
		for _, name := range deferredTypeValidationColumns {
			index, exists := indexes[name]
			if !exists {
				return nil, fmt.Errorf("Table constructor deferred validation column %q does not exist", name)
			}
			validationColumns[index].Type = nil
		}
	}

	rowCopy := make([]Value, len(rows))
	for rowIndex, row := range rows {
		if err := context.HostContext().Err(); err != nil {
			return nil, fmt.Errorf("table row %d: %w", rowIndex, err)
		}
		normalized, normalizeErr := normalizeTableRowWithIndexes(validationColumns, indexes, row, rowIndex, context, reservation)
		if normalizeErr != nil {
			return nil, normalizeErr
		}
		rowCopy[rowIndex] = normalized
	}
	if validationSchemaBytes > 0 {
		if err := reservation.ReleaseBytes(validationSchemaBytes); err != nil {
			return nil, fmt.Errorf("Table constructor deferred validation schema release: %w", err)
		}
	}
	if finalize != nil {
		if err := finalize(); err != nil {
			return nil, err
		}
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	if releaseOnPublish {
		if err := reservation.Release(); err != nil {
			return nil, fmt.Errorf("Table constructor temporary reservation release: %w", err)
		}
	} else {
		reservation.Detach()
	}
	published = true
	return &Table{columns: columnCopy, rows: rowCopy}, nil
}

// normalizeTableRowWithIndexes normalizes one eager record using a caller-owned
// schema index and reservation. Keeping this primitive shared ensures eager
// construction and streaming validation apply identical field ordering,
// optionality, and structural type checks without constructing a one-row Table.
func normalizeTableRowWithIndexes(columns []TableColumn, indexes map[string]int, row Value, rowIndex int, context *EvaluationContext, reservation *retainedByteReservation) (Value, error) {
	return normalizeTableRowWithIndexesMode(columns, indexes, row, rowIndex, context, reservation, false)
}

// normalizeTableRowForFinalConsumer converts sparse optional omissions to the
// public null placeholder after a row has crossed its last schema-validation
// boundary. Intermediate operators must keep those omissions sparse: an
// optional non-nullable column permits absence, but does not accept an explicit
// null while it is still flowing through a typed pipeline.
func normalizeTableRowForFinalConsumer(columns []TableColumn, indexes map[string]int, row Value, rowIndex int, context *EvaluationContext, reservation *retainedByteReservation) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if row.lazyFields != nil && len(row.lazyFields) < len(columns) {
		if len(row.lazyFields) > int(^uint(0)>>1)/24 {
			return Value{}, fmt.Errorf("table row %d final field staging size overflow", rowIndex)
		}
		// Reserve the temporary eager field vector before forcing lazy fields.
		stagingBytes := int64(len(row.lazyFields)) * 24
		if err := reservation.Reserve(stagingBytes); err != nil {
			return Value{}, fmt.Errorf("table row %d final field staging: %w", rowIndex, err)
		}
		fields, err := row.FieldsWithContext(context)
		if err != nil {
			if releaseErr := reservation.ReleaseBytes(stagingBytes); releaseErr != nil {
				return Value{}, errors.Join(fmt.Errorf("table row %d final field materialization: %w", rowIndex, err), fmt.Errorf("table row %d final field staging release: %w", rowIndex, releaseErr))
			}
			return Value{}, fmt.Errorf("table row %d final field materialization: %w", rowIndex, err)
		}
		eager, eagerErr := RecordValue(fields...)
		if eagerErr != nil {
			if releaseErr := reservation.ReleaseBytes(stagingBytes); releaseErr != nil {
				return Value{}, errors.Join(eagerErr, fmt.Errorf("table row %d final field staging release: %w", rowIndex, releaseErr))
			}
			return Value{}, eagerErr
		}
		normalized, normalizeErr := normalizeTableRowForFinalConsumer(columns, indexes, eager, rowIndex, context, reservation)
		if releaseErr := reservation.ReleaseBytes(stagingBytes); releaseErr != nil {
			return Value{}, errors.Join(normalizeErr, fmt.Errorf("table row %d final field staging release: %w", rowIndex, releaseErr))
		}
		return normalized, normalizeErr
	}
	if fields, ok := row.recordFieldsView(); ok && len(fields) == len(columns) {
		// Iterate has already validated and schema-ordered dense rows. In
		// particular, do not revalidate their optional null placeholders as
		// explicit values against non-nullable types.
		return row, nil
	}
	if indexes == nil {
		indexes = make(map[string]int, len(columns))
		for index, column := range columns {
			indexes[column.Name] = index
		}
	}
	return normalizeTableRowWithIndexes(columns, indexes, row, rowIndex, context, reservation)
}

// normalizeTableRowPreservingSparseOptionalWithIndexes is used only by
// streaming adapters whose output contract preserves omitted optional fields.
// It still validates every present field and rejects missing required fields.
func normalizeTableRowPreservingSparseOptionalWithIndexes(columns []TableColumn, indexes map[string]int, row Value, rowIndex int, context *EvaluationContext, reservation *retainedByteReservation) (Value, error) {
	return normalizeTableRowWithIndexesMode(columns, indexes, row, rowIndex, context, reservation, true)
}

func normalizeTableRowWithIndexesMode(columns []TableColumn, indexes map[string]int, row Value, rowIndex int, context *EvaluationContext, reservation *retainedByteReservation, preserveSparseOptional bool) (normalized Value, resultErr error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if reservation == nil {
		return Value{}, fmt.Errorf("table row %d normalization requires a reservation", rowIndex)
	}
	if err := context.HostContext().Err(); err != nil {
		return Value{}, fmt.Errorf("table row %d: %w", rowIndex, err)
	}
	if row.Kind() != KindRecord {
		return Value{}, fmt.Errorf("table row %d: %w: expected record", rowIndex, ErrTypeMismatch)
	}
	fields, ok := row.recordFieldsView()
	if ok && len(fields) == len(columns) {
		// A schema-ordered eager record is already the immutable normalized
		// representation required by the iterator. Validate its declared types
		// in place and reuse it: rebuilding the same record would add retained
		// and staging reservations for storage that this path does not allocate.
		ordered := true
		for index, column := range columns {
			if fields[index].Name != column.Name {
				ordered = false
				break
			}
		}
		if ordered {
			for _, column := range columns {
				fieldIndex := indexes[column.Name]
				value := fields[fieldIndex].Value
				if !value.IsValid() {
					return Value{}, fmt.Errorf("table row %d column %q contains an invalid value", rowIndex, column.Name)
				}
				if column.Type != nil {
					matches, err := valueMatchesType(value, *column.Type, context)
					if err != nil {
						return Value{}, fmt.Errorf("table row %d column %q: %w", rowIndex, column.Name, err)
					}
					if !matches {
						return Value{}, fmt.Errorf("table row %d column %q: value does not conform to %s: %w", rowIndex, column.Name, column.Type.String(), ErrTypeMismatch)
					}
				}
			}
			return row, nil
		}
	}
	if !ok {
		if tableColumnsRequireMaterialization(columns) {
			materialized, err := row.FieldsWithContext(context)
			if err != nil {
				return Value{}, fmt.Errorf("table row %d: %w", rowIndex, err)
			}
			fields = materialized
		} else {
			// Lazy normalization still allocates a reordered field slice and
			// lazy-record index. Reserve the retained output and temporary
			// staging before constructing either, just as the eager path does.
			// Lazy normalization retains only the fields present in this
			// sparse row. Charge the detached record by that retained field
			// count, not by the full (possibly very wide) table schema.
			retainedFields := int64(len(row.lazyFields))
			if err := reserveTableConversionBytesWithReservation(reservation, 1, retainedFields, "Table row normalization"); err != nil {
				return Value{}, fmt.Errorf("table row %d allocation: %w", rowIndex, err)
			}
			if retainedFields > int64(^uint64(0)>>1)/24 {
				return Value{}, fmt.Errorf("table row %d staging size overflow", rowIndex)
			}
			stagingBytes := retainedFields * 24
			if err := reservation.Reserve(stagingBytes); err != nil {
				return Value{}, fmt.Errorf("table row %d staging allocation: %w", rowIndex, err)
			}
			lazyNormalized, normalizeErr := normalizeLazyTableRowWithIndexes(columns, indexes, row, rowIndex)
			if err := reservation.ReleaseBytes(stagingBytes); err != nil {
				return Value{}, errors.Join(normalizeErr, fmt.Errorf("table row %d staging release: %w", rowIndex, err))
			}
			if normalizeErr != nil {
				return Value{}, normalizeErr
			}
			return lazyNormalized, nil
		}
	}
	// Sparse-preserving adapters retain only fields physically present in
	// the row. The schema-width values workspace below remains separately
	// charged as staging until normalization has completed.
	retainedFields := int64(len(columns))
	if preserveSparseOptional {
		retainedFields = int64(len(fields))
	}
	// 64 bytes of record overhead plus one 24-byte slot per retained field.
	if err := reserveTableConversionBytesWithReservation(reservation, 1, retainedFields, "Table row normalization"); err != nil {
		return Value{}, fmt.Errorf("table row %d allocation: %w", rowIndex, err)
	}
	if int64(len(columns)) > int64(^uint64(0)>>1)/24 {
		return Value{}, fmt.Errorf("table row %d staging size overflow", rowIndex)
	}
	stagingBytes := int64(len(columns)) * 24
	if err := reservation.Reserve(stagingBytes); err != nil {
		return Value{}, fmt.Errorf("table row %d staging allocation: %w", rowIndex, err)
	}
	stagingReserved := true
	defer func() {
		if !stagingReserved {
			return
		}
		if err := reservation.ReleaseBytes(stagingBytes); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("table row %d staging release: %w", rowIndex, err))
			normalized = Value{}
		}
	}()
	values := make([]Value, len(columns))
	for _, field := range fields {
		index, exists := indexes[field.Name]
		if !exists {
			return Value{}, fmt.Errorf("table row %d has unknown column %q", rowIndex, field.Name)
		}
		if !field.Value.IsValid() {
			return Value{}, fmt.Errorf("table row %d column %q contains an invalid value", rowIndex, field.Name)
		}
		values[index] = field.Value
	}
	orderedCapacity := len(columns)
	if preserveSparseOptional {
		orderedCapacity = len(fields)
	}
	ordered := make([]RecordField, 0, orderedCapacity)
	for index, column := range columns {
		value := values[index]
		if !value.IsValid() {
			if !column.Optional {
				return Value{}, fmt.Errorf("table row %d is missing required column %q", rowIndex, column.Name)
			}
			if preserveSparseOptional {
				continue
			}
			value = NullValue()
		} else if column.Type != nil {
			matches, err := valueMatchesType(value, *column.Type, context)
			if err != nil {
				return Value{}, fmt.Errorf("table row %d column %q: %w", rowIndex, column.Name, err)
			}
			if !matches {
				return Value{}, fmt.Errorf("table row %d column %q: value does not conform to %s: %w", rowIndex, column.Name, column.Type.String(), ErrTypeMismatch)
			}
		}
		ordered = append(ordered, RecordField{Name: column.Name, Value: value})
	}
	normalized, resultErr = recordValueOwned(ordered)
	if resultErr == nil {
		// Release staging before the caller transfers the output reservation.
		if err := reservation.ReleaseBytes(stagingBytes); err != nil {
			resultErr = fmt.Errorf("table row %d staging release: %w", rowIndex, err)
			normalized = Value{}
		} else {
			stagingReserved = false
		}
	}
	return normalized, resultErr
}

func normalizeLazyTableRowWithIndexes(columns []TableColumn, indexes map[string]int, row Value, rowIndex int) (Value, error) {
	// Copy only the fields actually present in this projection. A schema-sized
	// slot array wastes memory when a wide source is narrowed to a few columns.
	ordered := append([]LazyRecordField(nil), row.lazyFields...)
	for _, field := range ordered {
		if _, exists := indexes[field.Name]; !exists {
			return Value{}, fmt.Errorf("table row %d has unknown column %q", rowIndex, field.Name)
		}
		if field.Thunk == nil {
			return Value{}, fmt.Errorf("table row %d column %q has no deferred value", rowIndex, field.Name)
		}
	}
	sort.Slice(ordered, func(i, j int) bool {
		return indexes[ordered[i].Name] < indexes[ordered[j].Name]
	})
	for index := 1; index < len(ordered); index++ {
		if ordered[index-1].Name == ordered[index].Name {
			return Value{}, fmt.Errorf("table row %d has duplicate column %q", rowIndex, ordered[index].Name)
		}
	}
	fieldIndex := 0
	for _, column := range columns {
		if fieldIndex < len(ordered) && ordered[fieldIndex].Name == column.Name {
			fieldIndex++
			continue
		}
		if !column.Optional {
			return Value{}, fmt.Errorf("table row %d is missing required column %q", rowIndex, column.Name)
		}
	}
	return lazyRecordValue(ordered), nil
}

// normalizeLazyTableRow reorders a deferred row into schema order without
// forcing any thunk. Deferred rows reach the validating iterator from projection
// and rename pipelines, whose laziness contract forbids evaluating fields the
// caller never requested, so an absent optional column stays absent instead of
// being filled in eagerly.
func normalizeLazyTableRow(columns []TableColumn, row Value, rowIndex int) (Value, error) {
	indexes := make(map[string]int, len(columns))
	for index, column := range columns {
		indexes[column.Name] = index
	}
	return normalizeLazyTableRowWithIndexes(columns, indexes, row, rowIndex)
}

// tableColumnAcceptsNull reports whether an explicit null conforms to the
// column's declared type. Optionality only permits omission; a null still has to
// satisfy a nullable declared type.
func tableColumnAcceptsNull(column TableColumn) bool {
	return column.Type != nil && column.Type.Kind == semantic.TypeNullable
}

// tableColumnsRequireMaterialization reports whether a schema carries structural
// types. Conformance checking has to evaluate the deferred field, so those
// schemas cannot be normalized lazily.
func tableColumnsRequireMaterialization(columns []TableColumn) bool {
	for _, column := range columns {
		if column.Type != nil {
			return true
		}
	}
	return false
}

// newTableFromNormalizedRowsWithContext adopts rows that an eager Table.From*
// converter has already constructed in schema order. The converter has charged
// each retained row slot and Record allocation before appending it; this helper
// owns only the detached schema snapshot and validates row shape/types without
// rebuilding the records.
// newTableAdoptingRowsWithContext publishes rows already owned by an eager
// operator. Unlike the public constructors, it does not normalize or revalidate
// source records against required-column presence: row-preserving operators
// such as Distinct must not rewrite or reject sparse source records.
func newTableAdoptingRowsWithContext(columns []TableColumn, rows []Value, context *EvaluationContext) (*Table, error) {
	return newTableAdoptingRowsWithContextMode(columns, rows, context, false)
}

// newTableAdoptingRowsWithContextAndPayload preserves sparse physical records
// while independently charging their retained Record/field-vector payloads.
// NestedJoin uses this after restoring omitted optional fields: normalizing
// through newTableWithContext would synthesize explicit NULL fields again.
func newTableAdoptingRowsWithContextAndPayload(columns []TableColumn, rows []Value, context *EvaluationContext) (*Table, error) {
	return newTableAdoptingRowsWithContextMode(columns, rows, context, true)
}

func newTableAdoptingRowsWithContextMode(columns []TableColumn, rows []Value, context *EvaluationContext, reservePayload bool) (_ *Table, resultErr error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	reservation := newRetainedByteReservation(context)
	published := false
	defer func() {
		if !published {
			releaseReservationAndJoin(reservation, "Table row adoption rollback", &resultErr)
		}
	}()
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	if len(columns) == 0 && len(rows) != 0 {
		return nil, fmt.Errorf("table with rows requires at least one column")
	}
	if err := reservation.ReserveSchema(int64(len(columns)), "Table row adoption schema lookup"); err != nil {
		return nil, err
	}
	lookupBytes := int64(len(columns)) * 64
	if err := reservation.Reserve(lookupBytes); err != nil {
		return nil, fmt.Errorf("Table row adoption schema lookup: %w", err)
	}
	if err := reserveTableColumnsSchema(reservation, columns, "Table row adoption schema snapshot"); err != nil {
		return nil, err
	}
	indexes := make(map[string]int, len(columns))
	for index, column := range columns {
		if column.Name == "" {
			return nil, fmt.Errorf("table column name must not be empty")
		}
		if _, exists := indexes[column.Name]; exists {
			return nil, fmt.Errorf("duplicate table column %q", column.Name)
		}
		indexes[column.Name] = index
	}
	// The lookup map is temporary constructor workspace, not retained table
	// state. Refund its reservation as soon as schema validation is complete;
	// only the detached schema snapshot and row/payload storage remain charged.
	indexes = nil
	if err := reservation.ReleaseBytes(lookupBytes); err != nil {
		return nil, fmt.Errorf("Table row adoption schema lookup release: %w", err)
	}
	if err := reserveTableResultSlotsWithReservation(reservation, int64(len(rows)), "Table row adoption rows"); err != nil {
		return nil, err
	}
	if reservePayload {
		for rowIndex, row := range rows {
			if row.Kind() != KindRecord {
				return nil, fmt.Errorf("Table row adoption row %d: expected record", rowIndex)
			}
			fields, ok := row.recordFieldsView()
			fieldCount := len(fields)
			if !ok {
				// A detached NestedJoin row may intentionally retain lazy payload
				// thunks. Its physical field vector is already available without
				// evaluating those thunks; accounting must not force values merely
				// to discover the retained slot count.
				if row.lazyFields != nil {
					fieldCount = len(row.lazyFields)
				} else {
					var fieldsErr error
					fields, fieldsErr = row.FieldsWithContext(context)
					if fieldsErr != nil {
						return nil, fmt.Errorf("Table row adoption row %d fields: %w", rowIndex, fieldsErr)
					}
					fieldCount = len(fields)
				}
			}
			if err := reserveTableConversionBytesWithReservation(
				reservation, 1, int64(fieldCount), "Table row adoption payload",
			); err != nil {
				return nil, fmt.Errorf("Table row adoption row %d payload: %w", rowIndex, err)
			}
		}
	}
	columnCopy := cloneTableColumns(columns)
	for index := range columnCopy {
		if columnCopy[index].Type != nil {
			columnCopy[index].TypeName = columnCopy[index].Type.String()
		}
	}
	reservation.Detach()
	published = true
	return &Table{columns: columnCopy, rows: rows}, nil
}

func newTableFromNormalizedRowsWithContext(columns []TableColumn, rows []Value, context *EvaluationContext) (_ *Table, resultErr error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// Schema snapshots and validation bitmaps are part of the constructor's
	// temporary ownership. Roll them back if validation or cancellation fails.
	reservation := newRetainedByteReservation(context)
	published := false
	defer func() {
		if !published {
			releaseReservationAndJoin(reservation, "Table normalized-row constructor rollback", &resultErr)
		}
	}()
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	if len(columns) == 0 && len(rows) != 0 {
		return nil, fmt.Errorf("table with rows requires at least one column")
	}
	// Reserve the lookup index and detached schema snapshot before either
	// structure is allocated. The eager adoption path must follow the same
	// accounting contract as newTableWithContext.
	if err := reservation.ReserveSchema(int64(len(columns)), "Table constructor schema lookup"); err != nil {
		return nil, err
	}
	if err := reserveTableColumnsSchema(reservation, columns, "Table constructor schema snapshot"); err != nil {
		return nil, err
	}
	indexes := make(map[string]int, len(columns))
	for i, column := range columns {
		if column.Name == "" {
			return nil, fmt.Errorf("table column name must not be empty")
		}
		if _, exists := indexes[column.Name]; exists {
			return nil, fmt.Errorf("duplicate table column %q", column.Name)
		}
		indexes[column.Name] = i
	}
	columnCopy := cloneTableColumns(columns)
	for i := range columnCopy {
		if columnCopy[i].Type != nil {
			columnCopy[i].TypeName = columnCopy[i].Type.String()
		}
	}
	for rowIndex, row := range rows {
		if err := context.HostContext().Err(); err != nil {
			return nil, fmt.Errorf("table row %d: %w", rowIndex, err)
		}
		if row.Kind() != KindRecord {
			return nil, fmt.Errorf("table row %d: %w: expected record", rowIndex, ErrTypeMismatch)
		}
		// Validation is read-only, so inspect the immutable record storage
		// directly instead of allocating a Fields() copy for every row. A
		// deferred row is validated by name only; forcing it here would
		// evaluate fields the operator chain deliberately kept unevaluated.
		fields, ok := row.recordFieldsView()
		if !ok {
			if tableColumnsRequireMaterialization(columnCopy) {
				materialized, materializeErr := row.FieldsWithContext(context)
				if materializeErr != nil {
					return nil, fmt.Errorf("table row %d: %w", rowIndex, materializeErr)
				}
				fields = materialized
			} else {
				// Deferred validation copies and sorts the source lazy-field slice.
				// Account for that temporary staging before allocating it, then
				// release the staging charge before moving to the next row.
				if int64(len(row.lazyFields)) > int64(^uint64(0)>>1)/24 {
					return nil, fmt.Errorf("table row %d deferred validation staging size overflow", rowIndex)
				}
				stagingBytes := int64(len(row.lazyFields)) * 24
				if err := reservation.Reserve(stagingBytes); err != nil {
					return nil, fmt.Errorf("table row %d deferred validation staging: %w", rowIndex, err)
				}
				_, normalizeErr := normalizeLazyTableRowWithIndexes(columnCopy, indexes, row, rowIndex)
				if releaseErr := reservation.ReleaseBytes(stagingBytes); releaseErr != nil {
					return nil, errors.Join(normalizeErr, fmt.Errorf("table row %d deferred validation staging release: %w", rowIndex, releaseErr))
				}
				if normalizeErr != nil {
					return nil, normalizeErr
				}
				continue
			}
		}
		// Keep small presence bitmaps in fixed local storage: they are
		// bounded scratch space, not retained constructor state. Larger schemas
		// use a heap bitmap and must reserve its bytes before allocation.
		var localPresence [64]bool
		var present []bool
		bitmapBytes := int64(0)
		if len(columnCopy) <= len(localPresence) {
			present = localPresence[:len(columnCopy)]
		} else {
			bitmapBytes = int64(len(columnCopy))
			if err := reservation.Reserve(bitmapBytes); err != nil {
				return nil, fmt.Errorf("table row %d validation bitmap: %w", rowIndex, err)
			}
			present = make([]bool, len(columnCopy))
		}
		for _, field := range fields {
			index, exists := indexes[field.Name]
			if !exists {
				return nil, fmt.Errorf("table row %d has unknown column %q", rowIndex, field.Name)
			}
			if present[index] {
				return nil, fmt.Errorf("table row %d has duplicate column %q", rowIndex, field.Name)
			}
			if !field.Value.IsValid() {
				return nil, fmt.Errorf("table row %d column %q contains an invalid value", rowIndex, field.Name)
			}
			present[index] = true
			column := columnCopy[index]
			if column.Type != nil {
				matches, err := valueMatchesType(field.Value, *column.Type, context)
				if err != nil {
					return nil, fmt.Errorf("table row %d column %q: %w", rowIndex, field.Name, err)
				}
				if !matches {
					return nil, fmt.Errorf("table row %d column %q: value does not conform to %s: %w", rowIndex, field.Name, column.Type.String(), ErrTypeMismatch)
				}
			}
		}
		for index, column := range columnCopy {
			if !present[index] && !column.Optional {
				return nil, fmt.Errorf("table row %d is missing required column %q", rowIndex, column.Name)
			}
		}
		// The presence bitmap is temporary validation storage, not part of the
		// adopted table. Release its budget before validating the next row so
		// memory accounting reflects peak live storage rather than total rows.
		if bitmapBytes > 0 {
			if err := reservation.ReleaseBytes(bitmapBytes); err != nil {
				return nil, fmt.Errorf("table row %d validation bitmap release: %w", rowIndex, err)
			}
		}
	}
	reservation.Detach()
	published = true
	return &Table{columns: columnCopy, rows: rows}, nil
}

// TableFromRecords infers an ordered schema from the first record and requires
// subsequent records to have the same field set.
func TableFromRecords(rows []Value) (*Table, error) {
	if len(rows) == 0 {
		return NewTable(nil, nil)
	}
	fields, ok := rows[0].Fields()
	if !ok {
		return nil, fmt.Errorf("first table row must be a materialized record")
	}
	columns := make([]TableColumn, len(fields))
	for i, field := range fields {
		columns[i] = TableColumn{Name: field.Name, TypeName: "any"}
	}
	return NewTable(columns, rows)
}

func cloneStringMap(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	result := make(map[string]string, len(values))
	for key, value := range values {
		result[key] = value
	}
	return result
}

func (t *Table) clone() *Table {
	if t == nil {
		return nil
	}
	var planNodes []TablePlanNode
	if len(t.planSourceNodes) > 0 {
		planNodes = make([]TablePlanNode, len(t.planSourceNodes))
		for i := range t.planSourceNodes {
			planNodes[i] = cloneTablePlanNode(t.planSourceNodes[i])
		}
	}
	return &Table{columns: cloneTableColumns(t.columns), versionState: t.ensureVersionState(), changeSet: cloneTableChangeSet(t.changeSet), rows: append([]Value(nil), t.rows...), iteratorFactory: t.iteratorFactory, viewHandlers: t.viewHandlers, distinctSource: t.distinctSource, filterSource: t.filterSource, filterPredicates: append([]Value(nil), t.filterPredicates...), projectionSource: t.projectionSource, projectionNames: append([]string(nil), t.projectionNames...), renameSource: t.renameSource, renameNames: cloneStringMap(t.renameNames), windowSource: t.windowSource, windowOffset: t.windowOffset, windowLimit: t.windowLimit, planOperation: t.planOperation, planDetails: t.planDetails, planSources: append([]*Table(nil), t.planSources...), planSourceNodes: planNodes, columnLineage: cloneColumnLineage(t.columnLineage), preserveSparseOptionalRows: t.preserveSparseOptionalRows}
}

func (t *Table) Columns() []TableColumn {
	if t == nil {
		return nil
	}
	return cloneTableColumns(t.columns)
}

// RowCount reports only materialized rows. Use CountRows to consume lazy tables.
func (t *Table) RowCount() int {
	if t == nil {
		return 0
	}
	return len(t.rows)
}

func (t *Table) ColumnNames() []string {
	if t == nil {
		return nil
	}
	names := make([]string, len(t.columns))
	for i, column := range t.columns {
		names[i] = column.Name
	}
	return names
}

func (t *Table) Rows() []Value {
	if t == nil {
		return nil
	}
	return append([]Value(nil), t.rows...)
}

// ToRecords returns the row records as an M list. Materialized tables share
// their immutable row storage; lazy tables yield the same repeatable, cached
// list adapter used by the Table.ToRecords standard-library binding, so that
// ToRecords stays a consumption boundary for both table shapes.
func (t *Table) ToRecords() Value {
	if t == nil {
		return ListValue()
	}
	if t.iteratorFactory != nil {
		records, err := t.ToRecordsWithContext(nil)
		if err != nil {
			return ListValue()
		}
		return records
	}
	return listValueOwned(t.rows)
}

// SelectRows applies a predicate to rows in source order.
// SelectRows evaluates a predicate through the shared lazy iterator pipeline,
// then materializes the result for compatibility with the eager API.
func (t *Table) SelectRows(context *EvaluationContext, predicate Value) (*Table, error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	lazy, err := t.SelectRowsLazy(predicate)
	if err != nil {
		return nil, err
	}
	return lazy.Materialize(context, 0)
}

// AddColumn computes a new value for each row and appends the column to schema.
// AddColumn evaluates a generator through the shared lazy iterator pipeline,
// then materializes the result for compatibility with the eager API.
func (t *Table) AddColumn(context *EvaluationContext, name string, generator Value) (*Table, error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	lazy, err := t.AddColumnLazy(name, generator)
	if err != nil {
		return nil, err
	}
	return lazy.Materialize(context, 0)
}

// JoinKind selects which key matches are retained by a nested join.
type JoinKind int

const (
	JoinKindInner JoinKind = iota
	JoinKindLeftOuter
	JoinKindRightOuter
	JoinKindFullOuter
	JoinKindLeftAnti
	JoinKindRightAnti
	JoinKindLeftSemi
	JoinKindRightSemi
)

// NestedJoin matches rows using one or more key columns. The result contains
// all left columns plus a nested-table column holding matching right rows.
// Key columns are paired by position and may have different names.
func (t *Table) NestedJoin(context *EvaluationContext, right *Table, leftKeys, rightKeys []string, newColumn string, kind JoinKind, keyComparers ...[]Value) (result *Table, resultErr error) {
	if t == nil || right == nil {
		return nil, fmt.Errorf("Table.NestedJoin requires two tables")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	reservations := make([]*retainedByteReservation, 0, 4)
	defer func() {
		if cleanupErr := releaseRetainedReservations(reservations, "Table.NestedJoin"); cleanupErr != nil {
			resultErr = errors.Join(resultErr, cleanupErr)
			result = nil
		}
	}()
	if len(leftKeys) == 0 || len(leftKeys) != len(rightKeys) {
		return nil, fmt.Errorf("Table.NestedJoin requires equally sized, non-empty key lists")
	}
	if newColumn == "" {
		return nil, fmt.Errorf("Table.NestedJoin output column name must not be empty")
	}
	// NestedJoin keeps the left row and stores its matching right rows in the
	// nested column. LeftSemi therefore has a well-defined representation;
	// RightSemi does not, because it would require changing the outer row side.
	if kind < JoinKindInner || kind > JoinKindLeftSemi {
		return nil, fmt.Errorf("unsupported nested join kind %d", kind)
	}
	if len(keyComparers) > 1 {
		return nil, fmt.Errorf("Table.NestedJoin accepts at most one keyEqualityComparers list")
	}
	var comparers []Value
	if len(keyComparers) == 1 {
		comparers = keyComparers[0]
	}
	if len(comparers) > 0 && len(comparers) != len(leftKeys) {
		return nil, fmt.Errorf("Table.NestedJoin keyEqualityComparers must contain one comparer per key column")
	}
	for i, comparer := range comparers {
		if comparer.Kind() != KindFunction {
			return nil, fmt.Errorf("Table.NestedJoin keyEqualityComparers[%d] must be a function", i)
		}
	}
	left, leftSnapshotReservation, err := t.materializeWithReservation(context, 0)
	// materializeWithReservation may return a live token when its rollback
	// refund fails. Register ownership before inspecting the operation error
	// so NestedJoin's deferred cleanup can retry that refund.
	reservations = append(reservations, leftSnapshotReservation)
	if err != nil {
		return nil, err
	}
	// NestedJoin needs eager right-side keys and stable row membership, but
	// must not force unrelated lazy payload columns. Use an execution-only
	// schema with all structural types cleared: the generic row normalizer
	// otherwise materializes every field when even a key column is typed.
	// Validate key types explicitly after key access; defer non-key validation
	// until the nested payload is consumed. The source schema remains untouched.
	rightForMaterialization := *right
	rightForMaterialization.columns = cloneTableColumns(right.columns)
	for index := range rightForMaterialization.columns {
		// Any typed column makes the generic row normalizer materialize the
		// entire lazy record. Clear every type in this execution-only schema so
		// non-key payload thunks remain deferred; key types are checked explicitly
		// after key access has forced only the key fields.
		rightForMaterialization.columns[index].Type = nil
	}
	rightMaterialized, rightSnapshotReservation, err := rightForMaterialization.materializeWithReservation(context, 0)
	// The right-side failure is independent of the already-owned left
	// snapshot; retain its rollback token in the same cleanup stack as well.
	reservations = append(reservations, rightSnapshotReservation)
	if err != nil {
		return nil, err
	}
	for i := range leftKeys {
		if tableColumnIndex(left.columns, leftKeys[i]) < 0 {
			return nil, fmt.Errorf("unknown left join key column %q", leftKeys[i])
		}
		if tableColumnIndex(rightMaterialized.columns, rightKeys[i]) < 0 {
			return nil, fmt.Errorf("unknown right join key column %q", rightKeys[i])
		}
	}
	// The execution-only schema above deliberately omits all type metadata to
	// preserve lazy payloads. Validate right key columns here, forcing only the
	// fields required to construct the invocation-local index.
	for rowIndex, row := range rightMaterialized.rows {
		for _, name := range rightKeys {
			column := right.columns[tableColumnIndex(right.columns, name)]
			if column.Type == nil {
				continue
			}
			value, found, fieldErr := row.FieldWithContext(name, context)
			if fieldErr != nil {
				return nil, fmt.Errorf("Table.NestedJoin right row %d column %q: %w", rowIndex, name, fieldErr)
			}
			if !found {
				return nil, fmt.Errorf("Table.NestedJoin right row %d is missing key column %q", rowIndex, name)
			}
			matches, typeErr := valueMatchesType(value, *column.Type, context)
			if typeErr != nil {
				return nil, fmt.Errorf("Table.NestedJoin right row %d column %q: %w", rowIndex, name, typeErr)
			}
			if !matches {
				return nil, fmt.Errorf("Table.NestedJoin right row %d column %q: value does not conform to %s: %w", rowIndex, name, column.Type.String(), ErrTypeMismatch)
			}
		}
	}
	for _, column := range left.columns {
		if column.Name == newColumn {
			return nil, fmt.Errorf("join output column %q already exists", newColumn)
		}
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}

	// Build a hash index for the common scalar key domain. Complex values
	// deliberately use the equality-scan fallback: their equality may force
	// lazy evaluation and must not be approximated by string formatting.
	needsRightTracking := kind == JoinKindRightOuter || kind == JoinKindFullOuter || kind == JoinKindRightAnti
	var rightMatched []bool
	// NestedJoin's hash index is invocation-local: unlike StreamJoin, no
	// iterator retains it after this function returns. Keep every index charge
	// in a temporary working set and release it on both success and failure.
	indexWorkingSet := newTableWorkingSet(context)
	reservations = append(reservations, indexWorkingSet.reservation)
	reserveIndexBytes := indexWorkingSet.Reserve
	if needsRightTracking {
		trackingBytes, sizeErr := tableJoinMatchTrackingBytes(len(rightMaterialized.rows))
		if sizeErr != nil {
			return nil, sizeErr
		}
		if err := reserveIndexBytes(trackingBytes); err != nil {
			return nil, err
		}
		rightMatched = make([]bool, len(rightMaterialized.rows))
	}
	// Comparers cannot share the scalar-key hash index. In that case build
	// one budget-accounted candidate ordinal slice and reuse it for each probe.
	var buckets map[string][]int
	var compositeRows []int
	var allRightRows []int
	if len(comparers) > 0 {
		if err := indexWorkingSet.ReserveItems(len(rightMaterialized.rows), tableHashIndexRowSlotBytes); err != nil {
			return nil, err
		}
		allRightRows = make([]int, len(rightMaterialized.rows))
		for i := range allRightRows {
			if err := context.HostContext().Err(); err != nil {
				return nil, err
			}
			allRightRows[i] = i
		}
	} else {
		// Account for fixed hash-map and fallback-slice metadata before
		// allocating either structure or forcing any right-side key values.
		if err := reserveIndexBytes(64); err != nil {
			return nil, err
		}
		buckets = make(map[string][]int)
		for ri, row := range rightMaterialized.rows {
			if err := context.HostContext().Err(); err != nil {
				return nil, err
			}
			key, ok, keyErr := tableRowKey(row, rightKeys, context)
			if keyErr != nil {
				return nil, fmt.Errorf("Table.NestedJoin right row %d: %w", ri, keyErr)
			}
			if !ok {
				nextCapacity, chargeBytes, estimateErr := tableIndexAppendReservation(len(compositeRows), cap(compositeRows), tableHashIndexRowSlotBytes)
				if estimateErr != nil {
					return nil, estimateErr
				}
				if err := reserveIndexBytes(chargeBytes); err != nil {
					return nil, err
				}
				if len(compositeRows) == cap(compositeRows) {
					grown := make([]int, len(compositeRows), nextCapacity)
					copy(grown, compositeRows)
					compositeRows = grown
				}
				compositeRows = append(compositeRows, ri)
				continue
			}
			bucket := buckets[key]
			nextCapacity, chargeBytes, estimateErr := tableIndexAppendReservation(len(bucket), cap(bucket), tableHashIndexRowSlotBytes)
			if estimateErr != nil {
				return nil, estimateErr
			}
			if _, exists := buckets[key]; !exists {
				entryBytes := tableHashIndexKeyEntryBytes(key)
				const maxInt64 = int64(^uint64(0) >> 1)
				if chargeBytes > maxInt64-entryBytes {
					chargeBytes = maxInt64
				} else {
					chargeBytes += entryBytes
				}
			}
			if err := reserveIndexBytes(chargeBytes); err != nil {
				return nil, err
			}
			if len(bucket) == cap(bucket) {
				grown := make([]int, len(bucket), nextCapacity)
				copy(grown, bucket)
				bucket = grown
			}
			buckets[key] = append(bucket, ri)
		}
	}
	outputRows := make([]Value, 0)
	for li, leftRow := range left.rows {
		if err := context.HostContext().Err(); err != nil {
			return nil, err
		}
		matches := make([]Value, 0)
		var matchesBytes int64
		var candidates []int
		if len(comparers) > 0 {
			candidates = allRightRows
		} else {
			key, hashable, keyErr := tableRowKey(leftRow, leftKeys, context)
			if keyErr != nil {
				return nil, fmt.Errorf("Table.NestedJoin left row %d: %w", li, keyErr)
			}
			if hashable {
				candidates = buckets[key]
			} else {
				candidates = compositeRows
			}
		}
		for _, ri := range candidates {
			if err := context.HostContext().Err(); err != nil {
				return nil, err
			}
			rightRow := rightMaterialized.rows[ri]
			equal, compareErr := tableRowsMatchWithComparers(leftRow, rightRow, leftKeys, rightKeys, comparers, context)
			if compareErr != nil {
				return nil, fmt.Errorf("Table.NestedJoin left row %d right row %d: %w", li, ri, compareErr)
			}
			if equal {
				if err := context.consumeRows(1); err != nil {
					return nil, err
				}
				nextCapacity, chargeBytes, estimateErr := tableIndexAppendReservation(len(matches), cap(matches), tableHashIndexRowSlotBytes)
				if estimateErr != nil {
					return nil, estimateErr
				}
				const maxInt64 = int64(^uint64(0) >> 1)
				if chargeBytes > maxInt64-matchesBytes {
					return nil, fmt.Errorf("Table.NestedJoin match staging size overflow")
				}
				if err := reserveIndexBytes(chargeBytes); err != nil {
					return nil, err
				}
				matchesBytes += chargeBytes
				if len(matches) == cap(matches) {
					grown := make([]Value, len(matches), nextCapacity)
					copy(grown, matches)
					matches = grown
				}
				matches = append(matches, rightRow)
				if rightMatched != nil {
					rightMatched[ri] = true
				}
			}
		}
		include := len(matches) > 0
		switch kind {
		case JoinKindInner, JoinKindLeftOuter, JoinKindFullOuter:
			include = len(matches) > 0 || kind != JoinKindInner
		case JoinKindLeftAnti:
			include = len(matches) == 0
		case JoinKindLeftSemi:
			include = len(matches) > 0
		case JoinKindRightOuter:
			include = len(matches) > 0
		case JoinKindRightAnti:
			include = false
		}
		if !include {
			// Anti/semi and right-side joins can discard this left row after
			// building its candidate matches. Refund that temporary slice
			// before advancing so later rows are charged only for live memory.
			if matchesBytes > 0 {
				if releaseErr := indexWorkingSet.reservation.ReleaseBytes(matchesBytes); releaseErr != nil {
					return nil, fmt.Errorf("Table.NestedJoin discarded match staging release: %w", releaseErr)
				}
			}
			continue
		}
		// NestedJoin keeps unmatched left rows with an empty nested table.
		// Expanding that table therefore emits no right-side row; synthesizing
		// an all-NULL right row here would turn NestedJoin into a flat outer
		// join and change the established nested-table contract.
		nestedRows := matches
		if kind == JoinKindLeftAnti {
			nestedRows = nil
		}
		restoredRows, restoreErr := nestedJoinRowsRestoreOptionalAbsence(right.columns, nestedRows, context)
		if restoreErr != nil {
			return nil, restoreErr
		}
		nested, nestedErr := newTableAdoptingRowsWithContextAndPayload(right.columns, restoredRows, context)
		if nestedErr != nil {
			return nil, nestedErr
		}

		// The per-left-row match slice is temporary staging. Account for its
		// capacity while it is live, then release that charge once the nested
		// Table has adopted its own detached row storage.
		if matchesBytes > 0 {
			if releaseErr := indexWorkingSet.reservation.ReleaseBytes(matchesBytes); releaseErr != nil {
				return nil, fmt.Errorf("Table.NestedJoin match staging release: %w", releaseErr)
			}
		}
		fields, fieldErr := leftRow.FieldsWithContext(context)
		if fieldErr != nil {
			return nil, fmt.Errorf("Table.NestedJoin left row %d output fields: %w", li, fieldErr)
		}
		fields = append(fields, RecordField{Name: newColumn, Value: tableValueOwned(nested)})
		row, rowErr := RecordValue(fields...)
		if rowErr != nil {
			return nil, rowErr
		}
		if err := context.consumeRows(1); err != nil {
			return nil, err
		}
		outputRows = append(outputRows, row)
	}
	if kind == JoinKindRightOuter || kind == JoinKindFullOuter || kind == JoinKindRightAnti {
		for ri, rightRow := range rightMaterialized.rows {
			if err := context.HostContext().Err(); err != nil {
				return nil, err
			}
			if rightMatched[ri] {
				continue
			}
			if kind != JoinKindRightAnti && kind != JoinKindRightOuter && kind != JoinKindFullOuter {
				continue
			}
			fields := make([]RecordField, 0, len(left.columns)+1)
			for _, column := range left.columns {
				fields = append(fields, RecordField{Name: column.Name, Value: NullValue()})
			}
			// A right-only match is represented by a synthetic left row whose
			// nested column contains the unmatched right row.

			restoredRows, restoreErr := nestedJoinRowsRestoreOptionalAbsence(right.columns, []Value{rightRow}, context)
			if restoreErr != nil {
				return nil, restoreErr
			}
			nested, nestedErr := newTableAdoptingRowsWithContextAndPayload(right.columns, restoredRows, context)
			if nestedErr != nil {
				return nil, nestedErr
			}
			fields = append(fields, RecordField{Name: newColumn, Value: tableValueOwned(nested)})
			row, rowErr := RecordValue(fields...)
			if rowErr != nil {
				return nil, rowErr
			}
			if err := context.consumeRows(1); err != nil {
				return nil, err
			}
			outputRows = append(outputRows, row)
		}
	}
	// Right/full outer and right anti joins synthesize left-side fields
	// with null values for right-only rows. Reflect that in the outer schema.
	// Left.Columns returns a detached schema and deep-copies nested type
	// graphs. Keep that temporary workspace separately budgeted from the
	// final NestedJoin output schema.
	leftSchemaStaging := newRetainedByteReservation(context)
	reservations = append(reservations, leftSchemaStaging)
	if err := reserveTableColumnsSchema(leftSchemaStaging, left.columns, "Table.NestedJoin left schema snapshot"); err != nil {
		return nil, err
	}
	leftOutputColumns := left.Columns()
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	if kind == JoinKindRightOuter || kind == JoinKindFullOuter || kind == JoinKindRightAnti {
		leftOutputColumns = nullableJoinColumns(leftOutputColumns)
	}

	rowFields := make([]semantic.TypeField, 0, len(rightMaterialized.columns))
	for _, column := range right.columns {
		columnType := semanticTypeFromName(column.TypeName)
		if column.Type != nil {
			columnType = cloneType(*column.Type)
		}
		// NestedJoin stores the original right rows in a nested table. An
		// unmatched outer row receives an empty nested table, not a synthetic
		// NULL right row, so the nested row schema remains unchanged.
		rowFields = append(rowFields, semantic.TypeField{Name: column.Name, Type: columnType, Optional: column.Optional})
	}
	rowType := semantic.Type{Kind: semantic.TypeRecord, Fields: rowFields}
	nestedType := semantic.Type{Kind: semantic.TypeTable, Row: &rowType}
	columns := append(leftOutputColumns, TableColumn{Name: newColumn, TypeName: nestedType.String(), Type: &nestedType})
	// The nested rows originate from rightMaterialized, whose iterator has
	// already enforced the right input schema. Rechecking the newly assembled
	// table-valued column here would recursively materialize every nested row
	// and force unrelated lazy payload fields during NestedJoin itself. Keep
	// the structural type in the published schema, but defer its value check
	// until a consumer actually reads or expands the nested table.
	result, resultErr = newTableWithContext(columns, outputRows, context, newColumn)
	if resultErr != nil {
		return nil, resultErr
	}

	// NestedJoin is an eager, blocking operator, but it still participates in
	// the table plan graph. Preserve both inputs so downstream expansion can
	// trace the nested payload column back to the right-hand table.
	result.planOperation = "NestedJoin"
	result.planDetails = fmt.Sprintf("kind=%d leftKeys=%v rightKeys=%v nestedColumn=%s", kind, leftKeys, rightKeys, newColumn)
	// NestedJoin is eager: preserve input plan metadata without retaining either
	// input Table and its materialized rows.
	result.planSourceNodes = []TablePlanNode{t.Plan(), right.Plan()}
	for _, column := range leftOutputColumns {
		result.columnLineage = append(result.columnLineage, ColumnLineage{
			OutputName: column.Name, SourceName: column.Name, SourceOperation: "NestedJoin",
			SourceInputIndex: 0,
			Sources:          []ColumnLineageSource{{InputIndex: 0, ColumnName: column.Name, Operation: "NestedJoin"}},
		})
	}
	rightSources := make([]ColumnLineageSource, 0, len(rightMaterialized.columns))
	rightColumnNames := make([]string, 0, len(rightMaterialized.columns))
	for _, column := range rightMaterialized.columns {
		rightSources = append(rightSources, ColumnLineageSource{
			InputIndex: 1, ColumnName: column.Name, Operation: "NestedJoin",
			// Path identifies the field inside the nested table value. Expand
			// operators can preserve this selector instead of treating the
			// entire right input as an undifferentiated dependency set.
			Path: []string{column.Name},
		})
		rightColumnNames = append(rightColumnNames, column.Name)
	}
	result.columnLineage = append(result.columnLineage, ColumnLineage{
		OutputName: newColumn, SourceName: newColumn, SourceOperation: "NestedJoin",
		SourceInputIndex: 1, SourceColumns: rightColumnNames, Sources: rightSources,
	})
	return result, nil
}

// nestedJoinRowsRestoreOptionalAbsence reverses the NULL sentinel used by
// materialized tables for omitted optional, non-nullable columns. NestedJoin
// rebuilds right-side tables, so carrying that sentinel as an explicit value
// would incorrectly fail the nested table's structural type check.
func nestedJoinRowsRestoreOptionalAbsence(columns []TableColumn, rows []Value, context *EvaluationContext) ([]Value, error) {
	optionalNonNullable := make(map[string]struct{})
	for _, column := range columns {
		if column.Optional && !tableColumnAcceptsNull(column) {
			optionalNonNullable[column.Name] = struct{}{}
		}
	}
	if len(optionalNonNullable) == 0 {
		return rows, nil
	}
	restored := make([]Value, len(rows))
	for rowIndex, row := range rows {
		fields, eager := row.recordFieldsView()
		if !eager {
			// Preserve deferred payloads exactly as stored. Missing optional
			// fields are already absent from the lazy field vector; inspecting
			// their values here would force unrelated payload thunks.
			if row.lazyFields != nil {
				restored[rowIndex] = row
				continue
			}
			loadedFields, fieldErr := row.FieldsWithContext(context)
			if fieldErr != nil {
				return nil, fmt.Errorf("Table.NestedJoin nested row %d fields: %w", rowIndex, fieldErr)
			}
			fields = loadedFields
		}
		kept := make([]RecordField, 0, len(fields))
		for _, field := range fields {
			if _, optional := optionalNonNullable[field.Name]; optional && field.Value.Kind() == KindNull {
				continue
			}
			kept = append(kept, field)
		}
		restoredRow, recordErr := RecordValue(kept...)
		if recordErr != nil {
			return nil, fmt.Errorf("Table.NestedJoin nested row %d: %w", rowIndex, recordErr)
		}
		restored[rowIndex] = restoredRow
	}
	return restored, nil
}

func tableColumnIndex(columns []TableColumn, name string) int {
	for i, column := range columns {
		if column.Name == name {
			return i
		}
	}
	return -1
}

// tableValuesKey creates an unambiguous canonical key for scalar M values.
// Unsupported composite kinds return ok=false and are handled by equality scans.
// writeTableValueKey appends one scalar value using the stable, type-tagged
// key encoding shared by row and value-slice key extraction. Composite values
// are deliberately left to semantic equality.
func writeTableValueKey(builder *strings.Builder, value Value) (bool, error) {
	var kind byte
	var payload string
	switch value.Kind() {
	case KindNull:
		kind = 'n'
	case KindLogical:
		kind = 'b'
		v, _ := value.Logical()
		if v {
			payload = "1"
		} else {
			payload = "0"
		}
	case KindNumber:
		v, ok := value.Number()
		if !ok {
			return false, fmt.Errorf("invalid numeric key")
		}
		// big.Rat.RatString builds intermediate numerator/denominator strings.
		// Append the canonical rational representation directly into a local
		// buffer so ordinary numeric join keys avoid those temporary strings.
		var numericBuffer [128]byte
		numericPayload := v.Num().Append(numericBuffer[:0], 10)
		if !v.IsInt() {
			numericPayload = append(numericPayload, '/')
			numericPayload = v.Denom().Append(numericPayload, 10)
		}
		builder.WriteByte('d')
		var lengthBuffer [20]byte
		encodedLength := strconv.AppendInt(lengthBuffer[:0], int64(len(numericPayload)), 10)
		builder.Write(encodedLength)
		builder.WriteByte(':')
		builder.Write(numericPayload)
		return true, nil
	case KindText:
		kind = 't'
		v, _ := value.Text()
		payload = v
	default:
		return false, nil
	}
	builder.WriteByte(kind)
	// Encode the byte length directly into a small stack buffer. Itoa creates
	// a temporary string for every key component, which is avoidable here.
	var lengthBuffer [20]byte
	encodedLength := strconv.AppendInt(lengthBuffer[:0], int64(len(payload)), 10)
	builder.Write(encodedLength)
	builder.WriteByte(':')
	builder.WriteString(payload)
	return true, nil
}

// Unsupported composite kinds return ok=false and are handled by equality scans.
// tableKeyBuilderInitialCapacity reserves the fixed framing overhead for a
// key vector up front. Variable-length text and rational payloads may still
// grow the builder, but high-arity scalar keys avoid repeated small growths.
func tableKeyBuilderInitialCapacity(componentCount int) int {
	if componentCount <= 0 {
		return 0
	}
	maxInt := int(^uint(0) >> 1)
	if componentCount > maxInt/8 {
		return maxInt
	}
	return componentCount * 8
}

func tableRecordFieldsKey(fields []RecordField) (string, bool, error) {
	var builder strings.Builder
	builder.Grow(tableKeyBuilderInitialCapacity(len(fields)))
	for _, field := range fields {
		ok, err := writeTableValueKey(&builder, field.Value)
		if err != nil {
			return "", false, err
		}
		if !ok {
			return "", false, nil
		}
	}
	return builder.String(), true, nil
}

func tableValuesKey(values []Value) (string, bool, error) {
	var builder strings.Builder
	builder.Grow(tableKeyBuilderInitialCapacity(len(values)))
	for _, value := range values {
		ok, err := writeTableValueKey(&builder, value)
		if err != nil {
			return "", false, err
		}
		if !ok {
			return "", false, nil
		}
	}
	return builder.String(), true, nil
}

func tableRowKeyValue(row Value, keys []string, context *EvaluationContext) (Value, error) {
	values := make([]Value, len(keys))
	for i, name := range keys {
		value, found, err := row.FieldWithContext(name, context)
		if err != nil {
			return Value{}, err
		}
		if !found {
			return Value{}, fmt.Errorf("%w: distinct key %q missing from row", ErrTypeMismatch, name)
		}
		values[i] = value
	}
	return ListValue(values...), nil
}

func tableRowKey(row Value, keys []string, context *EvaluationContext) (string, bool, error) {
	var builder strings.Builder
	builder.Grow(tableKeyBuilderInitialCapacity(len(keys)))
	for _, name := range keys {
		value, found, err := row.FieldWithContext(name, context)
		if err != nil {
			return "", false, err
		}
		if !found {
			return "", false, fmt.Errorf("%w: join key %q missing from row", ErrTypeMismatch, name)
		}
		ok, err := writeTableValueKey(&builder, value)
		if err != nil {
			return "", false, err
		}
		if !ok {
			return "", false, nil
		}
	}
	return builder.String(), true, nil
}

// tableGroupRowKey deliberately evaluates every key field in declaration
// order before deciding whether the row can use the hash index. Group's
// original key-vector construction forced all key fields even when an early
// component was composite; preserve that observable lazy-field behavior.
func tableGroupRowKey(row Value, keys []string, context *EvaluationContext) (string, bool, error) {
	var builder strings.Builder
	builder.Grow(tableKeyBuilderInitialCapacity(len(keys)))
	hashable := true
	for _, name := range keys {
		value, found, err := row.FieldWithContext(name, context)
		if err != nil {
			return "", false, err
		}
		if !found {
			return "", false, fmt.Errorf("group key %q missing from row", name)
		}
		if !hashable {
			continue
		}
		ok, err := writeTableValueKey(&builder, value)
		if err != nil {
			return "", false, err
		}
		if !ok {
			hashable = false
		}
	}
	if !hashable {
		return "", false, nil
	}
	return builder.String(), true, nil
}

func tableRowsMatchWithComparers(left, right Value, leftKeys, rightKeys []string, comparers []Value, context *EvaluationContext) (matched bool, resultErr error) {
	// Join comparers execute user code while the blocking join owns temporary
	// indexes and snapshots. Convert panics to errors so those reservations
	// are released by the normal deferred cleanup path.
	defer func() {
		if recovered := recover(); recovered != nil {
			matched = false
			resultErr = fmt.Errorf("Table.NestedJoin key comparer panicked: %v", recovered)
		}
	}()
	if len(comparers) == 0 {
		return tableRowsMatch(left, right, leftKeys, rightKeys, context)
	}
	for i := range leftKeys {
		if err := context.HostContext().Err(); err != nil {
			return false, err
		}
		lv, lok, err := left.FieldWithContext(leftKeys[i], context)
		if err != nil {
			return false, err
		}
		rv, rok, err := right.FieldWithContext(rightKeys[i], context)
		if err != nil {
			return false, err
		}
		if !lok || !rok {
			return false, fmt.Errorf("join key missing from row")
		}
		result, err := invokeMFunctionWithScopedBudgetedArgs2(comparers[i], lv, rv, context, "Table.NestedJoin key comparer")
		if err != nil {
			return false, fmt.Errorf("key comparer %d: %w", i, err)
		}
		// A host comparer is user code and may cancel the evaluation while
		// still returning a valid comparison result. Observe cancellation at
		// the callback boundary so a single-candidate join cannot publish a
		// match (or invoke the next key comparer) in the canceled turn.
		if err := context.HostContext().Err(); err != nil {
			return false, err
		}
		number, ok := result.Number()
		if !ok || !number.IsInt() {
			return false, fmt.Errorf("key comparer %d must return integer -1, 0, or 1", i)
		}
		switch number.RatString() {
		case "0":
		case "-1", "1":
			return false, nil
		default:
			return false, fmt.Errorf("key comparer %d must return -1, 0, or 1; got %s", i, number.RatString())
		}
	}
	return true, nil
}

func tableRowsMatch(left, right Value, leftKeys, rightKeys []string, context *EvaluationContext) (bool, error) {
	for i := range leftKeys {
		lv, lok, err := left.FieldWithContext(leftKeys[i], context)
		if err != nil {
			return false, err
		}
		rv, rok, err := right.FieldWithContext(rightKeys[i], context)
		if err != nil {
			return false, err
		}
		if !lok || !rok {
			return false, fmt.Errorf("join key missing from row")
		}
		equal, err := valuesEqualWithContext(lv, rv, context)
		if err != nil || !equal {
			return equal, err
		}
	}
	return true, nil
}

// Join performs a flat relational join without constructing nested intermediate tables.
// Right-side key columns are retained; callers must provide disjoint output names.
// Join executes the streaming flat join plan and materializes its final result.
// Use JoinLazy when the caller wants incremental row consumption.
func (t *Table) Join(context *EvaluationContext, right *Table, leftKeys, rightKeys []string, kind JoinKind) (*Table, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	lazy, err := t.JoinLazy(right, leftKeys, rightKeys, kind)
	if err != nil {
		return nil, err
	}
	return lazy.Materialize(context, 0)
}

// ExpandTableColumn replaces a nested table column with its selected columns.
func (t *Table) ExpandTableColumn(context *EvaluationContext, columnName string, selected, outputNames []string) (*Table, error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("Table.ExpandTableColumn requires at least one selected column")
	}
	if len(outputNames) == 0 {
		outputNames = append([]string(nil), selected...)
	}
	if len(outputNames) != len(selected) {
		return nil, fmt.Errorf("expanded column names length mismatch")
	}

	selectedValues := make([]Value, len(selected))
	for i, name := range selected {
		selectedValues[i] = TextValue(name)
	}
	outputValues := make([]Value, len(outputNames))
	for i, name := range outputNames {
		outputValues[i] = TextValue(name)
	}
	args := []Value{
		TableValue(t),
		TextValue(columnName),
		ListValue(selectedValues...),
		ListValue(outputValues...),
	}
	expanded, err := tableExpandTableColumn(args, context)
	if err != nil {
		return nil, err
	}
	lazy, ok := expanded.Table()
	if !ok {
		return nil, fmt.Errorf("Table.ExpandTableColumn produced a non-table result")
	}
	snapshot, err := lazy.Materialize(context, 0)
	if err != nil {
		return nil, err
	}
	// The snapshot is an execution detail of this eager wrapper: expose the
	// operator's own plan node so the result reports ExpandTableColumn over its
	// input instead of an extra Materialize hop the caller never asked for.
	plan := lazy.Plan()
	snapshot.planOperation = plan.Operation
	snapshot.planDetails = plan.Details
	snapshot.planSources = nil
	snapshot.planSourceNodes = plan.Children
	return snapshot, nil
}

// GroupKind controls whether equal keys are grouped globally or only in
// contiguous runs of rows.
type GroupKind int

const (
	GroupKindGlobal GroupKind = iota
	GroupKindLocal
)

// cloneSemanticTypePointer detaches optional public aggregation annotations.
func cloneSemanticTypePointer(value *semantic.Type) *semantic.Type {
	if value == nil {
		return nil
	}
	cloned := cloneType(*value)
	return &cloned
}

// TableAggregation describes one computed column in Table.Group.
type TableAggregation struct {
	Name     string
	Function Value
	TypeName string
	// Type is an optional structural result annotation. When present, group
	// and nested-table aggregation outputs are checked against it at the
	// materialization boundary, just like ordinary table columns.
	Type *semantic.Type
	// InputColumns declares the input fields consumed by this aggregation.
	// Empty means unknown dependencies; no lineage is fabricated.
	InputColumns []string
}

func validateAggregationInputColumns(columns []TableColumn, aggregationName string, inputColumns []string) error {
	seen := make(map[string]struct{}, len(inputColumns))
	for _, name := range inputColumns {
		if name == "" {
			return fmt.Errorf("group aggregation %q has an empty input column", aggregationName)
		}
		if _, exists := seen[name]; exists {
			return fmt.Errorf("group aggregation %q declares duplicate input column %q", aggregationName, name)
		}
		if tableColumnIndex(columns, name) < 0 {
			return fmt.Errorf("group aggregation %q references unknown input column %q", aggregationName, name)
		}
		seen[name] = struct{}{}
	}
	return nil
}

// Group partitions rows by one or more key columns and invokes each aggregation
// function with a materialized table containing that group's rows.
func (t *Table) Group(context *EvaluationContext, keys []string, aggregations []TableAggregation, kind GroupKind) (*Table, error) {
	return t.groupWithStats(context, keys, aggregations, kind, nil)
}

// groupWithStats is the shared blocking implementation used by the public
// materializing API and the deferred GroupLazy iterator. Statistics describe
// deterministic retained-state accounting, not exact Go heap allocations.

func tableGroupKeysEqual(left, right []Value, comparer Value, context *EvaluationContext) (equal bool, resultErr error) {
	// A group comparer is user-provided code. Convert panics into ordinary
	// evaluation errors so blocking Group can unwind its working-set charges
	// and snapshot reservations through its normal return path.
	defer func() {
		if recovered := recover(); recovered != nil {
			equal = false
			resultErr = fmt.Errorf("Table.Group comparer panicked: %v", recovered)
		}
	}()
	if len(left) != len(right) {
		return false, nil
	}
	if comparer.Kind() == KindFunction {
		var leftKey, rightKey Value
		if len(left) == 1 {
			leftKey, rightKey = left[0], right[0]
		} else {
			leftKey, rightKey = ListValue(left...), ListValue(right...)
		}
		result, err := invokeHostFunctionWithBudgetedArgs2(comparer, leftKey, rightKey, context, "Table.Group comparer")
		if err != nil {
			return false, fmt.Errorf("Table.Group comparer: %w", err)
		}
		number, ok := result.Number()
		if !ok {
			return false, fmt.Errorf("Table.Group comparer must return a number")
		}
		return number.Sign() == 0, nil
	}
	for i := range left {
		if err := context.HostContext().Err(); err != nil {
			return false, err
		}
		equal, err := valuesEqualWithContext(left[i], right[i], context)
		if err != nil {
			return false, err
		}
		if !equal {
			return false, nil
		}
	}
	return true, nil
}

func (t *Table) groupWithStats(context *EvaluationContext, keys []string, aggregations []TableAggregation, kind GroupKind, stats *TableExecutionStats, comparer ...Value) (*Table, error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if kind != GroupKindGlobal && kind != GroupKindLocal {
		return nil, fmt.Errorf("unsupported group kind %d", kind)
	}
	materialized, snapshotReservation, err := t.materializeWithReservation(context, 0)
	if err != nil {
		return nil, retainTableReservationCleanup("Table.Group materialization rollback", err, snapshotReservation)
	}
	result, resultErr := t.groupMaterializedWithStats(context, materialized, keys, aggregations, kind, stats, comparer...)
	if snapshotReservation != nil {
		if cleanupErr := snapshotReservation.Release(); cleanupErr != nil {
			resultErr = retainTableReservationCleanup("Table.Group snapshot release", errors.Join(resultErr, fmt.Errorf("Table.Group snapshot release: %w", cleanupErr)), snapshotReservation)
			result = nil
		}
	}
	return result, resultErr
}

type tableGroupAggregationResultKey struct {
	groupIndex       int
	aggregationIndex int
}

// groupMaterializedWithStats executes the blocking grouping phase over an
// already materialized snapshot. The caller owns its snapshot reservation and
// may retain/transfer it across transient retries.
func (t *Table) groupMaterializedWithStats(context *EvaluationContext, materialized *Table, keys []string, aggregations []TableAggregation, kind GroupKind, stats *TableExecutionStats, comparer ...Value) (*Table, error) {
	return t.groupMaterializedWithStatsAndResume(context, materialized, keys, aggregations, kind, stats, nil, comparer...)
}

// groupMaterializedWithStatsAndResume retains successful user aggregation
// results across transient retries of the lazy Group iterator. Group building
// may be repeated, but a completed callback is a committed side effect and
// must not be invoked again for the same stable group/aggregation position.
func (t *Table) groupMaterializedWithStatsAndResume(context *EvaluationContext, materialized *Table, keys []string, aggregations []TableAggregation, kind GroupKind, stats *TableExecutionStats, completed map[tableGroupAggregationResultKey]Value, comparer ...Value) (result *Table, resultErr error) {
	if t == nil || materialized == nil {
		return nil, fmt.Errorf("nil table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if kind != GroupKindGlobal && kind != GroupKindLocal {
		return nil, fmt.Errorf("unsupported group kind %d", kind)
	}
	keyIndexes := make([]int, len(keys))
	for i, key := range keys {
		keyIndexes[i] = tableColumnIndex(materialized.columns, key)
		if keyIndexes[i] < 0 {
			return nil, fmt.Errorf("unknown group key column %q", key)
		}
	}
	seen := make(map[string]struct{}, len(keys)+len(aggregations))
	for _, key := range keys {
		seen[key] = struct{}{}
	}
	for _, aggregation := range aggregations {
		if aggregation.Name == "" {
			return nil, fmt.Errorf("group aggregation name must not be empty")
		}
		if _, exists := seen[aggregation.Name]; exists {
			return nil, fmt.Errorf("duplicate group output column %q", aggregation.Name)
		}
		seen[aggregation.Name] = struct{}{}
		if aggregation.Function.Kind() != KindFunction {
			return nil, fmt.Errorf("%w: group aggregation %q must be a function", ErrTypeMismatch, aggregation.Name)
		}
		if err := validateAggregationInputColumns(materialized.columns, aggregation.Name, aggregation.InputColumns); err != nil {
			return nil, err
		}
	}
	// Group descriptors, retained row references, and the optional hash
	// index are temporary working state. Roll their byte reservations back
	// on every exit. The detached input snapshot has its own reservation,
	// released when this blocking operation returns; constructed output tables
	// retain their independent charges in the evaluation context.
	groupWorkingSet := newTableWorkingSet(context)
	defer func() {
		if cleanupErr := groupWorkingSet.Release(); cleanupErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("Table.Group working-set release: %w", cleanupErr))
			result = nil
		}
	}()
	reserveGroupWorkingBytes := func(bytes int64) error {
		if err := groupWorkingSet.Reserve(bytes); err != nil {
			return err
		}
		return nil
	}
	type groupBucket struct {
		keyValues []Value
		rows      []Value
	}
	groups := make([]groupBucket, 0)
	groupBuckets := make(map[string]int)
	var groupComparer Value
	if len(comparer) > 0 {
		groupComparer = comparer[0]
	}
	if groupComparer.Kind() != KindInvalid && groupComparer.Kind() != KindNull && groupComparer.Kind() != KindFunction {
		return nil, fmt.Errorf("Table.Group comparer must be a function or null")
	}
	hashableGroups := kind == GroupKindGlobal && groupComparer.Kind() != KindFunction
	if hashableGroups {
		if err := reserveGroupWorkingBytes(64); err != nil {
			return nil, err
		}
	}
	for rowIndex, row := range materialized.rows {
		if stats != nil {
			stats.addOperator("Group", TableOperatorStats{RowsIn: 1})
		}
		if err := context.HostContext().Err(); err != nil {
			return nil, err
		}
		var values []Value
		matchIndex := -1
		var encodedGroupKey string
		encodedGroupKeyOK := false
		if kind == GroupKindGlobal && hashableGroups {
			var keyErr error
			encodedGroupKey, encodedGroupKeyOK, keyErr = tableGroupRowKey(row, keys, context)
			if keyErr != nil {
				return nil, fmt.Errorf("group row %d: %w", rowIndex, keyErr)
			}
			if encodedGroupKeyOK {
				// The scalar key encoding is injective: kind tags and byte-length
				// prefixes make each component unambiguous. Equal encoded keys
				// therefore identify exactly one semantic key tuple; retain a
				// single group index instead of a per-key candidate slice.
				if candidate, exists := groupBuckets[encodedGroupKey]; exists {
					if err := context.HostContext().Err(); err != nil {
						return nil, err
					}
					matchIndex = candidate
				}
			} else {
				hashableGroups = false
				groupBuckets = nil
			}
		}
		if kind == GroupKindLocal || (kind == GroupKindGlobal && !hashableGroups) {
			values = make([]Value, len(keys))
			for i, key := range keys {
				value, found, fieldErr := row.FieldWithContext(key, context)
				if fieldErr != nil {
					return nil, fieldErr
				}
				if !found {
					return nil, fmt.Errorf("group row %d missing key %q", rowIndex, key)
				}
				values[i] = value
			}
		}
		if kind == GroupKindLocal && len(groups) > 0 {
			candidate := len(groups) - 1
			equal, compareErr := tableGroupKeysEqual(values, groups[candidate].keyValues, groupComparer, context)
			if compareErr != nil {
				return nil, compareErr
			}
			if equal {
				matchIndex = candidate
			}
		}
		if kind == GroupKindGlobal && !hashableGroups {
			for i := range groups {
				if err := context.HostContext().Err(); err != nil {
					return nil, err
				}
				equal, compareErr := tableGroupKeysEqual(values, groups[i].keyValues, groupComparer, context)
				if compareErr != nil {
					return nil, compareErr
				}
				if equal {
					matchIndex = i
					break
				}
			}
		}
		if matchIndex < 0 {
			if values == nil {
				values = make([]Value, len(keys))
				for i, key := range keys {
					value, found, fieldErr := row.FieldWithContext(key, context)
					if fieldErr != nil {
						return nil, fieldErr
					}
					if !found {
						return nil, fmt.Errorf("group row %d missing key %q", rowIndex, key)
					}
					values[i] = value
				}
			}
			if err := context.consumeRows(1); err != nil {
				return nil, err
			}
			// Account for the retained group descriptor, key-value slice, and
			// initial row-slice header. This is a deterministic estimate rather
			// than an exact measurement of Go allocator capacity growth.
			retainedBytes := int64(88 + len(values)*24 + 24)
			if err := reserveGroupWorkingBytes(retainedBytes); err != nil {
				return nil, err
			}
			if stats != nil {
				stats.addOperator("Group", TableOperatorStats{GroupRetainedRows: 1, GroupRetainedBytes: uint64(retainedBytes)})
			}
			index := len(groups)
			groups = append(groups, groupBucket{keyValues: values, rows: []Value{row}})
			if kind == GroupKindGlobal && hashableGroups && encodedGroupKeyOK {
				// The hash map retains the encoded key, bucket metadata, and one
				// machine-word group index for each distinct group.
				entryBytes := int64(len(encodedGroupKey) + 96)
				if err := reserveGroupWorkingBytes(entryBytes); err != nil {
					return nil, err
				}
				if stats != nil {
					stats.addOperator("Group", TableOperatorStats{GroupHashIndexBytes: uint64(entryBytes)})
				}
				groupBuckets[encodedGroupKey] = index
			}
		} else {
			// Each group retains another Value in its row slice until all
			// aggregations have completed.
			if err := reserveGroupWorkingBytes(24); err != nil {
				return nil, err
			}
			if stats != nil {
				stats.addOperator("Group", TableOperatorStats{GroupRetainedRows: 1, GroupRetainedBytes: 24})
			}
			groups[matchIndex].rows = append(groups[matchIndex].rows, row)
		}
	}
	columns := make([]TableColumn, 0, len(keys)+len(aggregations))
	for i := range keys {
		columns = append(columns, materialized.columns[keyIndexes[i]])
	}
	for _, aggregation := range aggregations {
		columns = append(columns, aggregationResultColumn(aggregation.Name, aggregation.TypeName, aggregation.Type))
	}
	rows := make([]Value, 0, len(groups))
	for groupIndex, group := range groups {
		if err := context.HostContext().Err(); err != nil {
			return nil, err
		}
		// A per-group input table is needed only when an aggregation callback
		// will consume it. Constructing one for key-only grouping creates
		// temporary schema/row charges that have no consumer and outlive the
		// grouping working set.
		// Build the group input table only when an uncached aggregation
		// actually needs it. A retry may reuse every aggregation result from
		// the completion cache; constructing a subtable before checking that
		// cache would detach an otherwise unowned table reservation on every
		// retry.
		var subtable *Table
		fields := make([]RecordField, 0, len(columns))
		for i, key := range keys {
			fields = append(fields, RecordField{Name: key, Value: group.keyValues[i]})
		}
		for aggregationIndex, aggregation := range aggregations {
			key := tableGroupAggregationResultKey{groupIndex: groupIndex, aggregationIndex: aggregationIndex}
			if cached, ok := completed[key]; completed != nil && ok {
				fields = append(fields, RecordField{Name: aggregation.Name, Value: cached})
				continue
			}
			if subtable == nil {
				var tableErr error
				subtable, tableErr = newTableWithContext(materialized.columns, group.rows, context)
				if tableErr != nil {
					return nil, tableErr
				}
			}
			// Keep a successful aggregation callback inside the completion
			// boundary until its value is recorded in the resume cache. A
			// callback may cancel the host context while returning successfully;
			// observing cancellation before this assignment would replay its
			// side effects when the lazy Group is retried.
			restoreCompletion := context.deferPostCancellationForCallback()
			value, invokeErr := invokeTableAggregation(aggregation.Function, tableValueOwned(subtable), context, "Table.Group aggregation")
			if invokeErr == nil && completed != nil {
				completed[key] = value
			}
			restoreCompletion()
			if invokeErr != nil {
				if contextErr := context.HostContext().Err(); contextErr != nil {
					return nil, contextErr
				}
				return nil, fmt.Errorf("Table.Group group %d aggregation %q: %w", groupIndex, aggregation.Name, invokeErr)
			}
			if contextErr := context.HostContext().Err(); contextErr != nil {
				return nil, contextErr
			}
			fields = append(fields, RecordField{Name: aggregation.Name, Value: value})
		}
		record, recordErr := RecordValue(fields...)
		if recordErr != nil {
			return nil, recordErr
		}
		if err := context.consumeRows(1); err != nil {
			return nil, err
		}
		rows = append(rows, record)
	}
	result, resultErr = newTableWithContext(columns, rows, context)
	if resultErr != nil {
		return nil, resultErr
	}
	result.planOperation = "Group"
	result.planDetails = fmt.Sprintf("kind=%s, keys=[%s], aggregations=%d", groupKindName(kind), strings.Join(keys, ","), len(aggregations))
	// Group has consumed its input into independent output rows. Keep only the
	// detached explain-plan tree across this eager boundary.
	result.planSourceNodes = []TablePlanNode{t.Plan()}
	for _, key := range keys {
		result.columnLineage = append(result.columnLineage, ColumnLineage{OutputName: key, SourceName: key, SourceOperation: "Group"})
	}
	for _, aggregation := range aggregations {
		if len(aggregation.InputColumns) == 0 {
			continue
		}
		result.columnLineage = append(result.columnLineage, ColumnLineage{
			OutputName: aggregation.Name, SourceOperation: "Group",
			SourceColumns: append([]string(nil), aggregation.InputColumns...),
		})
	}
	return result, nil
}

// AggregateTableColumn replaces a nested table column with the values
// produced by aggregation functions over each nested table.
func (t *Table) AggregateTableColumn(context *EvaluationContext, columnName string, aggregations []TableAggregation) (result *Table, resultErr error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if len(aggregations) == 0 {
		return nil, fmt.Errorf("Table.AggregateTableColumn requires aggregations")
	}
	materialized, snapshotReservation, err := t.materializeWithReservation(context, 0)
	if err != nil {
		return nil, retainTableReservationCleanup("Table.AggregateTableColumn materialization rollback", err, snapshotReservation)
	}
	defer func() {
		if cleanupErr := snapshotReservation.Release(); cleanupErr != nil {
			resultErr = retainTableReservationCleanup("Table.AggregateTableColumn snapshot release", errors.Join(resultErr, fmt.Errorf("Table.AggregateTableColumn snapshot release: %w", cleanupErr)), snapshotReservation)
			result = nil
		}
	}()
	index := tableColumnIndex(materialized.columns, columnName)
	if index < 0 {
		return nil, fmt.Errorf("unknown nested table column %q", columnName)
	}
	seen := make(map[string]struct{}, len(materialized.columns)+len(aggregations))
	for _, column := range materialized.columns {
		if column.Name != columnName {
			seen[column.Name] = struct{}{}
		}
	}
	for _, aggregation := range aggregations {
		if aggregation.Name == "" {
			return nil, fmt.Errorf("aggregation name must not be empty")
		}
		if _, exists := seen[aggregation.Name]; exists {
			return nil, fmt.Errorf("duplicate aggregation output column %q", aggregation.Name)
		}
		seen[aggregation.Name] = struct{}{}
		if aggregation.Function.Kind() != KindFunction {
			return nil, fmt.Errorf("%w: aggregation %q must be a function", ErrTypeMismatch, aggregation.Name)
		}
	}
	// The projected schema and per-row record-field vectors are temporary
	// construction state. The final output table receives its own retained
	// allocation charge from newTableWithContext.
	workingSet := newTableWorkingSet(context)
	defer func() {
		if cleanupErr := workingSet.Release(); cleanupErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("Table.AggregateTableColumn working-set release: %w", cleanupErr))
			result = nil
		}
	}()
	const maxInt64 = int64(^uint64(0) >> 1)
	columnCount := int64(len(materialized.columns) - 1 + len(aggregations))
	rowCount := int64(len(materialized.rows))
	if columnCount > maxInt64/48 || columnCount > (maxInt64-24)/24 {
		return nil, fmt.Errorf("Table.AggregateTableColumn working-set size overflow")
	}
	perRow := int64(24) + columnCount*24
	if rowCount > 0 && perRow > (maxInt64-columnCount*48)/rowCount {
		return nil, fmt.Errorf("Table.AggregateTableColumn working-set size overflow")
	}
	workingBytes := columnCount*48 + rowCount*perRow
	if err := workingSet.Reserve(workingBytes); err != nil {
		return nil, fmt.Errorf("Table.AggregateTableColumn working set: %w", err)
	}
	columns := make([]TableColumn, 0, len(materialized.columns)-1+len(aggregations))
	for i, column := range materialized.columns {
		if i == index {
			for _, aggregation := range aggregations {
				columns = append(columns, aggregationResultColumn(aggregation.Name, aggregation.TypeName, aggregation.Type))
			}
			continue
		}
		columns = append(columns, column)
	}
	rows := make([]Value, 0, len(materialized.rows))
	for rowIndex, row := range materialized.rows {
		if err := context.HostContext().Err(); err != nil {
			return nil, err
		}
		nestedValue, found, fieldErr := row.FieldWithContext(columnName, context)
		if fieldErr != nil {
			return nil, fieldErr
		}
		if !found {
			return nil, fmt.Errorf("row %d missing nested table column %q", rowIndex, columnName)
		}
		nested, ok := nestedValue.Table()
		if !ok {
			return nil, fmt.Errorf("%w: column %q must contain tables", ErrTypeMismatch, columnName)
		}
		fields, fieldsErr := row.FieldsWithContext(context)
		if fieldsErr != nil {
			return nil, fmt.Errorf("Table.AggregateTableColumn row %d fields: %w", rowIndex, fieldsErr)
		}
		resultFields := make([]RecordField, 0, len(columns))
		for _, field := range fields {
			if field.Name != columnName {
				resultFields = append(resultFields, field)
			}
		}
		for _, aggregation := range aggregations {
			value, invokeErr := invokeTableAggregation(aggregation.Function, TableValue(nested), context, "Table.AggregateTableColumn aggregation")
			if invokeErr != nil {
				return nil, fmt.Errorf("Table.AggregateTableColumn row %d aggregation %q: %w", rowIndex, aggregation.Name, invokeErr)
			}
			resultFields = append(resultFields, RecordField{Name: aggregation.Name, Value: value})
		}
		result, recordErr := RecordValue(resultFields...)
		if recordErr != nil {
			return nil, recordErr
		}
		if err := context.consumeRows(1); err != nil {
			return nil, err
		}
		rows = append(rows, result)
	}
	return newTableWithContext(columns, rows, context)
}

// invokeTableAggregation contains panics from user-defined table aggregation
// callbacks. The owning blocking operator then follows its normal deferred
// cleanup path for snapshots and temporary working-set reservations.
func invokeTableAggregation(function, argument Value, context *EvaluationContext, operation string) (result Value, resultErr error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = Value{}
			resultErr = fmt.Errorf("%s panicked: %v", operation, recovered)
		}
	}()
	return invokeMFunctionWithScopedBudgetedArg(function, argument, context, operation)
}

// SortCriterion identifies one stable table sort key.
type SortCriterion struct {
	Column     string
	Descending bool
}

// Sort is a single-column convenience wrapper around SortBy.
func (t *Table) Sort(columnName string, descending bool) (*Table, error) {
	return t.SortBy(NewEvaluationContext(), []SortCriterion{{Column: columnName, Descending: descending}}, Value{})
}

// SortBy applies ordered sort criteria. A non-null comparer receives two cell
// values and must return a number whose sign indicates their ordering.
func (t *Table) SortBy(context *EvaluationContext, criteria []SortCriterion, comparer Value) (*Table, error) {
	return t.sortBy(context, criteria, comparer, true)
}

// sortBy can skip row charging when its input was already consumed by a
// preceding materialization in the same evaluation context.
func (t *Table) sortBy(context *EvaluationContext, criteria []SortCriterion, comparer Value, chargeRows bool) (result *Table, resultErr error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if t.iteratorFactory != nil {
		materialized, snapshotReservation, err := t.materializeWithReservation(context, 0)
		if err != nil {
			return nil, retainTableReservationCleanup("Table.Sort materialization rollback", err, snapshotReservation)
		}
		defer func() {
			if cleanupErr := snapshotReservation.Release(); cleanupErr != nil {
				resultErr = retainTableReservationCleanup("Table.Sort snapshot release", errors.Join(resultErr, fmt.Errorf("Table.Sort snapshot release: %w", cleanupErr)), snapshotReservation)
				result = nil
			}
		}()
		return materialized.sortBy(context, criteria, comparer, false)
	}
	seen := make(map[string]struct{}, len(criteria))
	for _, criterion := range criteria {
		if criterion.Column == "" {
			return nil, fmt.Errorf("sort column name must not be empty")
		}
		if _, duplicate := seen[criterion.Column]; duplicate {
			return nil, fmt.Errorf("duplicate sort column %q", criterion.Column)
		}
		seen[criterion.Column] = struct{}{}
		found := false
		for _, column := range t.columns {
			if column.Name == criterion.Column {
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("unknown sort column %q", criterion.Column)
		}
	}
	if comparer.Kind() != KindInvalid && comparer.Kind() != KindNull {
		if comparer.Kind() != KindFunction {
			return nil, fmt.Errorf("%w: sort comparer must be a function or null", ErrTypeMismatch)
		}
	}
	// Sorting is blocking. The ranking/key vectors and output slice passed
	// to the copying constructor are temporary working-set allocations. The
	// source table is immutable, so iterate its row slice directly rather than
	// allocating a detached Rows() snapshot. The result owns and charges its
	// own detached row slice and normalized records.
	workingSet := newTableWorkingSet(context)
	defer func() {
		if cleanupErr := workingSet.Release(); cleanupErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("Table.Sort working-set release: %w", cleanupErr))
			result = nil
		}
	}()
	reserveWorking := func(bytes int64) error {
		return workingSet.Reserve(bytes)
	}
	const maxInt64 = int64(^uint64(0) >> 1)
	rowCount := int64(len(t.rows))
	type rankedTableRow struct {
		row  Value
		keys []Value
	}
	keyCount := int64(len(criteria))
	if keyCount > (maxInt64-48)/24 {
		return nil, fmt.Errorf("Table.Sort ranking row size overflow")
	}
	bytesPerRankedRow := int64(48) + keyCount*24
	if rowCount > 0 && bytesPerRankedRow > maxInt64/rowCount {
		return nil, fmt.Errorf("Table.Sort ranking allocation size overflow")
	}
	if err := reserveWorking(rowCount * bytesPerRankedRow); err != nil {
		return nil, fmt.Errorf("Table.Sort ranking allocation: %w", err)
	}
	ranked := make([]rankedTableRow, len(t.rows))
	// Keep all resolved keys in one backing allocation. Each ranked row holds
	// only a view into its own fixed-width segment, avoiding one small heap
	// allocation per source row while preserving the existing per-key budget.
	maxInt := int64(int(^uint(0) >> 1))
	if keyCount > 0 && rowCount > maxInt/keyCount {
		return nil, fmt.Errorf("Table.Sort key storage size overflow")
	}
	keyStorage := make([]Value, int(rowCount*keyCount))
	// Resolve every key once before sorting. sort.SliceStable may invoke its
	// comparator many times and in an implementation-dependent order; forcing
	// lazy record fields inside that comparator repeats work and can make
	// evaluation side effects depend on the sorting algorithm.
	for rowIndex, row := range t.rows {
		if err := context.HostContext().Err(); err != nil {
			return nil, fmt.Errorf("Table.Sort row %d: %w", rowIndex, err)
		}
		// Sorting consumes every source row even though it does not emit rows
		// incrementally. Apply the caller's row budget before resolving keys.
		if chargeRows {
			if err := context.consumeRows(1); err != nil {
				return nil, fmt.Errorf("Table.Sort row %d: %w", rowIndex, err)
			}
		}
		keyStart := rowIndex * len(criteria)
		keys := keyStorage[keyStart : keyStart+len(criteria)]
		for keyIndex, criterion := range criteria {
			value, found, fieldErr := row.FieldWithContext(criterion.Column, context)
			if fieldErr != nil {
				return nil, fmt.Errorf("Table.Sort row %d column %q: %w", rowIndex, criterion.Column, fieldErr)
			}
			// A lazy field thunk may cancel the host context while still
			// returning a value. Stop before evaluating another key on this
			// row so cancellation cannot trigger further user-visible work.
			if err := context.HostContext().Err(); err != nil {
				return nil, fmt.Errorf("Table.Sort row %d column %q: %w", rowIndex, criterion.Column, err)
			}
			if !found {
				return nil, fmt.Errorf("Table.Sort row %d is missing column %q", rowIndex, criterion.Column)
			}
			keys[keyIndex] = value
		}
		ranked[rowIndex] = rankedTableRow{row: row, keys: keys}
	}
	var sortErr error
	sort.SliceStable(ranked, func(i, j int) bool {
		if sortErr != nil {
			return false
		}
		if err := context.HostContext().Err(); err != nil {
			sortErr = err
			return false
		}
		for keyIndex, criterion := range criteria {
			left, right := ranked[i].keys[keyIndex], ranked[j].keys[keyIndex]
			comparison := 0
			if comparer.Kind() == KindFunction {
				result, err := invokeTableSortComparer(comparer, left, right, context)
				if err != nil {
					sortErr = fmt.Errorf("Table.Sort comparer column %q: %w", criterion.Column, err)
					return false
				}
				// A comparer may perform host work that cancels the evaluation.
				// Stop immediately instead of allowing the sort implementation to
				// request additional comparisons after cancellation.
				if err := context.HostContext().Err(); err != nil {
					sortErr = err
					return false
				}
				comparison, err = comparisonResultSign(result, "Table.Sort")
				if err != nil {
					sortErr = err
					return false
				}
			} else {
				value, err := compareSortableValues(left, right)
				if err != nil {
					sortErr = fmt.Errorf("Table.Sort column %q: %w", criterion.Column, err)
					return false
				}
				comparison = value
			}
			if comparison == 0 {
				continue
			}
			if criterion.Descending {
				return comparison > 0
			}
			return comparison < 0
		}
		return false
	})
	if sortErr != nil {
		return nil, sortErr
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	if rowCount > maxInt64/24 {
		return nil, fmt.Errorf("Table.Sort output row slice size overflow")
	}
	if err := reserveWorking(rowCount * 24); err != nil {
		return nil, fmt.Errorf("Table.Sort output allocation: %w", err)
	}
	rows := make([]Value, len(ranked))
	for i := range ranked {
		if err := context.HostContext().Err(); err != nil {
			return nil, fmt.Errorf("Table.Sort row %d materialization: %w", i, err)
		}
		row := ranked[i].row
		// Inspect the representation directly: Fields() returns a detached
		// copy, which would allocate an unaccounted temporary slice merely to
		// distinguish materialized from lazy records.
		if row.kind == KindRecord && row.lazyFields == nil {
			rows[i] = row
			continue
		}
		// Table.Sort is blocking and its result must own materialized rows.
		// A row may contain lazy fields that were not selected as sort keys;
		// copy those fields now rather than passing a lazy record to the table
		// constructor, which deliberately accepts only materialized records.
		fieldCount, ok := row.RecordFieldCount()
		if !ok || fieldCount < 0 {
			return nil, fmt.Errorf("Table.Sort row %d is not a record", i)
		}
		const maxInt64 = int64(^uint64(0) >> 1)
		if fieldCount > (maxInt64-24)/48 {
			return nil, fmt.Errorf("Table.Sort row %d materialization size overflow", i)
		}
		if err := reserveWorking(fieldCount*48 + 24); err != nil {
			return nil, fmt.Errorf("Table.Sort row %d materialization allocation: %w", i, err)
		}
		fields, fieldErr := row.FieldsWithContext(context)
		if fieldErr != nil {
			return nil, fmt.Errorf("Table.Sort row %d materialization: %w", i, fieldErr)
		}
		if err := context.HostContext().Err(); err != nil {
			return nil, fmt.Errorf("Table.Sort row %d materialization: %w", i, err)
		}
		// FieldsWithContext returns a detached slice owned by this call.
		// Transfer it into the new record instead of making RecordValue copy
		// the entire field slice a second time.
		materializedRow, recordErr := recordValueOwned(fields)
		if recordErr != nil {
			return nil, fmt.Errorf("Table.Sort row %d materialization: %w", i, recordErr)
		}
		rows[i] = materializedRow
	}
	return newTableWithContext(t.columns, rows, context)
}

// invokeTableSortComparer contains panics at the custom sort-comparer boundary.
// sort.SliceStable cannot return callback errors, so the comparator stores them
// in sortErr; a panic must be converted here before it reaches sort internals.
func invokeTableSortComparer(comparer, left, right Value, context *EvaluationContext) (result Value, resultErr error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = Value{}
			resultErr = fmt.Errorf("Table.Sort comparer panicked: %v", recovered)
		}
	}()
	return invokeHostFunctionWithBudgetedArgs2(comparer, left, right, context, "Table.Sort comparer")
}

// RenameColumns changes column labels without changing row values or order.
func (t *Table) RenameColumns(renames [][2]string) (*Table, error) {
	return t.RenameColumnsWithContext(NewEvaluationContext(), renames)
}

func (t *Table) RenameColumnsWithContext(context *EvaluationContext, renames [][2]string) (result *Table, resultErr error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	staging := newRetainedByteReservation(context)
	defer func() {
		if cleanupErr := staging.Release(); cleanupErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("Table.RenameColumns schema staging release: %w", cleanupErr))
			result = nil
		}
	}()
	if err := reserveTableColumnsSchema(staging, t.columns, "Table.RenameColumns input schema snapshot"); err != nil {
		return nil, err
	}
	columns := t.Columns()
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	seenSources := make(map[string]struct{}, len(renames))
	targets := make(map[string]struct{}, len(columns))
	for _, column := range columns {
		targets[column.Name] = struct{}{}
	}
	for _, rename := range renames {
		oldName, newName := rename[0], rename[1]
		if oldName == "" || newName == "" {
			return nil, fmt.Errorf("column names must not be empty")
		}
		if _, exists := seenSources[oldName]; exists {
			return nil, fmt.Errorf("duplicate rename source %q", oldName)
		}
		seenSources[oldName] = struct{}{}
		if _, exists := targets[oldName]; !exists {
			return nil, fmt.Errorf("unknown rename source %q", oldName)
		}
	}
	renameMap := make(map[string]string, len(renames))
	sourceByTarget := make(map[string]string, len(renames))
	for _, rename := range renames {
		delete(targets, rename[0])
		renameMap[rename[0]] = rename[1]
		sourceByTarget[rename[1]] = rename[0]
	}
	for _, rename := range renames {
		if _, exists := targets[rename[1]]; exists {
			return nil, fmt.Errorf("rename target %q already exists", rename[1])
		}
		targets[rename[1]] = struct{}{}
	}
	for i := range columns {
		if replacement, exists := renameMap[columns[i].Name]; exists {
			columns[i].Name = replacement
		}
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	if t.iteratorFactory != nil {
		// Preserve lazy row production for iterator-backed tables. The
		// adapter owns per-row projection reservations as rows are consumed.
		if err := reserveLazyProjectionSchema(context, len(columns), "Table.RenameColumns"); err != nil {
			return nil, err
		}
		return t.RenameColumnsLazy(renames)
	}
	workingSet := newTableWorkingSet(context)
	defer func() {
		if cleanupErr := workingSet.Release(); cleanupErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("Table.RenameColumns working-set release: %w", cleanupErr))
			result = nil
		}
	}()
	if err := reserveTableProjectionWorkingSet(workingSet, len(t.rows), len(columns), "RenameColumns"); err != nil {
		return nil, err
	}
	rows := make([]Value, len(t.rows))
	for i, row := range t.rows {
		if err := context.HostContext().Err(); err != nil {
			return nil, err
		}
		if err := context.consumeRows(1); err != nil {
			return nil, err
		}
		fields, fieldsErr := row.FieldsWithContext(context)
		if fieldsErr != nil {
			return nil, fmt.Errorf("Table.RenameColumns row %d fields: %w", i, fieldsErr)
		}
		fields = tablePreserveOptionalAbsence(fields, columns)
		for j := range fields {
			if replacement, exists := renameMap[fields[j].Name]; exists {
				fields[j].Name = replacement
			}
		}
		var err error
		rows[i], err = RecordValue(fields...)
		if err != nil {
			return nil, err
		}
	}
	result, err := newTableWithContext(columns, rows, context)
	if err != nil {
		return nil, err
	}
	lineageByOutput := make(map[string]ColumnLineage, len(t.columnLineage))
	for _, item := range t.columnLineage {
		lineageByOutput[item.OutputName] = item
	}
	sourceOperation := ""
	sourceOperationKnown := false
	for _, column := range columns {
		oldName := column.Name
		if source, exists := sourceByTarget[column.Name]; exists {
			oldName = source
		}
		if item, exists := lineageByOutput[oldName]; exists {
			item.OutputName = column.Name
			result.columnLineage = append(result.columnLineage, item)
		} else {
			if !sourceOperationKnown {
				sourceOperation = t.planNode().Operation
				sourceOperationKnown = true
			}
			result.columnLineage = append(result.columnLineage,
				directColumnLineage(column.Name, oldName, sourceOperation))
		}
	}
	result.columnLineage = cloneColumnLineage(result.columnLineage)
	result.planOperation = "RenameColumns"
	result.planDetails = fmt.Sprintf("renames=%v", renames)
	result.planSourceNodes = []TablePlanNode{t.Plan()}
	return result, nil
}

// RemoveColumns drops named columns and their values from every row.
func (t *Table) RemoveColumns(names []string) (*Table, error) {
	return t.RemoveColumnsWithContext(NewEvaluationContext(), names)
}

func (t *Table) RemoveColumnsWithContext(context *EvaluationContext, names []string) (result *Table, resultErr error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if t.iteratorFactory != nil {
		materialized, snapshotReservation, err := t.materializeWithReservation(context, 0)
		if err != nil {
			return nil, retainTableReservationCleanup("Table.RemoveColumns materialization rollback", err, snapshotReservation)
		}
		defer func() {
			if cleanupErr := snapshotReservation.Release(); cleanupErr != nil {
				resultErr = retainTableReservationCleanup("Table.RemoveColumns snapshot release", errors.Join(resultErr, fmt.Errorf("Table.RemoveColumns snapshot release: %w", cleanupErr)), snapshotReservation)
				result = nil
			}
		}()
		return materialized.RemoveColumnsWithContext(context, names)
	}
	remove := make(map[string]struct{}, len(names))
	for _, name := range names {
		if name == "" {
			return nil, fmt.Errorf("column name must not be empty")
		}
		if _, exists := remove[name]; exists {
			return nil, fmt.Errorf("duplicate column %q", name)
		}
		remove[name] = struct{}{}
	}
	columns := make([]TableColumn, 0, len(t.columns))
	found := make(map[string]struct{}, len(remove))
	for _, column := range t.columns {
		if _, drop := remove[column.Name]; drop {
			found[column.Name] = struct{}{}
			continue
		}
		columns = append(columns, column)
	}
	if len(found) != len(remove) {
		for name := range remove {
			if _, exists := found[name]; !exists {
				return nil, fmt.Errorf("unknown column %q", name)
			}
		}
	}
	if len(columns) == 0 && len(t.rows) > 0 {
		return nil, fmt.Errorf("cannot remove every column from a non-empty table")
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	workingSet := newTableWorkingSet(context)
	defer func() {
		if cleanupErr := workingSet.Release(); cleanupErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("Table.RemoveColumns working-set release: %w", cleanupErr))
			result = nil
		}
	}()
	if err := reserveTableProjectionWorkingSet(workingSet, len(t.rows), len(columns), "RemoveColumns"); err != nil {
		return nil, err
	}
	rows := make([]Value, len(t.rows))
	for i, row := range t.rows {
		if err := context.HostContext().Err(); err != nil {
			return nil, err
		}
		if err := context.consumeRows(1); err != nil {
			return nil, err
		}
		kept := make([]RecordField, 0, len(columns))
		for _, column := range columns {
			value, found, fieldErr := row.FieldWithContext(column.Name, context)
			if fieldErr != nil {
				return nil, fmt.Errorf("Table.RemoveColumns row %d field %q: %w", i, column.Name, fieldErr)
			}
			if found {
				kept = append(kept, RecordField{Name: column.Name, Value: value})
			}
		}
		kept = tablePreserveOptionalAbsence(kept, columns)
		var err error
		rows[i], err = RecordValue(kept...)
		if err != nil {
			return nil, err
		}
	}
	return newTableWithContext(columns, rows, context)
}

// SelectColumns projects columns in the caller-specified order.
// tablePreserveOptionalAbsence drops normalized null placeholders for optional,
// non-nullable columns before a schema-preserving operator rebuilds a Table.
// Constructors use null as the public representation of an omitted optional
// field, but that placeholder must not be reinterpreted as an explicit null
// during a subsequent projection or rename.
func tablePreserveOptionalAbsence(fields []RecordField, columns []TableColumn) []RecordField {
	if len(fields) != len(columns) {
		return fields
	}
	kept := make([]RecordField, 0, len(fields))
	for index, field := range fields {
		column := columns[index]
		if column.Optional && !tableColumnAcceptsNull(column) && field.Value.Kind() == KindNull {
			continue
		}
		kept = append(kept, field)
	}
	return kept
}

func (t *Table) SelectColumns(names []string) (*Table, error) {
	return t.SelectColumnsWithContext(NewEvaluationContext(), names)
}

func (t *Table) SelectColumnsWithContext(context *EvaluationContext, names []string) (result *Table, resultErr error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if t.iteratorFactory != nil {
		if len(names) == 0 {
			// Defer the zero-column error until a row is actually observed:
			// an empty lazy source has a valid empty projection.
			result, err := NewLazyTable(nil, func() (TableRowIterator, error) {
				inner, openErr := t.Iterate()
				if openErr != nil {
					return nil, openErr
				}
				return &transformTableIterator{
					inner: inner,
					label: "Table.SelectColumns",
					transform: func(Value, *EvaluationContext) (Value, error) {
						return Value{}, fmt.Errorf("cannot select zero columns from a non-empty table")
					},
				}, nil
			})
			if err != nil {
				return nil, err
			}
			result.planOperation = "SelectColumns"
			result.planDetails = "columns=[]"
			result.planSourceNodes = []TablePlanNode{t.Plan()}
			return result, nil
		}
		projected, err := t.SelectColumnsLazy(names)
		if err != nil {
			return nil, err
		}
		if err := reserveLazyProjectionSchema(context, len(names), "Table.SelectColumns"); err != nil {
			return nil, err
		}
		// Reconcile lineage at the context-aware API boundary as well as in
		// SelectColumnsLazy. Some legacy lazy producers have blank/stale
		// OutputName fields; use the stable schema-position contract before
		// falling back to a direct physical edge.
		lineageByOutput := make(map[string]ColumnLineage, len(t.columnLineage))
		for _, item := range t.columnLineage {
			lineageByOutput[item.OutputName] = item
		}
		schemaIndexes := make(map[string]int, len(t.columns))
		for index, column := range t.columns {
			schemaIndexes[column.Name] = index
		}
		projected.columnLineage = make([]ColumnLineage, len(names))
		for index, name := range names {
			item, exists := lineageByOutput[name]
			if !exists {
				if sourceIndex, found := schemaIndexes[name]; found &&
					sourceIndex < len(t.columnLineage) && len(t.columnLineage) == len(t.columns) {
					item, exists = t.columnLineage[sourceIndex], true
				}
			}
			if exists {
				item.OutputName = name
				projected.columnLineage[index] = item
			} else {
				physicalName := name
				if index < len(projected.projectionNames) {
					physicalName = projected.projectionNames[index]
				}
				projected.columnLineage[index] = directColumnLineage(name, physicalName, t.planNode().Operation)
			}
		}
		projected.columnLineage = cloneColumnLineage(projected.columnLineage)
		// Preserve the context-aware API's public operation name without
		// changing the first-class Project node used by SelectColumnsLazy.
		projected.planOperation = "SelectColumns"
		projected.planDetails = fmt.Sprintf("columns=%v", names)
		projected.planSources = []*Table{t}
		return projected, nil
	}

	columnsByName := make(map[string]TableColumn, len(t.columns))
	for _, column := range t.columns {
		columnsByName[column.Name] = column
	}
	columns := make([]TableColumn, len(names))
	seen := make(map[string]struct{}, len(names))
	for i, name := range names {
		column, exists := columnsByName[name]
		if !exists {
			return nil, fmt.Errorf("unknown column %q", name)
		}
		if _, duplicate := seen[name]; duplicate {
			return nil, fmt.Errorf("duplicate selected column %q", name)
		}
		seen[name] = struct{}{}
		columns[i] = column
	}
	if len(columns) == 0 && len(t.rows) > 0 {
		return nil, fmt.Errorf("cannot select zero columns from a non-empty table")
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	workingSet := newTableWorkingSet(context)
	defer func() {
		if cleanupErr := workingSet.Release(); cleanupErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("Table.SelectColumns working-set release: %w", cleanupErr))
			result = nil
		}
	}()
	if err := reserveTableProjectionWorkingSet(workingSet, len(t.rows), len(columns), "SelectColumns"); err != nil {
		return nil, err
	}
	rows := make([]Value, len(t.rows))
	for i, row := range t.rows {
		if err := context.HostContext().Err(); err != nil {
			return nil, err
		}
		if err := context.consumeRows(1); err != nil {
			return nil, err
		}
		fields := make([]RecordField, len(names))
		for j, name := range names {
			value, found := row.Field(name)
			if !found {
				return nil, fmt.Errorf("table row %d is missing column %q", i, name)
			}
			fields[j] = RecordField{Name: name, Value: value}
		}
		fields = tablePreserveOptionalAbsence(fields, columns)
		var err error
		rows[i], err = RecordValue(fields...)
		if err != nil {
			return nil, err
		}
	}
	result, err := newTableWithContext(columns, rows, context)
	if err != nil {
		return nil, err
	}
	lineageByOutput := make(map[string]ColumnLineage, len(t.columnLineage))
	for _, item := range t.columnLineage {
		lineageByOutput[item.OutputName] = item
	}
	sourceOperation := ""
	sourceOperationKnown := false
	for _, name := range names {
		if item, exists := lineageByOutput[name]; exists {
			result.columnLineage = append(result.columnLineage, item)
		} else {
			if !sourceOperationKnown {
				sourceOperation = t.planNode().Operation
				sourceOperationKnown = true
			}
			result.columnLineage = append(result.columnLineage,
				directColumnLineage(name, name, sourceOperation))
		}
	}
	result.columnLineage = cloneColumnLineage(result.columnLineage)
	result.planOperation = "SelectColumns"
	result.planDetails = fmt.Sprintf("columns=%v", names)
	result.planSourceNodes = []TablePlanNode{t.Plan()}
	return result, nil
}

// reserveTableProjectionWorkingSet charges the detached row/field vectors
// used by eager schema projection operators before those vectors are allocated.
func reserveTableProjectionWorkingSet(workingSet *tableWorkingSet, rowCount, columnCount int, operation string) error {
	const maxInt64 = int64(^uint64(0) >> 1)
	rows, columns := int64(rowCount), int64(columnCount)
	if columns > maxInt64/48 {
		return fmt.Errorf("Table.%s working-set size overflow", operation)
	}
	columnBytes := columns * 48
	if columns > (maxInt64-24)/24 {
		return fmt.Errorf("Table.%s working-set size overflow", operation)
	}
	perRow := int64(24) + columns*24
	if rows > 0 && perRow > (maxInt64-columnBytes)/rows {
		return fmt.Errorf("Table.%s working-set size overflow", operation)
	}
	bytes := columnBytes + rows*perRow
	if err := workingSet.Reserve(bytes); err != nil {
		return fmt.Errorf("Table.%s working set: %w", operation, err)
	}
	return nil
}

// Distinct preserves the first occurrence of each structurally equal row.
// tableDistinctFallbackFingerprint is a conservative, order-independent
// prefilter for rows that contain values unsupported by the scalar key
// encoder. Equal records must have the same field names and equality-
// compatible value kinds, so they always land in the same bucket. Hash
// collisions only add comparisons; they can never change equality results.
func tableDistinctFallbackFingerprint(fields []RecordField) uint64 {
	var fingerprint uint64
	for _, field := range fields {
		component := uint64(14695981039346656037)
		for i := 0; i < len(field.Name); i++ {
			component ^= uint64(field.Name[i])
			component *= 1099511628211
		}
		kind := field.Value.Kind()
		if field.Value.IsRecordLike() {
			// Structural equality deliberately permits different record-like
			// representations to compare equal.
			kind = KindRecord
		}
		component ^= uint64(kind) + 1
		component *= 1099511628211
		fingerprint += component
	}
	return fingerprint ^ uint64(len(fields))*1099511628211
}

func (t *Table) Distinct(context *EvaluationContext) (result *Table, resultErr error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if t.iteratorFactory != nil {
		materialized, snapshotReservation, err := t.materializeWithReservation(context, 0)
		if err != nil {
			return nil, retainTableReservationCleanup("Table.Distinct materialization rollback", err, snapshotReservation)
		}
		defer func() {
			if cleanupErr := snapshotReservation.Release(); cleanupErr != nil {
				resultErr = retainTableReservationCleanup("Table.Distinct snapshot release", errors.Join(resultErr, fmt.Errorf("Table.Distinct snapshot release: %w", cleanupErr)), snapshotReservation)
				result = nil
			}
		}()
		return materialized.Distinct(context)
	}
	// Temporary hash/fallback indexes and detached field vectors are scoped
	// to this call. The output table has its own reservation, so release this
	// working set on both success and failure.
	workingSet := newTableWorkingSet(context)
	defer func() {
		if cleanupErr := workingSet.Release(); cleanupErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("Table.Distinct working-set release: %w", cleanupErr))
			result = nil
		}
	}()
	reserveWorking := workingSet.Reserve
	// Hashable rows use exact type-tagged keys. Composite rows use semantic
	// equality in a separate fallback set, preserving first-seen order.
	// Start with only fixed index metadata. Grow retained-state reservations
	// as genuinely new keys are discovered: reserving by input row count makes
	// duplicate-heavy tables pay for an index they never construct.
	if err := reserveWorking(64); err != nil {
		return nil, fmt.Errorf("Table.Distinct working set: %w", err)
	}
	// Lazy rows can execute user callbacks while their detached field vectors
	// and a minimum index entry are being prepared. Admit that minimum
	// per-lazy-row working set as one atomic reservation before forcing any
	// field. Eager rows retain incremental charging so duplicate-heavy input
	// does not pay for index entries it never creates.
	const maxInt64 = int64(^uint64(0) >> 1)
	const lazyRowAdmissionBytes int64 = 80
	lazyRows := int64(0)
	for _, candidate := range t.rows {
		backing, ok := candidate.recordBackingValue()
		if ok && backing.lazyFields != nil {
			lazyRows++
		}
	}
	if lazyRows > 0 {
		if lazyRows > maxInt64/lazyRowAdmissionBytes {
			return nil, fmt.Errorf("Table.Distinct lazy working-set size overflow")
		}
		if err := reserveWorking(lazyRows * lazyRowAdmissionBytes); err != nil {
			return nil, fmt.Errorf("Table.Distinct initial working set: %w", err)
		}
	}
	unique := make([]Value, 0)
	hashes := make(map[string]struct{})
	fallback := make(map[uint64][]int)
	// Complete rows can be detached into the output table's own normalized
	// record storage. Sparse or non-canonical rows must retain their original
	// shape: Distinct is row-preserving and must not synthesize optional fields
	// or reject fields that an upstream adopting operator intentionally kept.
	schemaNames := make(map[string]struct{}, len(t.columns))
	for _, column := range t.columns {
		schemaNames[column.Name] = struct{}{}
	}
	hasNonCanonicalRows := false
	for rowIndex, candidate := range t.rows {
		if err := context.HostContext().Err(); err != nil {
			return nil, err
		}
		// Reserve the schema-sized field vector before forcing or allocating
		// the row's detached fields. Charge any non-schema extra fields after
		// observing the concrete record shape.
		reservedFields := int64(len(t.columns))
		if reservedFields > maxInt64/24 {
			return nil, fmt.Errorf("Table.Distinct row %d field vector size overflow", rowIndex)
		}
		backing, isRecord := candidate.recordBackingValue()
		lazyCandidate := isRecord && backing.lazyFields != nil
		if !lazyCandidate {
			if err := reserveWorking(reservedFields * 24); err != nil {
				return nil, fmt.Errorf("Table.Distinct row %d field vector: %w", rowIndex, err)
			}
		}
		fields, err := candidate.FieldsWithContext(context)
		if err != nil {
			return nil, err
		}
		fieldCount := int64(len(fields))
		rowNonCanonical := fieldCount != int64(len(t.columns))
		if !rowNonCanonical {
			for _, field := range fields {
				if _, exists := schemaNames[field.Name]; !exists {
					rowNonCanonical = true
					break
				}
			}
		}
		if fieldCount > maxInt64/24 {
			return nil, fmt.Errorf("Table.Distinct row %d field vector size overflow", rowIndex)
		}
		var extraFieldBytes int64
		if fieldCount > reservedFields {
			extraFieldBytes = (fieldCount - reservedFields) * 24
			if err := reserveWorking(extraFieldBytes); err != nil {
				return nil, fmt.Errorf("Table.Distinct row %d extra field vector: %w", rowIndex, err)
			}
		}
		// Encode directly from the detached record-field vector. Building a
		// second []Value of identical length only to feed the key encoder adds
		// one allocation per row and duplicates the field references.
		key, hashable, err := tableRecordFieldsKey(fields)
		if err != nil {
			return nil, err
		}
		// The detached field vector is needed only while encoding and
		// fingerprinting this row. Do not accumulate one temporary vector
		// reservation per input row across the whole blocking operation.
		var fallbackFingerprint uint64
		if !hashable {
			fallbackFingerprint = tableDistinctFallbackFingerprint(fields)
		}
		// The reservation covers at least the declared schema width, even
		// when this particular record has fewer materialized fields. Refund
		// the full amount charged, not merely the observed field count.
		scratchFieldCount := reservedFields
		if fieldCount > scratchFieldCount {
			scratchFieldCount = fieldCount
		}
		rowFieldBytes := scratchFieldCount * 24
		if lazyCandidate {
			// The 80-byte admission slot covered this row's field vector;
			// release it only after field forcing and key construction finish.
			if err := workingSet.ReleaseBytes(lazyRowAdmissionBytes); err != nil {
				return nil, fmt.Errorf("Table.Distinct row %d admission release: %w", rowIndex, err)
			}
		} else if err := workingSet.ReleaseBytes(rowFieldBytes); err != nil {
			return nil, fmt.Errorf("Table.Distinct row %d field vector release: %w", rowIndex, err)
		}
		if extraFieldBytes > 0 {
			if err := workingSet.ReleaseBytes(extraFieldBytes); err != nil {
				return nil, fmt.Errorf("Table.Distinct row %d extra field vector release: %w", rowIndex, err)
			}
		}
		if hashable {
			if _, exists := hashes[key]; exists {
				continue
			}
			// Account for the retained encoded key, hash-map entry, and
			// output Value slot only when this key is actually unique.
			if err := reserveWorking(int64(len(key) + 56)); err != nil {
				return nil, err
			}
			// Distinct output rows consume the caller's shared row budget.
			// Charge only after confirming this key is unique, and before
			// publishing its retained index entry or appending the row.
			if err := context.consumeRows(1); err != nil {
				return nil, fmt.Errorf("Table.Distinct row %d output: %w", rowIndex, err)
			}
			hashes[key] = struct{}{}
			unique = append(unique, candidate)
			if rowNonCanonical {
				hasNonCanonicalRows = true
			}
			continue
		}
		duplicate := false
		fingerprint := fallbackFingerprint
		for _, existingIndex := range fallback[fingerprint] {
			equal, compareErr := valuesEqualWithContext(candidate, t.rows[existingIndex], context)
			if compareErr != nil {
				return nil, compareErr
			}
			if equal {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		// Composite fallback entries retain a row ordinal, a fingerprint
		// bucket/map entry, and the corresponding output Value slot. Charge
		// per unique composite row rather than precharging every input row.
		if err := reserveWorking(80); err != nil {
			return nil, err
		}
		if err := context.consumeRows(1); err != nil {
			return nil, fmt.Errorf("Table.Distinct row %d output: %w", rowIndex, err)
		}
		fallback[fingerprint] = append(fallback[fingerprint], rowIndex)
		unique = append(unique, candidate)
		if rowNonCanonical {
			hasNonCanonicalRows = true
		}
	}
	if hasNonCanonicalRows {
		return newTableAdoptingRowsWithContext(t.columns, unique, context)
	}
	// For complete schema-shaped rows, Distinct publishes independent output
	// records rather than sharing the upstream row payload. The normalizing
	// constructor charges each detached record and preserves the exact same
	// schema-order contract as other materialized table outputs.
	return newTableWithContext(t.columns, unique, context)
}
