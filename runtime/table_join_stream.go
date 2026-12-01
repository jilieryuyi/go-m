package runtime

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jilieryuyi/go-m/semantic"
)

// JoinLazy buffers the right/build side and streams the left/probe side.
// The build side is initialized on first Next, not when this plan is created.
func (t *Table) JoinLazy(right *Table, leftKeys, rightKeys []string, kind JoinKind) (*Table, error) {
	if t == nil || right == nil { return nil, fmt.Errorf("Table.JoinLazy requires two tables") }
	if len(leftKeys) == 0 || len(leftKeys) != len(rightKeys) { return nil, fmt.Errorf("Table.JoinLazy requires equally sized, non-empty key lists") }
	if kind < JoinKindInner || kind > JoinKindRightAnti { return nil, fmt.Errorf("unsupported join kind %d", kind) }
	for _, col := range t.columns { if tableColumnIndex(right.columns, col.Name) >= 0 { return nil, fmt.Errorf("Table.Join duplicate output column %q; rename columns before joining", col.Name) } }
	for i := range leftKeys {
		if tableColumnIndex(t.columns, leftKeys[i]) < 0 { return nil, fmt.Errorf("unknown left join key column %q", leftKeys[i]) }
		if tableColumnIndex(right.columns, rightKeys[i]) < 0 { return nil, fmt.Errorf("unknown right join key column %q", rightKeys[i]) }
	}
	leftColumns := t.Columns()
	rightColumns := right.Columns()
	if kind == JoinKindRightOuter || kind == JoinKindFullOuter || kind == JoinKindRightAnti {
		leftColumns = nullableJoinColumns(leftColumns)
	}
	if kind == JoinKindLeftOuter || kind == JoinKindFullOuter || kind == JoinKindLeftAnti {
		rightColumns = nullableJoinColumns(rightColumns)
	}
	columns := append(leftColumns, rightColumns...)
	joined, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		left, err := t.Iterate()
		if err != nil { return nil, err }
		return &streamJoinIterator{left:left, right:right, leftKeys:append([]string(nil),leftKeys...), rightKeys:append([]string(nil),rightKeys...), kind:kind, leftColumns:leftColumns}, nil
	})
	if err != nil { return nil, err }
	joined.planOperation = "Join"
	joined.planDetails = fmt.Sprintf("kind=%s, leftKeys=[%s], rightKeys=[%s]", joinKindName(kind), strings.Join(leftKeys, ","), strings.Join(rightKeys, ","))
	joined.planSources = []*Table{t, right}
	return joined, nil
}

func joinKindName(kind JoinKind) string {
	switch kind {
	case JoinKindInner:
		return "inner"
	case JoinKindLeftOuter:
		return "left-outer"
	case JoinKindRightOuter:
		return "right-outer"
	case JoinKindFullOuter:
		return "full-outer"
	case JoinKindLeftAnti:
		return "left-anti"
	case JoinKindRightAnti:
		return "right-anti"
	default:
		return fmt.Sprintf("unknown(%d)", kind)
	}
}

type streamJoinIterator struct {
	left TableRowIterator
	right *Table
	leftKeys, rightKeys []string
	kind JoinKind
	leftColumns []TableColumn
	initialized bool
	initErr error
	rightRows *Table
	buckets map[string][]int
	hashable bool
	fallbackRows []int
	rightMatched []bool
	trackRight bool
	leftIndex int
	rightTailIndex int
	currentLeft Value
	candidates []int
	candidateIndex int
	matched, haveLeft bool
	closed bool
	closeErr error
	terminalErr error
	replayTerminalErr bool
	stats *TableExecutionStats
	nodeID string
}

