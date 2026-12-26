package runtime

import (
	"errors"
	"fmt"
	"unsafe"
)

type matchingRowRule struct {
	old      *Value
	new      *Value
	columns  []string
	comparer *Value
}

func matchingCriteria(value Value, fallback []string, context *EvaluationContext, operation string) ([]string, error) {
	if value.Kind() == KindFunction {
		return nil, nil
	}
	if value.Kind() == KindNull || !value.IsValid() {
		return fallback, nil
	}
	if name, ok := value.Text(); ok {
		if name == "" {
			return nil, fmt.Errorf("%s equationCriteria must not be empty", operation)
		}
		return []string{name}, nil
	}
	names, err := textList(value, context)
	if err != nil {
		return nil, fmt.Errorf("%s equationCriteria: expected text or list of column names", operation)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("%s equationCriteria must contain at least one column", operation)
	}
	for i, name := range names {
		if name == "" {
			return nil, fmt.Errorf("%s equationCriteria contains an empty column name", operation)
		}
		for _, previous := range names[:i] {
			if previous == name {
				return nil, fmt.Errorf("%s equationCriteria repeats column %q", operation, name)
			}
		}
	}
	return names, nil
}

func matchingRowEqual(left, right Value, columns []string, context *EvaluationContext) (bool, error) {
	for _, name := range columns {
		lv, lok, err := left.FieldWithContext(name, context)
		if err != nil {
			return false, err
		}
		rv, rok, err := right.FieldWithContext(name, context)
		if err != nil {
			return false, err
		}
		if !lok || !rok {
			return false, nil
		}
		equal, err := valuesEqualWithContext(lv, rv, context)
		if err != nil {
			return false, err
		}
		if !equal {
			return false, nil
		}
	}
	return true, nil
}

// invokeMatchingRowsComparer preserves successful native callback results at
// the completion boundary. A comparer may cancel the caller context after
// computing its answer; the iterator must retain that answer before returning
// cancellation so a later retry does not repeat user code.
// invokeMatchingRowsKeySelector publishes a successful native selector result
// before observing cancellation, allowing the iterator to resume between keys.
func invokeMatchingRowsKeySelector(selector, row Value, context *EvaluationContext) (Value, error) {
	if native, ok := selector.function.(*NativeFunction); ok && native != nil {
		if context == nil {
			context = NewEvaluationContext()
		}
		if err := reserveCallbackArgumentBytes(context, 1, "equationCriteria key selector"); err != nil {
			return Value{}, err
		}
		arguments := [1]Value{row}
		return native.invokeForCompletionBoundary(arguments[:], context)
	}
	return invokeHostFunctionWithBudgetedArg(selector, row, context, "equationCriteria key selector")
}

func invokeMatchingRowsComparer(comparer, left, right Value, context *EvaluationContext) (bool, error) {
	var result Value
	var err error
	if native, ok := comparer.function.(*NativeFunction); ok && native != nil {
		if context == nil {
			context = NewEvaluationContext()
		}
		arguments := [2]Value{left, right}
		if err := reserveCallbackArgumentBytes(context, int64(len(arguments)), "equationCriteria comparer"); err != nil {
			return false, err
		}
		result, err = native.invokeForCompletionBoundary(arguments[:], context)
	} else {
		result, err = invokeHostFunctionWithBudgetedArgs2(comparer, left, right, context, "equationCriteria comparer")
	}
	if err != nil {
		return false, err
	}
	matched, ok := result.Logical()
	if !ok {
		return false, fmt.Errorf("equationCriteria comparer must return a logical value")
	}
	return matched, nil
}

