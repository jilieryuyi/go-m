package runtime

import (
	"sync"
	"time"
)

// TableExecutionStatsSnapshot contains measurements from one concrete table
// traversal. It deliberately reports only values observable at the public
// iterator boundary; it does not estimate rows read by internal operators.
type TableExecutionStatsSnapshot struct {
	NextCalls    uint64
	RowsReturned uint64
	NextErrors   uint64
	Closed       bool
	CloseError   string
	LastError    string
	Elapsed      time.Duration
}

// TableExecutionStats accumulates measurements for one iterator returned by
// Table.IterateWithStats. A snapshot may be read while iteration is running.
type TableExecutionStats struct {
	mu           sync.Mutex
	started      time.Time
	closedAt     time.Time
	nextCalls    uint64
	rowsReturned uint64
	nextErrors   uint64
	closed       bool
	closeError   string
	lastError    string
}

func newTableExecutionStats() *TableExecutionStats {
	return &TableExecutionStats{started: time.Now()}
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
	return TableExecutionStatsSnapshot{
		NextCalls: s.nextCalls, RowsReturned: s.rowsReturned,
		NextErrors: s.nextErrors, Closed: s.closed,
		CloseError: s.closeError, LastError: s.lastError, Elapsed: elapsed,
	}
}

func (s *TableExecutionStats) beginNext() {
	s.mu.Lock()
	s.nextCalls++
	s.mu.Unlock()
}

func (s *TableExecutionStats) recordNext(rowReturned bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rowReturned {
		s.rowsReturned++
	}
	if err != nil {
		s.nextErrors++
		s.lastError = err.Error()
	}
}

func (s *TableExecutionStats) finish(closeErr error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	s.closedAt = time.Now()
	if closeErr != nil {
		s.closeError = closeErr.Error()
		if s.lastError == "" {
			s.lastError = closeErr.Error()
		}
	}
}

type statsTableIterator struct {
	inner TableRowIterator
	stats *TableExecutionStats
}

func (it *statsTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	it.stats.beginNext()
	row, ok, err := it.inner.Next(context)
	it.stats.recordNext(ok, err)
	if err != nil || !ok {
		// The validating iterator closes itself on every terminal path. Calling
		// Close again is safe by contract and lets us observe a close failure
		// separately from the primary iteration error.
		closeErr := it.inner.Close()
		it.stats.finish(closeErr)
	}
	return row, ok, err
}

func (it *statsTableIterator) Close() error {
	err := it.inner.Close()
	it.stats.finish(err)
	return err
}

// IterateWithStats opens an independent traversal and returns its iterator
// together with live, race-safe statistics for that traversal. RowsReturned
// counts rows delivered to this caller, not rows scanned or discarded by
// internal filters, windows, joins, or other operators.
func (t *Table) IterateWithStats() (TableRowIterator, *TableExecutionStats, error) {
	inner, err := t.Iterate()
	if err != nil {
		return nil, nil, err
	}
	stats := newTableExecutionStats()
	return &statsTableIterator{inner: inner, stats: stats}, stats, nil
}