func (it *streamJoinIterator) initialize(ctx *EvaluationContext) error {
	if it.initialized {
		return it.initErr
	}
	it.initialized = true

	right, err := it.right.Materialize(ctx, 0)
	if err != nil {
		it.initErr = err
		return err
	}
	it.rightRows = right
	if it.stats != nil {
		it.stats.addOperatorAtNode("Join", it.nodeID, TableOperatorStats{BuildRows: uint64(len(right.rows))})
	}
	it.trackRight = it.kind == JoinKindRightOuter || it.kind == JoinKindFullOuter || it.kind == JoinKindRightAnti
	if it.trackRight {
		matchTrackingBytes := uint64(len(right.rows) + 64)
		if err := chargeTableResource(ctx, it.stats, "Join", tableResourceJoinMatchTracking, int64(matchTrackingBytes), 0, it.nodeID); err != nil {
			it.initErr = err
			return err
		}
		it.rightMatched = make([]bool, len(right.rows))
	}
	if err := chargeTableResource(ctx, it.stats, "Join", tableResourceJoinHashIndex, 64, 0, it.nodeID); err != nil {
		it.initErr = err
		return err
	}
	it.buckets = make(map[string][]int)
	it.hashable = true
	for i, row := range right.rows {
		if err := ctx.HostContext().Err(); err != nil {
			it.initErr = err
			return err
		}
		key, ok, err := tableRowKey(row, it.rightKeys, ctx)
		if err != nil {
			it.initErr = fmt.Errorf("Table.Join right row %d: %w", i, err)
			return it.initErr
		}
		if !ok {
			// Keep composite-key build rows in a separate semantic fallback
			// index. Their presence must not disable hash lookup for scalar
			// keys elsewhere in the same input.
			if err := chargeTableResource(ctx, it.stats, "Join", tableResourceJoinFallbackIndex, 8, 0, it.nodeID); err != nil {
				it.initErr = err
				return err
			}
			it.fallbackRows = append(it.fallbackRows, i)
			continue
		}
		if _, exists := it.buckets[key]; !exists {
			entryBytes := int64(len(key) + 88)
			if err := chargeTableResource(ctx, it.stats, "Join", tableResourceJoinHashIndex, entryBytes, 0, it.nodeID); err != nil {
				it.initErr = err
				return err
			}
		}
		if err := chargeTableResource(ctx, it.stats, "Join", tableResourceJoinHashIndex, 8, 0, it.nodeID); err != nil {
			it.initErr = err
			return err
		}
		it.buckets[key] = append(it.buckets[key], i)
	}
	return nil
}

func (it *streamJoinIterator) loadLeft(ctx *EvaluationContext) (bool,error) {
	row,ok,err:=it.left.Next(ctx)
	if err!=nil||!ok{return ok,err}
	it.currentLeft=row;it.leftIndex++;it.candidateIndex=0;it.matched=false;it.haveLeft=true
	if it.stats != nil { it.stats.addOperator("Join", TableOperatorStats{ProbeRows: 1}) }
	key,canHash,keyErr:=tableRowKey(row,it.leftKeys,ctx)
	if keyErr!=nil{return false,fmt.Errorf("Table.Join left row %d: %w",it.leftIndex-1,keyErr)}
	if canHash {
		it.candidates=it.buckets[key]
	} else {
		// A composite probe key can only match build rows with the same
		// composite key shape, which are retained in this fallback index.
		it.candidates=it.fallbackRows
	}
	return true,nil
}

func (it *streamJoinIterator) Next(ctx *EvaluationContext) (value Value, ok bool, resultErr error) {
	if it.stats != nil { started := time.Now(); defer func() { it.stats.addOperatorElapsedAtNode("Join", it.nodeID, time.Since(started)) }() }
	if it.closed {
		if it.terminalErr != nil { return Value{}, false, it.terminalErr }
		return Value{}, false, nil
	}
	if ctx==nil {ctx=NewEvaluationContext()}
	// Every terminal failure closes the probe source and drops retained build
	// state. The public validating iterator also caches the terminal error.
	defer func() {
		if resultErr == nil { return }
		if it.replayTerminalErr { it.terminalErr = resultErr }
		if closeErr := it.Close(); closeErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("join iterator close: %w", closeErr))
			if it.replayTerminalErr { it.terminalErr = resultErr }
		}
	}()
	if err:=ctx.HostContext().Err();err!=nil{return Value{},false,err}
	if err:=it.initialize(ctx);err!=nil{it.replayTerminalErr = true; return Value{},false,err}
	for {
		if it.haveLeft {
			for it.nextCandidate() {
				if err:=ctx.HostContext().Err();err!=nil{return Value{},false,err}
				ri:=it.candidates[it.candidateIndex]
				it.candidateIndex++
				right:=it.rightRows.rows[ri]
				if it.stats != nil { it.stats.addOperator("Join", TableOperatorStats{CandidatePairs: 1}) }
				equal,err:=tableRowsMatch(it.currentLeft,right,it.leftKeys,it.rightKeys,ctx)
				if err!=nil{return Value{},false,fmt.Errorf("Table.Join left row %d right row %d: %w",it.leftIndex-1,ri,err)}
				if !equal {continue}
				it.matched=true
				if it.stats != nil { it.stats.addOperator("Join", TableOperatorStats{Matches: 1}) }
				if it.trackRight {it.rightMatched[ri]=true}
				if it.kind==JoinKindLeftAnti||it.kind==JoinKindRightAnti {continue}
				row,err:=joinRecord(it.currentLeft,right)
				return row,err==nil,err
			}
			left,matched:=it.currentLeft,it.matched
			it.haveLeft=false
			if !matched && it.stats != nil { it.stats.addOperator("Join", TableOperatorStats{UnmatchedLeft: 1}) }
			if !matched&&(it.kind==JoinKindLeftOuter||it.kind==JoinKindFullOuter||it.kind==JoinKindLeftAnti) {
				row,err:=joinRecordWithNullRight(left,it.rightRows.columns)
				return row,err==nil,err
			}
		}
		ok,err:=it.loadLeft(ctx)
		if err!=nil{return Value{},false,err}
		if ok {continue}
		if !it.trackRight{return Value{},false,nil}
		for it.rightTailIndex<len(it.rightRows.rows) {
			if err:=ctx.HostContext().Err();err!=nil{return Value{},false,err}
			i:=it.rightTailIndex;it.rightTailIndex++
			if it.rightMatched[i] {continue}
			if it.stats != nil { it.stats.addOperator("Join", TableOperatorStats{UnmatchedRight: 1}) }
			row,err:=joinRecordWithNullLeft(it.leftColumns,it.rightRows.rows[i])
			return row,err==nil,err
		}
		return Value{},false,nil
	}
}