func matchingRowEqualWithComparer(left, right Value, columns []string, criteria Value, context *EvaluationContext) (bool, error) {
	if criteria.Kind() != KindFunction {
		return matchingRowEqual(left, right, columns, context)
	}
	arity, err := matchingFunctionArity(criteria)
	if err != nil {
		return false, err
	}
	if arity == 1 {
		leftKey, err := invokeHostFunctionWithBudgetedArg(criteria, left, context, "equationCriteria key selector")
		if err != nil {
			return false, fmt.Errorf("equationCriteria key selector (source row): %w", err)
		}
		rightKey, err := invokeHostFunctionWithBudgetedArg(criteria, right, context, "equationCriteria key selector")
		if err != nil {
			return false, fmt.Errorf("equationCriteria key selector (lookup row): %w", err)
		}
		return valuesEqualWithContext(leftKey, rightKey, context)
	}
	result, err := invokeHostFunctionWithBudgetedArgs2(criteria, left, right, context, "equationCriteria comparer")
	if err != nil {
		return false, err
	}
	matched, ok := result.Logical()
	if !ok {
		return false, fmt.Errorf("equationCriteria comparer must return a logical value")
	}
	return matched, nil
}

func validateMatchingRow(row Value, columns []string, context *EvaluationContext, operation string) error {
	if row.Kind() != KindRecord {
		return fmt.Errorf("%s rows must contain records", operation)
	}
	for _, name := range columns {
		if _, found, err := row.FieldWithContext(name, context); err != nil {
			return err
		} else if !found {
			return fmt.Errorf("%s row is missing comparison column %q", operation, name)
		}
	}
	return nil
}

func matchingReplacementPair(entry Value, context *EvaluationContext, index int) (Value, Value, error) {
	if entry.Kind() != KindList {
		return Value{}, Value{}, fmt.Errorf("replacement %d must be a two-item list", index)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	readItem := func(itemIndex int64) (Value, error) {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, err
		}
		value, err := entry.ListItem(context, itemIndex)
		if err != nil {
			return Value{}, err
		}
		if err := context.HostContext().Err(); err != nil {
			return Value{}, err
		}
		return value, nil
	}
	old, err := readItem(0)
	if errors.Is(err, ErrListIndexOutOfRange) {
		return Value{}, Value{}, fmt.Errorf("replacement %d must be a two-item list", index)
	}
	if err != nil {
		return Value{}, Value{}, fmt.Errorf("replacement %d first item: %w", index, err)
	}
	replacement, err := readItem(1)
	if errors.Is(err, ErrListIndexOutOfRange) {
		return Value{}, Value{}, fmt.Errorf("replacement %d must be a two-item list", index)
	}
	if err != nil {
		return Value{}, Value{}, fmt.Errorf("replacement %d second item: %w", index, err)
	}
	_, err = readItem(2)
	if err == nil {
		return Value{}, Value{}, fmt.Errorf("replacement %d must be a two-item list", index)
	}
	if !errors.Is(err, ErrListIndexOutOfRange) {
		return Value{}, Value{}, fmt.Errorf("replacement %d trailing item check: %w", index, err)
	}
	return old, replacement, nil
}

func reserveMatchingRowStorage(context *EvaluationContext, count int64, elementSize uintptr, operation string) error {
	if count <= 0 {
		return nil
	}
	const maxInt64 = int64(^uint64(0) >> 1)
	if elementSize == 0 || uint64(count) > uint64(maxInt64)/uint64(elementSize) {
		return fmt.Errorf("%s size overflow", operation)
	}
	if err := context.consumeBytes(count * int64(elementSize)); err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return nil
}

func prepareMatchingRowRules(columns []TableColumn, entries []Value, criteria Value, replace bool, context *EvaluationContext) ([]matchingRowRule, error) {
	return prepareMatchingRowRulesFromList(columns, listValueOwned(entries), criteria, replace, context)
}

func ensureMatchingRowRuleCapacity(context *EvaluationContext, rules []matchingRowRule) ([]matchingRowRule, error) {
	if len(rules) < cap(rules) {
		return rules, nil
	}
	newCapacity := 1
	if cap(rules) > 0 {
		if cap(rules) > int(^uint(0)>>1)/2 {
			return nil, fmt.Errorf("Table matching rows rule capacity overflow")
		}
		newCapacity = cap(rules) * 2
	}
	if newCapacity < len(rules)+1 {
		newCapacity = len(rules) + 1
	}
	if err := reserveMatchingRowStorage(context, int64(newCapacity), unsafe.Sizeof(matchingRowRule{}), "Table matching rows rule storage"); err != nil {
		return nil, err
	}
	next := make([]matchingRowRule, len(rules), newCapacity)
	copy(next, rules)
	return next, nil
}

func appendMatchingRowRule(rules []matchingRowRule, rule matchingRowRule) []matchingRowRule {
	return append(rules, rule)
}

func prepareMatchingRowRulesFromList(columns []TableColumn, entries Value, criteria Value, replace bool, context *EvaluationContext) ([]matchingRowRule, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	iterator, iteratorErr := NewListIterator(entries, context)
	if iteratorErr != nil {
		return nil, iteratorErr
	}
	defer iterator.Close()
	knownCount := iterator.Remaining()
	isComparer := criteria.Kind() == KindFunction
	var explicitColumns []string
	if !isComparer && criteria.Kind() != KindNull && criteria.IsValid() {
		var columnCount int64
		if _, isText := criteria.Text(); isText {
			columnCount = 1
		} else if criteria.Kind() == KindList {
			var lengthErr error
			columnCount, lengthErr = criteria.ListLengthWithContext(context)
			if lengthErr != nil {
				return nil, fmt.Errorf("Table matching rows equationCriteria: %w", lengthErr)
			}
		}
		// matchingCriteria materializes list criteria through ListWithContext,
		// which reserves its Value backing storage before allocation. Do not
		// reserve the same slots here as that would charge the materialization
		// twice and reject an otherwise exact combined budget.
		if err := reserveMatchingRowStorage(context, columnCount, unsafe.Sizeof(""), "Table matching rows comparison columns"); err != nil {
			return nil, err
		}
		var criteriaErr error
		explicitColumns, criteriaErr = matchingCriteria(criteria, nil, context, "Table matching rows")
		if criteriaErr != nil {
			return nil, criteriaErr
		}
	}
	rules := make([]matchingRowRule, 0)
	if knownCount >= 0 {
		if err := reserveMatchingRowStorage(context, knownCount, unsafe.Sizeof(matchingRowRule{}), "Table matching rows rule storage"); err != nil {
			return nil, err
		}
		if knownCount > int64(int(^uint(0)>>1)) {
			return nil, fmt.Errorf("Table matching rows rule count exceeds platform limit")
		}
		rules = make([]matchingRowRule, 0, int(knownCount))
	}
	if isComparer {
		if _, err := matchingFunctionArity(criteria); err != nil {
			return nil, fmt.Errorf("Table matching rows equationCriteria: %w", err)
		}
	}
	criteriaRef := &criteria
	for index := 0; ; index++ {
		if err := context.HostContext().Err(); err != nil {
			return nil, err
		}
		entry, ok, nextErr := iterator.NextWithContext(context)
		if nextErr != nil {
			return nil, fmt.Errorf("Table matching rows entry %d: %w", index, nextErr)
		}
		if !ok {
			break
		}
		// Let the list iterator enforce the caller's row budget before
		// reserving storage for a generated item. A row-limit rejection must
		// take precedence over a speculative capacity-growth byte charge.
		// The generator may memoize the rejected item, but it is never retained
		// as a matching rule when the storage reservation cannot be satisfied.
		if knownCount < 0 {
			var capacityErr error
			rules, capacityErr = ensureMatchingRowRuleCapacity(context, rules)
			if capacityErr != nil {
				return nil, capacityErr
			}
		}
		if err := context.HostContext().Err(); err != nil {
			return nil, err
		}
		old := entry
		var replacement Value
		if replace {
			var pairErr error
			old, replacement, pairErr = matchingReplacementPair(entry, context, index)
			if pairErr != nil {
				return nil, fmt.Errorf("Table.ReplaceMatchingRows %w", pairErr)
			}
			if replacement.Kind() != KindRecord {
				return nil, fmt.Errorf("Table.ReplaceMatchingRows replacement %d new row must be a record", index)
			}
		}
		if old.Kind() != KindRecord {
			return nil, fmt.Errorf("matching row %d must be a record", index)
		}
		fallback := []string(nil)
		// Enumerating a lazy record forces every field. Only the default
		// column-based criteria needs that snapshot to infer its comparison
		// columns; explicit text/list criteria must touch only selected fields.
		needsFallback := criteria.Kind() == KindNull || !criteria.IsValid()
		if !isComparer && needsFallback {
			fieldCount, known := old.RecordFieldCount()
			if !known {
				return nil, fmt.Errorf("matching row %d: unable to determine comparison field count", index)
			}
			if err := reserveMatchingRowStorage(context, fieldCount, unsafe.Sizeof(RecordField{}), "Table matching rows fallback field snapshot"); err != nil {
				return nil, err
			}
			if err := reserveMatchingRowStorage(context, fieldCount, unsafe.Sizeof(""), "Table matching rows fallback column names"); err != nil {
				return nil, err
			}
			fields, fieldErr := old.FieldsWithContext(context)
			if fieldErr != nil {
				return nil, fmt.Errorf("matching row %d: %w", index, fieldErr)
			}
			fallback = make([]string, len(fields))
			for i, field := range fields {
				fallback[i] = field.Name
			}
		}
		selected := explicitColumns
		if needsFallback {
			selected = fallback
		}
		if !isComparer && len(selected) == 0 {
			return nil, fmt.Errorf("matching row %d has no comparison fields", index)
		}
		if !isComparer {
			for _, name := range selected {
				if tableColumnIndex(columns, name) < 0 {
					return nil, fmt.Errorf("Table matching rows comparison column %q does not exist in the source table", name)
				}
			}
			if err := validateMatchingRow(old, selected, context, "Table matching rows"); err != nil {
				return nil, err
			}
		}
		if replace {
			if err := reserveMatchingRowStorage(context, 1, unsafe.Sizeof(Value{}), "Table matching rows replacement input slot"); err != nil {
				return nil, err
			}
			normalized, normalizeErr := newTableWithContext(columns, []Value{replacement}, context)
			if normalizeErr != nil {
				return nil, fmt.Errorf("replacement %d: %w", index, normalizeErr)
			}
			replacement = normalized.rows[0]
		}
		if err := context.HostContext().Err(); err != nil {
			return nil, err
		}
		// Generated list values are already retained in the generator cache.
		// Keep a pointer into that immutable cached prefix instead of copying
		// three large Value headers into every rule slot.
		oldRef := &old
		if !replace && entries.listGenerator != nil {
			entries.listGenerator.mu.Lock()
			if index >= 0 && index < len(entries.listGenerator.items) {
				oldRef = &entries.listGenerator.items[index]
			}
			entries.listGenerator.mu.Unlock()
		} else {
			// Static-list and replacement-pair rows are not addressable through
			// the generated cache, so account for the escaped Value copy.
			if err := reserveMatchingRowStorage(context, 1, unsafe.Sizeof(Value{}), "Table matching rows rule value reference"); err != nil {
				return nil, err
			}
		}
		var replacementRef *Value
		if replace {
			replacementRef = &replacement
		}
		rules = appendMatchingRowRule(rules, matchingRowRule{old: oldRef, new: replacementRef, columns: selected, comparer: criteriaRef})
	}
	return rules, nil
}