func joinRecord(left,right Value)(Value,error) {
	lf,ok:=left.Fields();if !ok{return Value{},ErrTypeMismatch}
	rf,ok:=right.Fields();if !ok{return Value{},ErrTypeMismatch}
	fields:=append(append(make([]RecordField,0,len(lf)+len(rf)),lf...),rf...)
	return RecordValue(fields...)
}
func joinRecordWithNullRight(left Value,columns []TableColumn)(Value,error) {
	fields,ok:=left.Fields();if !ok{return Value{},ErrTypeMismatch}
	fields=append([]RecordField(nil),fields...)
	for _,c:=range columns {fields=append(fields,RecordField{Name:c.Name,Value:NullValue()})}
	return RecordValue(fields...)
}
func joinRecordWithNullLeft(columns []TableColumn,right Value)(Value,error) {
	fields:=make([]RecordField,0,len(columns))
	for _,c:=range columns {fields=append(fields,RecordField{Name:c.Name,Value:NullValue()})}
	rf,ok:=right.Fields();if !ok{return Value{},ErrTypeMismatch}
	fields=append(fields,rf...)
	return RecordValue(fields...)
}
// Close releases the probe iterator. It is idempotent so callers may close
// after exhaustion, cancellation, or an earlier error without double-closing
// the underlying source.
func (it *streamJoinIterator) Close() error {
	if it.closed { return it.closeErr }
	it.closed = true
	if it.left != nil {
		it.closeErr = it.left.Close()
		it.left = nil
	}
	// Release all retained build/probe references on close, including the
	// materialized right table, hash buckets, match bitmap and current row.
	it.rightRows = nil
	it.buckets = nil
	it.fallbackRows = nil
	it.rightMatched = nil
	it.candidates = nil
	it.currentLeft = Value{}
	it.haveLeft = false
	it.matched = false
	it.trackRight = false
	return it.closeErr
}


// nextCandidate reports whether the current left row has another right-side
// candidate. Hashed joins traverse the bucket; semantic fallback scans the
// already-buffered right rows by index without allocating candidate storage.
func (it *streamJoinIterator) nextCandidate() bool {
	return it.candidateIndex < len(it.candidates)
}


// nullableJoinColumns adjusts declared types for columns that may be null
// because an outer/anti join synthesizes the missing side of a result row.
func nullableJoinColumns(columns []TableColumn) []TableColumn {
	result := cloneTableColumns(columns)
	for i := range result {
		if result[i].Type == nil || result[i].Type.Kind == semantic.TypeNullable { continue }
		inner := cloneType(*result[i].Type)
		wrapped := semantic.Type{Kind: semantic.TypeNullable, Item: &inner}
		result[i].Type = &wrapped
	}
	return result
}