type matchingRowsIterator struct {
	inner                TableRowIterator
	closed               bool
	closeErr             error
	terminalErr          error
	pendingChildErr      error
	rules                []matchingRowRule
	replace              bool
	rowIndex             int
	pending              Value
	hasPending           bool
	ruleIndex            int
	pendingMatched       bool
	pendingEquality      *valueEqualityState
	pendingRuleDone      bool
	pendingRuleMatched   bool
	pendingColumnIndex   int
	pendingLeftField     Value
	hasPendingLeftField  bool
	pendingRightField    Value
	hasPendingRightField bool
	pendingLeftKey       Value
	hasPendingLeftKey    bool
	pendingRightKey      Value
	hasPendingRightKey   bool
}

// tableIteratorClosedResultIgnoresContext marks explicit Close as a stable
// terminal result: a later caller cancellation must not replace the clean EOF.
func (*matchingRowsIterator) tableIteratorClosedResultIgnoresContext() {}

// tableIteratorNextErrorIsRetryable distinguishes comparer callback failures
// (which leave the current rule pending) from terminal source/cleanup errors.
func (it *matchingRowsIterator) tableIteratorNextErrorIsRetryable() bool {
	return it != nil && !it.closed
}

func (it *matchingRowsIterator) clearPendingRuleState() {
	it.pendingRuleDone = false
	it.pendingRuleMatched = false
	it.pendingEquality = nil
	it.pendingColumnIndex = 0
	it.pendingLeftField, it.pendingRightField = Value{}, Value{}
	it.hasPendingLeftField, it.hasPendingRightField = false, false
	it.pendingLeftKey, it.pendingRightKey = Value{}, Value{}
	it.hasPendingLeftKey, it.hasPendingRightKey = false, false
}

func (it *matchingRowsIterator) comparePendingRuleColumns(rule matchingRowRule, context *EvaluationContext) (bool, error) {
	if it.pendingRuleDone {
		return it.pendingRuleMatched, nil
	}
	for it.pendingColumnIndex < len(rule.columns) {
		name := rule.columns[it.pendingColumnIndex]
		if !it.hasPendingLeftField {
			value, found, err := it.pending.fieldWithContextCommitCallbackResult(name, context)
			if err != nil {
				return false, err
			}
			if !found {
				it.pendingRuleDone, it.pendingRuleMatched = true, false
				return false, nil
			}
			it.pendingLeftField, it.hasPendingLeftField = value, true
			if err := context.HostContext().Err(); err != nil {
				return false, err
			}
		}
		if !it.hasPendingRightField {
			value, found, err := rule.old.FieldWithContext(name, context)
			if err != nil {
				return false, err
			}
			if !found {
				it.pendingRuleDone, it.pendingRuleMatched = true, false
				return false, nil
			}
			it.pendingRightField, it.hasPendingRightField = value, true
			if err := context.HostContext().Err(); err != nil {
				return false, err
			}
		}
		if it.pendingEquality == nil {
			it.pendingEquality = newValueEqualityState(it.pendingLeftField, it.pendingRightField)
		}
		equal, err := it.pendingEquality.Next(context)
		if err != nil {
			return false, err
		}
		it.pendingEquality = nil
		it.pendingColumnIndex++
		it.pendingLeftField, it.pendingRightField = Value{}, Value{}
		it.hasPendingLeftField, it.hasPendingRightField = false, false
		if !equal {
			it.pendingRuleDone, it.pendingRuleMatched = true, false
			if err := context.HostContext().Err(); err != nil {
				return false, err
			}
			return false, nil
		}
		if err := context.HostContext().Err(); err != nil {
			return false, err
		}
	}
	it.pendingRuleDone, it.pendingRuleMatched = true, true
	return true, nil
}

func (it *matchingRowsIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// A closed iterator replays its terminal/cleanup result independently of
	// the caller's later cancellation state, matching the other table owners.
	if it.closed {
		return Value{}, false, errors.Join(tableIteratorClosedError(it.terminalErr, it.closeErr), it.pendingChildErr)
	}
	if err := context.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	for {
		if !it.hasPending {
			row, ok, err := invokeTableIteratorNext(it.inner, context)
			if err != nil {
				if isTransientEvaluationError(err) {
					return Value{}, false, err
				}
				return Value{}, false, it.finish(fmt.Errorf("source row %d: %w", it.rowIndex, err))
			}
			if !ok {
				if closeErr := it.Close(); closeErr != nil {
					it.terminalErr = closeErr
					return Value{}, false, it.terminalErr
				}
				return Value{}, false, nil
			}
			it.pending, it.hasPending, it.ruleIndex = row, true, 0
			if err := context.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
		}
		for it.ruleIndex < len(it.rules) && !it.pendingMatched {
			rule := it.rules[it.ruleIndex]
			var equal bool
			var err error
			if rule.comparer.Kind() == KindFunction {
				arity, arityErr := matchingFunctionArity(*rule.comparer)
				if arityErr != nil {
					return Value{}, false, arityErr
				}
				if arity == 1 {
					if !it.hasPendingLeftKey {
						it.pendingLeftKey, err = invokeMatchingRowsKeySelector(*rule.comparer, it.pending, context)
						if err != nil {
							return Value{}, false, fmt.Errorf("source row %d rule %d equationCriteria key selector (source row): %w", it.rowIndex, it.ruleIndex, err)
						}
						it.hasPendingLeftKey = true
						if err := context.HostContext().Err(); err != nil {
							return Value{}, false, err
						}
					}
					if !it.hasPendingRightKey {
						it.pendingRightKey, err = invokeMatchingRowsKeySelector(*rule.comparer, *rule.old, context)
						if err != nil {
							return Value{}, false, fmt.Errorf("source row %d rule %d equationCriteria key selector (lookup row): %w", it.rowIndex, it.ruleIndex, err)
						}
						it.hasPendingRightKey = true
						if err := context.HostContext().Err(); err != nil {
							return Value{}, false, err
						}
					}
					if it.pendingEquality == nil {
						it.pendingEquality = newValueEqualityState(it.pendingLeftKey, it.pendingRightKey)
					}
					equal, err = it.pendingEquality.Next(context)
					if err == nil {
						it.pendingEquality = nil
					}
				} else {
					// Native comparers must publish a successful callback result even
					// when the callback cancels its context. The iterator commits the
					// decision below before observing cancellation, so a retry never
					// invokes the same comparer twice.
					equal, err = invokeMatchingRowsComparer(*rule.comparer, it.pending, *rule.old, context)
				}
			} else {
				equal, err = it.comparePendingRuleColumns(rule, context)
				if err == nil && it.pendingRuleDone {
					equal = it.pendingRuleMatched
				} else if err == nil {
					// The current rule still has unprocessed columns.
					continue
				}
			}
			if err != nil {
				return Value{}, false, fmt.Errorf("source row %d rule %d: %w", it.rowIndex, it.ruleIndex, err)
			}
			it.ruleIndex++
			it.clearPendingRuleState()
			it.pendingMatched = equal
			if err := context.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
		}
		if it.pendingMatched && it.replace {
			row := *it.rules[it.ruleIndex-1].new
			it.pending, it.hasPending = Value{}, false
			it.pendingMatched = false
			it.pendingLeftKey, it.pendingRightKey = Value{}, Value{}
			it.hasPendingLeftKey, it.hasPendingRightKey = false, false
			it.rowIndex++
			return row, true, nil
		}
		row := it.pending
		matched := it.pendingMatched
		it.pending, it.hasPending = Value{}, false
		it.pendingMatched = false
		it.pendingLeftKey, it.pendingRightKey = Value{}, Value{}
		it.hasPendingLeftKey, it.hasPendingRightKey = false, false
		it.rowIndex++
		if matched {
			continue
		}
		return row, true, nil
	}
}

func (it *matchingRowsIterator) finish(err error) error {
	closeErr := it.Close()
	if closeErr != nil {
		err = errors.Join(err, fmt.Errorf("iterator close: %w", closeErr))
	}
	it.terminalErr = err
	return err
}

func (it *matchingRowsIterator) tableIteratorCleanupPending() bool {
	return it.inner != nil || it.pendingEquality != nil
}

func (it *matchingRowsIterator) Close() error {
	it.closed = true
	it.pending, it.hasPending = Value{}, false
	it.pendingMatched = false
	it.pendingLeftKey, it.pendingRightKey = Value{}, Value{}
	it.hasPendingLeftKey, it.hasPendingRightKey = false, false
	it.clearPendingRuleState()
	it.rules = nil
	it.pendingChildErr = closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
	return joinTableIteratorCloseErrors(it.closeErr, it.pendingChildErr)
}

func (t *Table) RemoveMatchingRows(context *EvaluationContext, rows []Value, criteria Value) (*Table, error) {
	lazy, err := t.RemoveMatchingRowsLazy(context, rows, criteria)
	if err != nil {
		return nil, err
	}
	result, err := lazy.Materialize(context, 0)
	if err != nil {
		return nil, err
	}
	result.planOperation, result.planDetails, result.planSources = lazy.planOperation, lazy.planDetails, lazy.planSources
	return result, nil
}

func (t *Table) RemoveMatchingRowsLazy(context *EvaluationContext, rows []Value, criteria Value) (*Table, error) {
	return t.applyMatchingRowsLazy(context, rows, criteria, false)
}

func (t *Table) ReplaceMatchingRows(context *EvaluationContext, replacements []Value, criteria Value) (*Table, error) {
	lazy, err := t.ReplaceMatchingRowsLazy(context, replacements, criteria)
	if err != nil {
		return nil, err
	}
	result, err := lazy.Materialize(context, 0)
	if err != nil {
		return nil, err
	}
	result.planOperation, result.planDetails, result.planSources = lazy.planOperation, lazy.planDetails, lazy.planSources
	return result, nil
}

func (t *Table) ReplaceMatchingRowsLazy(context *EvaluationContext, replacements []Value, criteria Value) (*Table, error) {
	return t.applyMatchingRowsLazy(context, replacements, criteria, true)
}

func (t *Table) applyMatchingRowsLazy(context *EvaluationContext, entries []Value, criteria Value, replace bool) (*Table, error) {
	return t.applyMatchingRowsFromList(context, listValueOwned(entries), criteria, replace)
}

func (t *Table) applyMatchingRowsFromList(context *EvaluationContext, entries Value, criteria Value, replace bool) (*Table, error) {
	if t == nil {
		return nil, fmt.Errorf("matching-row operation requires a table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	rules, err := prepareMatchingRowRulesFromList(t.columns, entries, criteria, replace, context)
	if err != nil {
		return nil, err
	}
	operation := "RemoveMatchingRows"
	if replace {
		operation = "ReplaceMatchingRows"
	}
	result, err := NewLazyTable(t.Columns(), func() (TableRowIterator, error) {
		inner, openErr := t.Iterate()
		if openErr != nil {
			return nil, openErr
		}
		return &matchingRowsIterator{inner: inner, rules: rules, replace: replace}, nil
	})
	if err != nil {
		return nil, err
	}
	result.planOperation, result.planDetails, result.planSources = operation, fmt.Sprintf("rules=%d", len(rules)), []*Table{t}
	return result, nil
}

func tableRemoveMatchingRows(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 2 || len(args) > 3 {
		return Value{}, fmt.Errorf("Table.RemoveMatchingRows expects 2 or 3 arguments")
	}
	table, ok := args[0].Table()
	if !ok || table == nil {
		return Value{}, ErrTypeMismatch
	}
	criteria := NullValue()
	if len(args) == 3 {
		criteria = args[2]
	}
	result, err := table.applyMatchingRowsFromList(context, args[1], criteria, false)
	if err != nil {
		return Value{}, err
	}
	return TableValue(result), nil
}

func tableReplaceMatchingRows(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 2 || len(args) > 3 {
		return Value{}, fmt.Errorf("Table.ReplaceMatchingRows expects 2 or 3 arguments")
	}
	table, ok := args[0].Table()
	if !ok || table == nil {
		return Value{}, ErrTypeMismatch
	}
	criteria := NullValue()
	if len(args) == 3 {
		criteria = args[2]
	}
	result, err := table.applyMatchingRowsFromList(context, args[1], criteria, true)
	if err != nil {
		return Value{}, err
	}
	return TableValue(result), nil
}
