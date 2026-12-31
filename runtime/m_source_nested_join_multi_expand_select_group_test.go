package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestMSourceNestedJoinMultiExpandSelectFilterGroupPipeline(t *testing.T) {
	source := `let
		customers = Table.FromRecords({
			[id = 1, region = "North", ignored = "customer-a"],
			[id = 2, region = "South", ignored = "customer-b"]
		}),
		orders = Table.FromRecords({
			[customerId = 1, amount = 10, orderLabel = "small"],
			[customerId = 1, amount = 20, orderLabel = "large"],
			[customerId = 2, amount = 5, orderLabel = "small"]
		}),
		tags = Table.FromRecords({
			[customerId = 1, tag = "A"],
			[customerId = 1, tag = "B"],
			[customerId = 2, tag = "C"]
		}),
		withOrders = Table.NestedJoin(customers, {"id"}, orders, {"customerId"}, "orders", JoinKind.LeftOuter),
		withTags = Table.NestedJoin(withOrders, {"id"}, tags, {"customerId"}, "tags", JoinKind.LeftOuter),
		ordersExpanded = Table.ExpandTableColumn(withTags, "orders", {"amount", "orderLabel"}, {"amount", "orderLabel"}),
		tagsExpanded = Table.ExpandTableColumn(ordersExpanded, "tags", {"tag"}, {"tag"}),
		projected = Table.SelectColumns(tagsExpanded, {"region", "amount", "orderLabel", "tag"}),
		filtered = Table.SelectRows(projected, each [amount] > 10),
		grouped = Table.Group(filtered, {"region"}, {
			{"rowCount", each Table.RowCount(_)}
		})
	in
		Table.ToRows(grouped)`
	value := evalWithStandardLibrary(t, source)
	if got, want := value.String(), `{{"North", 2}}`; got != want {
		t.Fatalf("multi NestedJoin/Expand/Select/Filter/Group result=%s, want %s", got, want)
	}
}

// TestMSourceNestedJoinMultiExpandStageBoundary isolates the first iterator
// stage that rejects a nested table value. Keep this diagnostic beside the
// end-to-end NestedJoin/Expand cases so schema regressions do not need another
// test file or a speculative Close-path change.
func TestMSourceNestedJoinMultiExpandStageBoundary(t *testing.T) {
	prefix := `let
		base = Table.FromRecords({[id = 1]}),
		leftMatches = Table.FromRecords({[key = 1, value = "L1"], [key = 1, value = "L2"]}),
		rightMatches = Table.FromRecords({[key = 1, value = "R1"], [key = 1, value = "R2"]}),
		firstJoin = Table.NestedJoin(base, {"id"}, leftMatches, {"key"}, "leftRows", JoinKind.LeftOuter),
		secondJoin = Table.NestedJoin(firstJoin, {"id"}, rightMatches, {"key"}, "rightRows", JoinKind.LeftOuter),
		firstExpand = Table.ExpandTableColumn(secondJoin, "leftRows", {"value"}, {"leftValue"}),
		secondExpand = Table.ExpandTableColumn(firstExpand, "rightRows", {"value"}, {"rightValue"})
	`
	stages := []struct {
		name  string
		expr  string
	}{
		{name: "first-join-nested-payloads", expr: "firstJoin"},
		{name: "second-join-nested-payloads", expr: "secondJoin"},
		{name: "first-expand-retained-nested-payload", expr: "firstExpand"},
		{name: "second-expand-final-rows", expr: "secondExpand"},
	}
	for _, stage := range stages {
		t.Run(stage.name, func(t *testing.T) {
			value := evalWithStandardLibrary(t, prefix+"in "+stage.expr)
			table, ok := value.Table()
			if !ok { t.Fatalf("%s kind=%v, want table", stage.name, value.Kind()) }
			iterator, err := table.Iterate()
			if err != nil { t.Fatalf("%s Iterate: %v", stage.name, err) }
			defer func() { if err := iterator.Close(); err != nil { t.Errorf("%s Close: %v", stage.name, err) } }()
			ctx := NewEvaluationContext()
			columns := table.Columns()
			schema := make(map[string]TableColumn, len(columns))
			for _, column := range columns {
				schema[column.Name] = column
			}
			rows := 0
			for {
				row, hasRow, nextErr := iterator.Next(ctx)
				if nextErr != nil { t.Fatalf("%s row %d Next: %v", stage.name, rows, nextErr) }
				if !hasRow { break }
				rows++
				fields, fieldErr := row.FieldsWithContext(ctx)
				if fieldErr != nil { t.Fatalf("%s row %d fields: %v", stage.name, rows-1, fieldErr) }
				for _, field := range fields {
					if field.Value.Kind() != KindTable { continue }
					column, declared := schema[field.Name]
					if !declared || column.Type == nil {
						t.Fatalf("%s row %d nested column %q has no declared structural type", stage.name, rows-1, field.Name)
					}
					nested, valid := field.Value.Table()
					if !valid { t.Fatalf("%s row %d column %q has invalid table value", stage.name, rows-1, field.Name) }
					matches, typeErr := valueMatchesType(field.Value, *column.Type, ctx)
					if typeErr != nil {
						t.Fatalf("%s row %d column %q declared-type validation: %v", stage.name, rows-1, field.Name, typeErr)
					}
					if !matches {
						t.Fatalf("%s row %d column %q nested payload does not match declared type %s (declared row: %+v; actual nested columns: %+v)", stage.name, rows-1, field.Name, column.Type.String(), column.Type.Row, nested.Columns())
					}
					nestedIterator, openErr := nested.Iterate()
					if openErr != nil { t.Fatalf("%s row %d column %q Iterate: %v", stage.name, rows-1, field.Name, openErr) }
					nestedRows := 0
					for {
						_, nestedOK, nestedErr := nestedIterator.Next(ctx)
						if nestedErr != nil { _ = nestedIterator.Close(); t.Fatalf("%s row %d column %q nested row %d Next: %v", stage.name, rows-1, field.Name, nestedRows, nestedErr) }
						if !nestedOK { break }
						nestedRows++
					}
					if closeErr := nestedIterator.Close(); closeErr != nil { t.Fatalf("%s row %d column %q Close: %v", stage.name, rows-1, field.Name, closeErr) }
				}
			}
			if rows == 0 { t.Fatalf("%s emitted no rows", stage.name) }
		})
	}
}

func TestMSourceNestedJoinMultiExpandPreservesCrossProductAndStableOrder(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1]}),
		leftMatches = Table.FromRecords({[key = 1, value = "L1"], [key = 1, value = "L2"]}),
		rightMatches = Table.FromRecords({[key = 1, value = "R1"], [key = 1, value = "R2"]}),
		firstJoin = Table.NestedJoin(base, {"id"}, leftMatches, {"key"}, "leftRows", JoinKind.LeftOuter),
		secondJoin = Table.NestedJoin(firstJoin, {"id"}, rightMatches, {"key"}, "rightRows", JoinKind.LeftOuter),
		firstExpand = Table.ExpandTableColumn(secondJoin, "leftRows", {"value"}, {"leftValue"}),
		secondExpand = Table.ExpandTableColumn(firstExpand, "rightRows", {"value"}, {"rightValue"})
	in
		Table.ToRows(secondExpand)`
	value := evalWithStandardLibrary(t, source)
	want := `{{1, "L1", "R1"}, {1, "L1", "R2"}, {1, "L2", "R1"}, {1, "L2", "R2"}}`
	if got := value.String(); got != want {
		t.Fatalf("multi NestedJoin expansion result=%s, want %s", got, want)
	}
}


// P10-1870 verifies that two consumers of the same NestedJoin child table
// receive independent cursors, even when reads are interleaved and one
// consumer closes before the other reaches EOF.
func TestMSourceNestedJoinChildTableSupportsInterleavedIndependentConsumers(t *testing.T) {
	source := `let
		left = Table.FromRecords({[id = 1]}),
		right = Table.FromRecords({
			[key = 1, label = "first"],
			[key = 1, label = "second"],
			[key = 1, label = "third"]
		}),
		joined = Table.NestedJoin(left, {"id"}, right, {"key"}, "matches", JoinKind.LeftOuter)
	in
		joined`
	outerValue := evalWithStandardLibrary(t, source)
	outer, ok := outerValue.Table()
	if !ok { t.Fatalf("NestedJoin result kind=%v, want table", outerValue.Kind()) }
	outerIterator, err := outer.Iterate()
	if err != nil { t.Fatalf("outer Iterate: %v", err) }
	defer outerIterator.Close()
	outerRow, ok, err := outerIterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("outer Next=(%t,%v), want row", ok, err) }
	nestedValue, found, err := outerRow.FieldWithContext("matches", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("matches field found=%t err=%v", found, err) }
	nested, ok := nestedValue.Table()
	if !ok { t.Fatalf("matches kind=%v, want table", nestedValue.Kind()) }

	first, err := nested.Iterate()
	if err != nil { t.Fatalf("first child Iterate: %v", err) }
	second, err := nested.Iterate()
	if err != nil { t.Fatalf("second child Iterate: %v", err) }
	defer second.Close()

	readLabel := func(name string, iterator TableRowIterator) string {
		t.Helper()
		row, ok, err := iterator.Next(NewEvaluationContext())
		if err != nil || !ok { t.Fatalf("%s Next=(%t,%v), want row", name, ok, err) }
		value, found, err := row.FieldWithContext("label", NewEvaluationContext())
		if err != nil || !found { t.Fatalf("%s label found=%t err=%v", name, found, err) }
		label, ok := value.Text()
		if !ok { t.Fatalf("%s label kind=%v, want text", name, value.Kind()) }
		return label
	}
	if got := readLabel("first consumer", first); got != "first" { t.Fatalf("first consumer first row=%q", got) }
	if got := readLabel("second consumer", second); got != "first" { t.Fatalf("second consumer first row=%q; cursor leaked from first", got) }
	if got := readLabel("first consumer", first); got != "second" { t.Fatalf("first consumer second row=%q", got) }

	if err := first.Close(); err != nil { t.Fatalf("close first consumer: %v", err) }
	if got := readLabel("second consumer after first closed", second); got != "second" {
		t.Fatalf("second consumer after first closed=%q; closing sibling changed its cursor", got)
	}
	if got := readLabel("second consumer", second); got != "third" { t.Fatalf("second consumer third row=%q", got) }
	if _, ok, err := second.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("second consumer EOF=(%t,%v), want clean EOF", ok, err)
	}
}


// P10-1871 checks cancellation and EvaluationContext isolation across two
// ExpandTableColumn consumers traversing the same NestedJoin child table.
func TestMSourceNestedJoinExpandConsumersIsolateCancellationAndClose(t *testing.T) {
	source := `let
		left = Table.FromRecords({[id = 1]}),
		right = Table.FromRecords({
			[key = 1, label = "one"],
			[key = 1, label = "two"],
			[key = 1, label = "three"]
		}),
		joined = Table.NestedJoin(left, {"id"}, right, {"key"}, "matches", JoinKind.LeftOuter),
		expanded = Table.ExpandTableColumn(joined, "matches", {"label"}, {"label"})
	in
		expanded`
	value := evalWithStandardLibrary(t, source)
	table, ok := value.Table()
	if !ok { t.Fatalf("expanded result kind=%v, want table", value.Kind()) }
	first, err := table.Iterate()
	if err != nil { t.Fatalf("first Iterate: %v", err) }
	second, err := table.Iterate()
	if err != nil { t.Fatalf("second Iterate: %v", err) }

	host, cancel := context.WithCancel(context.Background())
	cancel()
	cancelledContext := NewEvaluationContextWithContext(host)
	if _, ok, err := first.Next(cancelledContext); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled first consumer Next=(%t,%v), want context cancellation", ok, err)
	}

	read := func(name string, iterator TableRowIterator, ctx *EvaluationContext) string {
		t.Helper()
		row, ok, err := iterator.Next(ctx)
		if err != nil || !ok { t.Fatalf("%s Next=(%t,%v), want row", name, ok, err) }
		field, found, err := row.FieldWithContext("label", ctx)
		if err != nil || !found { t.Fatalf("%s label found=%t err=%v", name, found, err) }
		label, ok := field.Text()
		if !ok { t.Fatalf("%s label kind=%v, want text", name, field.Kind()) }
		return label
	}
	secondContext := NewEvaluationContext()
	firstRetryContext := NewEvaluationContext()
	if got := read("second consumer", second, secondContext); got != "one" {
		t.Fatalf("second consumer first row=%q, want one", got)
	}
	if got := read("first consumer retry", first, firstRetryContext); got != "one" {
		t.Fatalf("first consumer retry first row=%q, want one", got)
	}
	if err := first.Close(); err != nil { t.Fatalf("first Close: %v", err) }
	if got := read("second consumer after sibling Close", second, secondContext); got != "two" {
		t.Fatalf("second consumer after sibling Close=%q, want two", got)
	}
	if got := read("second consumer", second, secondContext); got != "three" {
		t.Fatalf("second consumer third row=%q, want three", got)
	}
	if _, ok, err := second.Next(secondContext); err != nil || ok {
		t.Fatalf("second consumer EOF=(%t,%v), want clean EOF", ok, err)
	}
	if err := second.Close(); err != nil { t.Fatalf("second Close: %v", err) }
}


// P10-1872 runs two independent Expand traversals concurrently. Both traversals
// demand the same lazy NestedJoin field and then iterate its nested Table.
func TestMSourceNestedJoinExpandConcurrentConsumersShareLazyNestedTableSafely(t *testing.T) {
	source := `let
		left = Table.FromRecords({[id = 1]}),
		right = Table.FromRecords({
			[key = 1, label = "alpha"],
			[key = 1, label = "beta"],
			[key = 1, label = "gamma"]
		}),
		joined = Table.NestedJoin(left, {"id"}, right, {"key"}, "matches", JoinKind.LeftOuter),
		expanded = Table.ExpandTableColumn(joined, "matches", {"label"}, {"label"})
	in
		expanded`
	value := evalWithStandardLibrary(t, source)
	table, ok := value.Table()
	if !ok { t.Fatalf("expanded result kind=%v, want table", value.Kind()) }

	const consumers = 2
	start := make(chan struct{})
	var wg sync.WaitGroup
	// Each consumer can report one Next failure and one deferred Close failure.
	errs := make(chan error, consumers*2)
	for consumer := 0; consumer < consumers; consumer++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			iterator, err := table.Iterate()
			if err != nil { errs <- fmt.Errorf("consumer %d Iterate: %w", id, err); return }
			defer func() {
				if closeErr := iterator.Close(); closeErr != nil { errs <- fmt.Errorf("consumer %d Close: %w", id, closeErr) }
			}()
			<-start
			ctx := NewEvaluationContext()
			want := []string{"alpha", "beta", "gamma"}
			for index, expected := range want {
				row, ok, nextErr := iterator.Next(ctx)
				if nextErr != nil || !ok {
					errs <- fmt.Errorf("consumer %d row %d: Next=(%t,%v)", id, index, ok, nextErr)
					return
				}
				field, found, fieldErr := row.FieldWithContext("label", ctx)
				if fieldErr != nil || !found {
					errs <- fmt.Errorf("consumer %d row %d: label found=%t err=%v", id, index, found, fieldErr)
					return
				}
				got, textOK := field.Text()
				if !textOK || got != expected {
					errs <- fmt.Errorf("consumer %d row %d label=%q, want %q", id, index, got, expected)
					return
				}
			}
			if _, ok, nextErr := iterator.Next(ctx); nextErr != nil || ok {
				errs <- fmt.Errorf("consumer %d EOF=(%t,%v), want clean EOF", id, ok, nextErr)
			}
		}(consumer)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}


// P10-1873 verifies that one Expand consumer exhausting its own byte budget
// cannot poison a sibling traversal or prevent a later retry with a larger
// EvaluationContext.
func TestMSourceNestedJoinExpandConsumersIsolateByteBudgets(t *testing.T) {
	source := `let
		left = Table.FromRecords({[id = 1]}),
		right = Table.FromRecords({
			[key = 1, label = "alpha"],
			[key = 1, label = "beta"]
		}),
		joined = Table.NestedJoin(left, {"id"}, right, {"key"}, "matches", JoinKind.LeftOuter),
		expanded = Table.ExpandTableColumn(joined, "matches", {"label"}, {"label"})
	in
		expanded`
	value := evalWithStandardLibrary(t, source)
	table, ok := value.Table()
	if !ok { t.Fatalf("expanded result kind=%v, want table", value.Kind()) }
	limitedIterator, err := table.Iterate()
	if err != nil { t.Fatalf("limited Iterate: %v", err) }
	defer limitedIterator.Close()
	healthyIterator, err := table.Iterate()
	if err != nil { t.Fatalf("healthy Iterate: %v", err) }
	defer healthyIterator.Close()

	limited := NewEvaluationContextWithLimits(nil, 100, 47)
	if _, ok, err := limitedIterator.Next(limited); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited consumer Next=(%t,%v), want byte-limit error", ok, err)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("limited consumer retained %d bytes after failed working-set reservation, want 0", got)
	}

	readLabel := func(name string, iterator TableRowIterator, ctx *EvaluationContext, want string) {
		t.Helper()
		row, ok, err := iterator.Next(ctx)
		if err != nil || !ok { t.Fatalf("%s Next=(%t,%v), want row", name, ok, err) }
		field, found, err := row.FieldWithContext("label", ctx)
		if err != nil || !found { t.Fatalf("%s label found=%t err=%v", name, found, err) }
		got, valid := field.Text()
		if !valid || got != want { t.Fatalf("%s label=%q valid=%t, want %q", name, got, valid, want) }
	}
	readLabel("healthy sibling", healthyIterator, NewEvaluationContext(), "alpha")
	readLabel("limited consumer retry", limitedIterator, NewEvaluationContext(), "alpha")
	readLabel("healthy sibling continuation", healthyIterator, NewEvaluationContext(), "beta")
	readLabel("limited consumer continuation", limitedIterator, NewEvaluationContext(), "beta")

	if _, ok, err := healthyIterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("healthy sibling EOF=(%t,%v), want clean EOF", ok, err)
	}
	if _, ok, err := limitedIterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("limited consumer EOF=(%t,%v), want clean EOF", ok, err)
	}
}

// P10-1874 verifies that a concurrent consumer failing its Expand working-set
// reservation cannot affect a sibling's traversal, and that the failed
// consumer can retry independently with a sufficient budget.
func TestMSourceNestedJoinExpandConcurrentByteBudgetFailureIsIsolated(t *testing.T) {
	source := `let
		left = Table.FromRecords({[id = 1]}),
		right = Table.FromRecords({
			[key = 1, label = "alpha"],
			[key = 1, label = "beta"],
			[key = 1, label = "gamma"]
		}),
		joined = Table.NestedJoin(left, {"id"}, right, {"key"}, "matches", JoinKind.LeftOuter),
		expanded = Table.ExpandTableColumn(joined, "matches", {"label"}, {"label"})
	in
		expanded`
	value := evalWithStandardLibrary(t, source)
	table, ok := value.Table()
	if !ok {
		t.Fatalf("expanded result kind=%v, want table", value.Kind())
	}

	limitedIterator, err := table.Iterate()
	if err != nil {
		t.Fatalf("limited Iterate: %v", err)
	}
	defer limitedIterator.Close()
	healthyIterator, err := table.Iterate()
	if err != nil {
		t.Fatalf("healthy Iterate: %v", err)
	}
	defer healthyIterator.Close()

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	limitedContext := NewEvaluationContextWithLimits(nil, 100, 47)

	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		if _, hasRow, nextErr := limitedIterator.Next(limitedContext); hasRow || !errors.Is(nextErr, ErrEvaluationByteLimit) {
			errs <- fmt.Errorf("limited consumer Next=(%t,%v), want byte-limit error", hasRow, nextErr)
			return
		}
		if consumed := limitedContext.BytesConsumed(); consumed != 0 {
			errs <- fmt.Errorf("limited consumer retained %d bytes after failed reservation, want 0", consumed)
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		ctx := NewEvaluationContext()
		want := []string{"alpha", "beta", "gamma"}
		for index, expected := range want {
			row, hasRow, nextErr := healthyIterator.Next(ctx)
			if nextErr != nil || !hasRow {
				errs <- fmt.Errorf("healthy consumer row %d Next=(%t,%v)", index, hasRow, nextErr)
				return
			}
			field, found, fieldErr := row.FieldWithContext("label", ctx)
			if fieldErr != nil || !found {
				errs <- fmt.Errorf("healthy consumer row %d label found=%t err=%v", index, found, fieldErr)
				return
			}
			got, textOK := field.Text()
			if !textOK || got != expected {
				errs <- fmt.Errorf("healthy consumer row %d label=%q, want %q", index, got, expected)
				return
			}
		}
		if _, hasRow, nextErr := healthyIterator.Next(ctx); nextErr != nil || hasRow {
			errs <- fmt.Errorf("healthy consumer EOF=(%t,%v), want clean EOF", hasRow, nextErr)
		}
	}()

	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	retryContext := NewEvaluationContext()
	row, hasRow, err := limitedIterator.Next(retryContext)
	if err != nil || !hasRow {
		t.Fatalf("limited consumer retry Next=(%t,%v), want first row", hasRow, err)
	}
	field, found, err := row.FieldWithContext("label", retryContext)
	if err != nil || !found {
		t.Fatalf("limited consumer retry label found=%t err=%v", found, err)
	}
	if got, textOK := field.Text(); !textOK || got != "alpha" {
		t.Fatalf("limited consumer retry label=%q valid=%t, want alpha", got, textOK)
	}
	for index, expected := range []string{"beta", "gamma"} {
		row, hasRow, err = limitedIterator.Next(retryContext)
		if err != nil || !hasRow {
			t.Fatalf("limited consumer continuation row %d Next=(%t,%v)", index, hasRow, err)
		}
		field, found, err = row.FieldWithContext("label", retryContext)
		if err != nil || !found {
			t.Fatalf("limited consumer continuation row %d label found=%t err=%v", index, found, err)
		}
		if got, textOK := field.Text(); !textOK || got != expected {
			t.Fatalf("limited consumer continuation row %d label=%q valid=%t, want %q", index, got, textOK, expected)
		}
	}
	if _, hasRow, err := limitedIterator.Next(retryContext); err != nil || hasRow {
		t.Fatalf("limited consumer EOF=(%t,%v), want clean EOF", hasRow, err)
	}
}

// P10-1875 verifies repeated transient byte-budget failures do not advance
// or poison a NestedJoin/Expand iterator, and that a later sufficiently
// provisioned context resumes the exact pending row.
func TestMSourceNestedJoinExpandRepeatedBudgetFailuresRemainRetryable(t *testing.T) {
	source := `let
		left = Table.FromRecords({[id = 1]}),
		right = Table.FromRecords({
			[key = 1, label = "alpha"],
			[key = 1, label = "beta"],
			[key = 1, label = "gamma"]
		}),
		joined = Table.NestedJoin(left, {"id"}, right, {"key"}, "matches", JoinKind.LeftOuter),
		expanded = Table.ExpandTableColumn(joined, "matches", {"label"}, {"label"})
	in
		expanded`
	value := evalWithStandardLibrary(t, source)
	table, ok := value.Table()
	if !ok {
		t.Fatalf("expanded result kind=%v, want table", value.Kind())
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	defer iterator.Close()

	for attempt := 0; attempt < 3; attempt++ {
		ctx := NewEvaluationContextWithLimits(nil, 100, 47)
		if _, hasRow, nextErr := iterator.Next(ctx); hasRow || !errors.Is(nextErr, ErrEvaluationByteLimit) {
			t.Fatalf("budget attempt %d Next=(%t,%v), want byte-limit error", attempt, hasRow, nextErr)
		}
		if consumed := ctx.BytesConsumed(); consumed != 0 {
			t.Fatalf("budget attempt %d retained %d bytes, want 0", attempt, consumed)
		}
	}

	// A canceled turn must also leave the same pending logical row available.
	host, cancel := context.WithCancel(context.Background())
	cancel()
	cancelled := NewEvaluationContextWithContext(host)
	if _, hasRow, nextErr := iterator.Next(cancelled); hasRow || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("cancelled retry Next=(%t,%v), want context cancellation", hasRow, nextErr)
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	for index, expected := range []string{"alpha", "beta", "gamma"} {
		row, hasRow, nextErr := iterator.Next(ctx)
		if nextErr != nil || !hasRow {
			t.Fatalf("recovered row %d Next=(%t,%v), want row", index, hasRow, nextErr)
		}
		field, found, fieldErr := row.FieldWithContext("label", ctx)
		if fieldErr != nil || !found {
			t.Fatalf("recovered row %d label found=%t err=%v", index, found, fieldErr)
		}
		if got, textOK := field.Text(); !textOK || got != expected {
			t.Fatalf("recovered row %d label=%q valid=%t, want %q", index, got, textOK, expected)
		}
	}
	if _, hasRow, nextErr := iterator.Next(ctx); nextErr != nil || hasRow {
		t.Fatalf("recovered iterator EOF=(%t,%v), want clean EOF", hasRow, nextErr)
	}
}

// closeProbeIterator records ownership release and can expose a deterministic
// cleanup failure without involving a table factory or external resources.
type p101876CloseProbeIterator struct {
	closeCalls *int
	closeErr error
	nextErr error
	nextPanic any
	closePanic any
}

func (it *p101876CloseProbeIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.nextPanic != nil { panic(it.nextPanic) }
	if it.nextErr != nil { return Value{}, false, it.nextErr }
	return Value{}, false, nil
}

func (it *p101876CloseProbeIterator) Close() error {
	(*it.closeCalls)++
	if it.closePanic != nil { panic(it.closePanic) }
	return it.closeErr
}

// tableIteratorCleanupPending reports that a failed Close leaves nothing to retry:
// the probe released the single resource it models, so the owning wrapper must
// not replay Close on later attempts.
func (it *p101876CloseProbeIterator) tableIteratorCleanupPending() bool { return false }

// P10-1876 verifies Expand closes both owned iterator layers exactly once,
// preserves independent cleanup errors, and replays the stable result.
func TestExpandTableColumnCloseReleasesNestedAndOuterExactlyOnce(t *testing.T) {
	nestedCloseErr := errors.New("nested close failure")
	outerCloseErr := errors.New("outer close failure")
	nestedCalls, outerCalls := 0, 0
	iterator := &expandTableColumnIterator{
		outer: &p101876CloseProbeIterator{closeCalls: &outerCalls, closeErr: outerCloseErr},
		nested: &p101876CloseProbeIterator{closeCalls: &nestedCalls, closeErr: nestedCloseErr},
		pendingOuter: NullValue(),
		pendingSourceRow: NullValue(),
		hasPendingSourceRow: true,
		pendingNestedRow: NullValue(),
		hasPendingNestedRow: true,
		fields: []string{"value"},
		outputNames: []string{"expanded"},
		optionalFields: map[string]bool{"value": true},
		column: "nested",
		outerColumnCount: 2,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, nestedCloseErr) || !errors.Is(firstErr, outerCloseErr) {
		t.Fatalf("Close error=%v, want both nested and outer cleanup causes", firstErr)
	}
	if nestedCalls != 1 || outerCalls != 1 {
		t.Fatalf("Close calls nested=%d outer=%d, want exactly one each", nestedCalls, outerCalls)
	}
	if iterator.nested != nil || iterator.outer != nil {
		t.Fatalf("Close retained owned iterators: nested=%v outer=%v", iterator.nested, iterator.outer)
	}
	if iterator.hasPendingSourceRow || iterator.hasPendingNestedRow || len(iterator.fields) != 0 || len(iterator.outputNames) != 0 {
		t.Fatalf("Close retained pending expansion state")
	}
	if secondErr := iterator.Close(); secondErr != firstErr {
		t.Fatalf("second Close error=%v, want stable first error %v", secondErr, firstErr)
	}
	if nestedCalls != 1 || outerCalls != 1 {
		t.Fatalf("repeated Close calls nested=%d outer=%d, want exactly one each", nestedCalls, outerCalls)
	}
}

// P10-1877 exercises the implicit cleanup path when the nested iterator
// reaches EOF but its Close fails. Expand must still close the outer iterator
// and retain the terminal cleanup result for subsequent Close calls.
func TestExpandTableColumnNestedEOFCloseFailureStillClosesOuter(t *testing.T) {
	nestedCloseErr := errors.New("nested EOF close failure")
	outerCloseErr := errors.New("outer cleanup failure")
	nestedCalls, outerCalls := 0, 0
	iterator := &expandTableColumnIterator{
		outer: &p101876CloseProbeIterator{closeCalls: &outerCalls, closeErr: outerCloseErr},
		nested: &p101876CloseProbeIterator{closeCalls: &nestedCalls, closeErr: nestedCloseErr},
	}
	_, hasRow, nextErr := iterator.Next(NewEvaluationContext())
	if hasRow || !errors.Is(nextErr, nestedCloseErr) || !errors.Is(nextErr, outerCloseErr) {
		t.Fatalf("Next=(%t,%v), want both nested and outer cleanup errors", hasRow, nextErr)
	}
	if nestedCalls != 1 || outerCalls != 1 {
		t.Fatalf("cleanup calls nested=%d outer=%d, want exactly one each", nestedCalls, outerCalls)
	}
	if got := iterator.Close(); got != nextErr {
		t.Fatalf("Close after terminal failure=%v, want stable terminal error %v", got, nextErr)
	}
	if nestedCalls != 1 || outerCalls != 1 {
		t.Fatalf("repeated cleanup calls nested=%d outer=%d, want exactly one each", nestedCalls, outerCalls)
	}
}

// P10-1877 also verifies a panic from nested Close is contained and does not
// prevent cleanup of the independently owned outer iterator.
func TestExpandTableColumnNestedClosePanicStillClosesOuter(t *testing.T) {
	nestedCalls, outerCalls := 0, 0
	iterator := &expandTableColumnIterator{
		outer: &p101876CloseProbeIterator{closeCalls: &outerCalls},
		nested: &p101876CloseProbeIterator{closeCalls: &nestedCalls, closePanic: "nested close panic"},
	}
	err := iterator.Close()
	if err == nil || !strings.Contains(err.Error(), "nested close panic") {
		t.Fatalf("Close error=%v, want contained nested close panic", err)
	}
	if nestedCalls != 1 || outerCalls != 1 {
		t.Fatalf("cleanup calls nested=%d outer=%d, want exactly one each", nestedCalls, outerCalls)
	}
	if repeated := iterator.Close(); repeated != err {
		t.Fatalf("repeated Close error=%v, want stable error %v", repeated, err)
	}
}

func TestIteratorWrappersRepeatedCloseReplayTerminalErrors(t *testing.T) {
	sourceErr := errors.New("source iteration failure")
	closeErr := errors.New("source close failure")
	newProbe := func() (*p101876CloseProbeIterator, *int) {
		calls := new(int)
		return &p101876CloseProbeIterator{closeCalls: calls, nextErr: sourceErr, closeErr: closeErr}, calls
	}
	tests := []struct {
		name string
		newIterator func(TableRowIterator) TableRowIterator
	}{
		{name: "validating", newIterator: func(inner TableRowIterator) TableRowIterator {
			return &validatingTableIterator{inner: inner}
		}},
		{name: "filter", newIterator: func(inner TableRowIterator) TableRowIterator {
			return &filterTableIterator{inner: inner}
		}},
		{name: "transform", newIterator: func(inner TableRowIterator) TableRowIterator {
			return &transformTableIterator{inner: inner, label: "test"}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			probe, calls := newProbe()
			iterator := test.newIterator(probe)
			_, ok, firstErr := iterator.Next(NewEvaluationContext())
			if ok || !errors.Is(firstErr, sourceErr) || !errors.Is(firstErr, closeErr) {
				t.Fatalf("Next=(%t,%v), want source and close errors", ok, firstErr)
			}
			if repeatedErr := iterator.Close(); repeatedErr != firstErr {
				t.Fatalf("repeated Close=%v, want cached terminal error %v", repeatedErr, firstErr)
			}
			if *calls != 1 {
				t.Fatalf("upstream Close calls=%d, want exactly one", *calls)
			}
		})
	}
}

// P10-1880 checks the EOF path, where cleanup itself becomes the terminal
// result. Every wrapper must replay that same error through both Next and
// Close, without closing its source more than once.
func TestIteratorWrappersEOFCloseFailureIsStable(t *testing.T) {
	closeErr := errors.New("EOF cleanup failure")
	tests := []struct {
		name string
		newIterator func(TableRowIterator) TableRowIterator
	}{
		{name: "validating", newIterator: func(inner TableRowIterator) TableRowIterator {
			return &validatingTableIterator{inner: inner}
		}},
		{name: "filter", newIterator: func(inner TableRowIterator) TableRowIterator {
			return &filterTableIterator{inner: inner}
		}},
		{name: "fused-filter", newIterator: func(inner TableRowIterator) TableRowIterator {
			return &fusedFilterTableIterator{inner: inner}
		}},
		{name: "project-filter", newIterator: func(inner TableRowIterator) TableRowIterator {
			return &projectFilterTableIterator{inner: inner}
		}},
		{name: "filter-project", newIterator: func(inner TableRowIterator) TableRowIterator {
			return &filterProjectTableIterator{inner: inner}
		}},
		{name: "transform", newIterator: func(inner TableRowIterator) TableRowIterator {
			return &transformTableIterator{inner: inner, label: "test"}
		}},
		{name: "distinct", newIterator: func(inner TableRowIterator) TableRowIterator {
			return &distinctTableIterator{inner: inner}
		}},
		{name: "project-distinct", newIterator: func(inner TableRowIterator) TableRowIterator {
			return &projectDistinctTableIterator{inner: inner}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			closeCalls := 0
			probe := &p101876CloseProbeIterator{closeCalls: &closeCalls, closeErr: closeErr}
			iterator := test.newIterator(probe)
			_, ok, firstErr := iterator.Next(NewEvaluationContext())
			if ok || firstErr != closeErr {
				t.Fatalf("first Next=(%t,%v), want EOF cleanup error %v", ok, firstErr, closeErr)
			}
			if _, nextOK, nextErr := iterator.Next(NewEvaluationContext()); nextOK || nextErr != firstErr {
				t.Fatalf("repeated Next=(%t,%v), want stable terminal error %v", nextOK, nextErr, firstErr)
			}
			if repeatedErr := iterator.Close(); repeatedErr != firstErr {
				t.Fatalf("Close after EOF=%v, want stable terminal error %v", repeatedErr, firstErr)
			}
			if closeCalls != 1 {
				t.Fatalf("upstream Close calls=%d, want exactly one", closeCalls)
			}
		})
	}
}

func TestIteratorWrappersNextPanicAndCloseFailureAreStable(t *testing.T) {
	closeErr := errors.New("panic-path close failure")
	tests := []struct {
		name string
		newIterator func(TableRowIterator) TableRowIterator
	}{
		{name: "validating", newIterator: func(inner TableRowIterator) TableRowIterator { return &validatingTableIterator{inner: inner} }},
		{name: "filter", newIterator: func(inner TableRowIterator) TableRowIterator { return &filterTableIterator{inner: inner} }},
		{name: "fused-filter", newIterator: func(inner TableRowIterator) TableRowIterator { return &fusedFilterTableIterator{inner: inner} }},
		{name: "project-filter", newIterator: func(inner TableRowIterator) TableRowIterator { return &projectFilterTableIterator{inner: inner} }},
		{name: "filter-project", newIterator: func(inner TableRowIterator) TableRowIterator { return &filterProjectTableIterator{inner: inner} }},
		{name: "transform", newIterator: func(inner TableRowIterator) TableRowIterator { return &transformTableIterator{inner: inner, label: "test"} }},
		{name: "distinct", newIterator: func(inner TableRowIterator) TableRowIterator { return &distinctTableIterator{inner: inner} }},
		{name: "project-distinct", newIterator: func(inner TableRowIterator) TableRowIterator { return &projectDistinctTableIterator{inner: inner} }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			closeCalls := 0
			probe := &p101876CloseProbeIterator{closeCalls: &closeCalls, nextPanic: "source next panic", closeErr: closeErr}
			iterator := test.newIterator(probe)
			_, ok, firstErr := iterator.Next(NewEvaluationContext())
			if ok || firstErr == nil || !strings.Contains(firstErr.Error(), "source next panic") || !errors.Is(firstErr, closeErr) {
				t.Fatalf("Next=(%t,%v), want contained Next panic and cleanup failure", ok, firstErr)
			}
			if repeatedErr := iterator.Close(); repeatedErr != firstErr {
				t.Fatalf("repeated Close=%v, want stable terminal error %v", repeatedErr, firstErr)
			}
			if _, nextOK, nextErr := iterator.Next(NewEvaluationContext()); nextOK || nextErr != firstErr {
				t.Fatalf("repeated Next=(%t,%v), want stable terminal error %v", nextOK, nextErr, firstErr)
			}
			if closeCalls != 1 { t.Fatalf("upstream Close calls=%d, want exactly one", closeCalls) }
		})
	}
}

// P10-1881 exercises error propagation through several owned wrapper layers.
// Every layer must terminate, release its upstream reference, and preserve the
// original source and cleanup causes without repeating the physical Close.
func TestNestedIteratorWrappersPropagateTerminalAndCleanupErrors(t *testing.T) {
	sourceErr := errors.New("nested source operation failure")
	closeErr := errors.New("nested source cleanup failure")
	closeCalls := 0
	probe := &p101876CloseProbeIterator{
		closeCalls: &closeCalls,
		nextErr: sourceErr,
		closeErr: closeErr,
	}
	validating := &validatingTableIterator{inner: probe}
	transform := &transformTableIterator{inner: validating, label: "test"}
	filter := &filterTableIterator{inner: transform}
	outer := &distinctTableIterator{inner: filter, seen: make(map[string]struct{})}

	_, ok, firstErr := outer.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, sourceErr) || !errors.Is(firstErr, closeErr) {
		t.Fatalf("outer Next=(%t,%v), want original operation and cleanup causes", ok, firstErr)
	}
	for name, closed := range map[string]bool{
		"validating": validating.closed,
		"transform": transform.closed,
		"filter": filter.closed,
		"distinct": outer.closed,
	} {
		if !closed { t.Errorf("%s wrapper was not marked closed after terminal propagation", name) }
	}
	if probe != nil && closeCalls != 1 {
		t.Fatalf("physical source Close calls=%d, want exactly one", closeCalls)
	}
	if repeatedErr := outer.Close(); repeatedErr != firstErr {
		t.Fatalf("outer repeated Close=%v, want cached terminal result %v", repeatedErr, firstErr)
	}
	if _, nextOK, nextErr := outer.Next(NewEvaluationContext()); nextOK || nextErr != firstErr {
		t.Fatalf("outer repeated Next=(%t,%v), want cached terminal result %v", nextOK, nextErr, firstErr)
	}
	if closeCalls != 1 {
		t.Fatalf("physical source Close calls after replay=%d, want exactly one", closeCalls)
	}
}

func TestNestedIteratorWrappersPreserveClosePanicCause(t *testing.T) {
	sourceErr := errors.New("nested source operation failure")
	closeCalls := 0
	probe := &p101876CloseProbeIterator{
		closeCalls: &closeCalls,
		nextErr: sourceErr,
		closePanic: "nested source close panic",
	}
	validating := &validatingTableIterator{inner: probe}
	transform := &transformTableIterator{inner: validating, label: "test"}
	filter := &filterTableIterator{inner: transform}
	outer := &distinctTableIterator{inner: filter, seen: make(map[string]struct{})}

	_, ok, firstErr := outer.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, sourceErr) || !strings.Contains(firstErr.Error(), "nested source close panic") {
		t.Fatalf("outer Next=(%t,%v), want source error and contained Close panic", ok, firstErr)
	}
	if !validating.closed || !transform.closed || !filter.closed || !outer.closed {
		t.Fatalf("wrapper closure states validating=%t transform=%t filter=%t distinct=%t, want all closed",
			validating.closed, transform.closed, filter.closed, outer.closed)
	}
	if closeCalls != 1 { t.Fatalf("physical source Close calls=%d, want exactly one", closeCalls) }
	if repeated := outer.Close(); repeated != firstErr {
		t.Fatalf("repeated outer Close=%v, want cached terminal result %v", repeated, firstErr)
	}
	if closeCalls != 1 { t.Fatalf("physical source Close calls after replay=%d, want exactly one", closeCalls) }
}

// P10-1882 covers the full two-resource cleanup matrix. A panic in either
// owned iterator must not prevent the other Close attempt, and independent
// returned errors/panics must remain observable from the aggregate result.
func TestExpandTableColumnClosePreservesMixedNestedAndOuterFailures(t *testing.T) {
	nestedErr := errors.New("nested resource close error")
	outerErr := errors.New("outer resource close error")
	tests := []struct {
		name string
		nestedCloseErr error
		nestedClosePanic any
		outerCloseErr error
		outerClosePanic any
		wantNestedErr bool
		wantOuterErr bool
		wantNestedPanic bool
		wantOuterPanic bool
	}{
		{name: "nested panic plus outer error", nestedClosePanic: "nested resource panic", outerCloseErr: outerErr, wantOuterErr: true, wantNestedPanic: true},
		{name: "nested error plus outer panic", nestedCloseErr: nestedErr, outerClosePanic: "outer resource panic", wantNestedErr: true, wantOuterPanic: true},
		{name: "both panic", nestedClosePanic: "nested resource panic", outerClosePanic: "outer resource panic", wantNestedPanic: true, wantOuterPanic: true},
		{name: "both errors", nestedCloseErr: nestedErr, outerCloseErr: outerErr, wantNestedErr: true, wantOuterErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			nestedCalls, outerCalls := 0, 0
			iterator := &expandTableColumnIterator{
				nested: &p101876CloseProbeIterator{
					closeCalls: &nestedCalls,
					closeErr: test.nestedCloseErr,
					closePanic: test.nestedClosePanic,
				},
				outer: &p101876CloseProbeIterator{
					closeCalls: &outerCalls,
					closeErr: test.outerCloseErr,
					closePanic: test.outerClosePanic,
				},
			}
			firstErr := iterator.Close()
			if firstErr == nil {
				t.Fatal("Close returned nil for injected cleanup failures")
			}
			if test.wantNestedErr && !errors.Is(firstErr, nestedErr) {
				t.Errorf("aggregate error %v does not preserve nested error", firstErr)
			}
			if test.wantOuterErr && !errors.Is(firstErr, outerErr) {
				t.Errorf("aggregate error %v does not preserve outer error", firstErr)
			}
			if test.wantNestedPanic && !strings.Contains(firstErr.Error(), "nested resource panic") {
				t.Errorf("aggregate error %v does not preserve nested panic", firstErr)
			}
			if test.wantOuterPanic && !strings.Contains(firstErr.Error(), "outer resource panic") {
				t.Errorf("aggregate error %v does not preserve outer panic", firstErr)
			}
			if nestedCalls != 1 || outerCalls != 1 {
				t.Fatalf("Close calls nested=%d outer=%d, want exactly one each", nestedCalls, outerCalls)
			}
			if iterator.nested != nil || iterator.outer != nil {
				t.Fatal("Close retained one or more owned iterator references")
			}
			if repeated := iterator.Close(); repeated != firstErr {
				t.Fatalf("repeated Close=%v, want exact cached error %v", repeated, firstErr)
			}
			if nestedCalls != 1 || outerCalls != 1 {
				t.Fatalf("repeated Close calls nested=%d outer=%d, want exactly one each", nestedCalls, outerCalls)
			}
		})
	}
}

// P10-1883 uses a fixed-seed operation sequence to check Expand's terminal
// lifecycle model. Once a permanent source error is observed, arbitrary
// Next/Close repetitions must not reopen or re-close either owned resource.
func TestExpandTableColumnSeededTerminalLifecycleSequence(t *testing.T) {
	const seed uint32 = 0x5eed1883
	state := seed
	nextOperation := func() uint32 {
		state = state*1664525 + 1013904223
		return state
	}

	sourceErr := errors.New("seeded outer source failure")
	closeErr := errors.New("seeded outer cleanup failure")
	closeCalls := 0
	iterator := &expandTableColumnIterator{
		outer: &p101876CloseProbeIterator{
			closeCalls: &closeCalls,
			nextErr: sourceErr,
			closeErr: closeErr,
		},
	}

	_, ok, terminalErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(terminalErr, sourceErr) || !errors.Is(terminalErr, closeErr) {
		t.Fatalf("seed=%#x initial Next=(%t,%v), want source and cleanup causes", seed, ok, terminalErr)
	}
	if !iterator.closed {
		t.Fatalf("seed=%#x iterator not closed after permanent failure", seed)
	}

	for step := 0; step < 128; step++ {
		op := nextOperation() % 2
		switch op {
		case 0:
			_, nextOK, nextErr := iterator.Next(NewEvaluationContext())
			if nextOK || nextErr != terminalErr {
				t.Fatalf("seed=%#x step=%d Next=(%t,%v), want cached terminal error %v", seed, step, nextOK, nextErr, terminalErr)
			}
		case 1:
			closeResult := iterator.Close()
			if closeResult != terminalErr {
				t.Fatalf("seed=%#x step=%d Close=%v, want cached terminal error %v", seed, step, closeResult, terminalErr)
			}
		}
		if !iterator.closed {
			t.Fatalf("seed=%#x step=%d iterator unexpectedly reopened", seed, step)
		}
		if closeCalls != 1 {
			t.Fatalf("seed=%#x step=%d physical Close calls=%d, want exactly one", seed, step, closeCalls)
		}
		if iterator.outer != nil || iterator.nested != nil {
			t.Fatalf("seed=%#x step=%d iterator retained owned resources", seed, step)
		}
	}
}

// P10-1884 covers Expand's outer EOF boundary independently from nested EOF.
// A failing outer Close becomes the terminal result and must be replayed by
// both Next and Close without repeating physical cleanup.
func TestExpandTableColumnOuterEOFCloseFailureIsStable(t *testing.T) {
	closeErr := errors.New("outer EOF cleanup failure")
	closeCalls := 0
	outer := &p101876CloseProbeIterator{
		closeCalls: &closeCalls,
		closeErr: closeErr,
	}
	iterator := &expandTableColumnIterator{outer: outer}

	_, hasRow, firstErr := iterator.Next(NewEvaluationContext())
	if hasRow || !errors.Is(firstErr, closeErr) {
		t.Fatalf("first Next=(%t,%v), want outer EOF cleanup failure", hasRow, firstErr)
	}
	if !iterator.closed || iterator.outer != nil {
		t.Fatalf("EOF cleanup did not close and release outer iterator")
	}
	if closeCalls != 1 {
		t.Fatalf("outer Close calls=%d, want exactly one", closeCalls)
	}

	_, hasRow, nextErr := iterator.Next(NewEvaluationContext())
	if hasRow || nextErr != firstErr {
		t.Fatalf("repeated Next=(%t,%v), want identical terminal error %v", hasRow, nextErr, firstErr)
	}
	if closeErr := iterator.Close(); closeErr != firstErr {
		t.Fatalf("repeated Close=%v, want identical terminal error %v", closeErr, firstErr)
	}
	if closeCalls != 1 {
		t.Fatalf("replayed terminal operations repeated cleanup: Close calls=%d", closeCalls)
	}
}

// P10-1885 verifies that a transient nested Next failure preserves both
// iterator layers and can resume with a fresh EvaluationContext.
func TestExpandTableColumnTransientNestedFailurePreservesOwnership(t *testing.T) {
	nestedCalls, outerCalls := 0, 0
	nested := &p101876CloseProbeIterator{
		closeCalls: &nestedCalls,
		nextErr: context.Canceled,
	}
	outer := &p101876CloseProbeIterator{closeCalls: &outerCalls}
	iterator := &expandTableColumnIterator{
		outer: outer,
		nested: nested,
		pendingOuter: NullValue(),
		fields: []string{"value"},
		outputNames: []string{"expanded"},
		optionalFields: map[string]bool{"value": true},
		column: "nested",
		outerColumnCount: 2,
	}

	_, hasRow, firstErr := iterator.Next(NewEvaluationContext())
	if hasRow || !errors.Is(firstErr, context.Canceled) {
		t.Fatalf("transient nested Next=(%t,%v), want context cancellation", hasRow, firstErr)
	}
	if iterator.closed || iterator.nested != nested || iterator.outer != outer {
		t.Fatalf("transient failure changed iterator ownership: closed=%t nested=%p outer=%p", iterator.closed, iterator.nested, iterator.outer)
	}
	if nestedCalls != 0 || outerCalls != 0 {
		t.Fatalf("transient failure closed resources: nested=%d outer=%d", nestedCalls, outerCalls)
	}

	// The nested cursor is retryable. Clear the injected transient failure and
	// let it reach EOF; Expand must then close both layers exactly once.
	nested.nextErr = nil
	_, hasRow, retryErr := iterator.Next(NewEvaluationContext())
	if hasRow || retryErr != nil {
		t.Fatalf("fresh-context retry=(%t,%v), want clean EOF", hasRow, retryErr)
	}
	if !iterator.closed || iterator.nested != nil || iterator.outer != nil {
		t.Fatalf("successful retry did not release both iterator layers")
	}
	if nestedCalls != 1 || outerCalls != 1 {
		t.Fatalf("cleanup calls nested=%d outer=%d, want exactly one each", nestedCalls, outerCalls)
	}
}

// P10-1886 exercises cleanup-error propagation across two nested Expand
// layers. Each owned iterator fails Close independently; all causes must
// survive while every physical Close is still invoked exactly once.
func TestNestedExpandLayersPreserveAllCleanupFailures(t *testing.T) {
	leafCloseErr := errors.New("leaf nested close failure")
	middleOuterCloseErr := errors.New("middle outer close failure")
	rootOuterCloseErr := errors.New("root outer close failure")
	leafCalls, middleOuterCalls, rootOuterCalls := 0, 0, 0

	leaf := &p101876CloseProbeIterator{
		closeCalls: &leafCalls,
		closeErr: leafCloseErr,
	}
	middleOuter := &p101876CloseProbeIterator{
		closeCalls: &middleOuterCalls,
		closeErr: middleOuterCloseErr,
	}
	middle := &expandTableColumnIterator{
		outer: middleOuter,
		nested: leaf,
		pendingOuter: NullValue(),
		fields: []string{"value"},
		outputNames: []string{"middleValue"},
		optionalFields: map[string]bool{"value": true},
		column: "leaf",
		outerColumnCount: 2,
	}

	rootOuter := &p101876CloseProbeIterator{
		closeCalls: &rootOuterCalls,
		closeErr: rootOuterCloseErr,
	}
	root := &expandTableColumnIterator{
		outer: rootOuter,
		nested: middle,
		pendingOuter: NullValue(),
		fields: []string{"middleValue"},
		outputNames: []string{"rootValue"},
		optionalFields: map[string]bool{"middleValue": true},
		column: "middle",
		outerColumnCount: 2,
	}

	_, hasRow, nextErr := root.Next(NewEvaluationContext())
	if hasRow || !errors.Is(nextErr, leafCloseErr) ||
		!errors.Is(nextErr, middleOuterCloseErr) ||
		!errors.Is(nextErr, rootOuterCloseErr) {
		t.Fatalf("root Next=(%t,%v), want all three nested cleanup failures", hasRow, nextErr)
	}
	if leafCalls != 1 || middleOuterCalls != 1 || rootOuterCalls != 1 {
		t.Fatalf("Close calls leaf=%d middleOuter=%d rootOuter=%d, want exactly one each",
			leafCalls, middleOuterCalls, rootOuterCalls)
	}
	if !root.closed || !middle.closed || root.nested != nil || middle.nested != nil ||
		root.outer != nil || middle.outer != nil {
		t.Fatalf("nested Expand layers retained owned iterators after terminal cleanup")
	}
	if repeated := root.Close(); repeated != nextErr {
		t.Fatalf("root repeated Close=%v, want stable terminal error %v", repeated, nextErr)
	}
	if repeated := middle.Close(); repeated == nil ||
		!errors.Is(repeated, leafCloseErr) || !errors.Is(repeated, middleOuterCloseErr) {
		t.Fatalf("middle repeated Close=%v, want its stable cleanup failures", repeated)
	}
	if leafCalls != 1 || middleOuterCalls != 1 || rootOuterCalls != 1 {
		t.Fatalf("replayed Close repeated cleanup: leaf=%d middleOuter=%d rootOuter=%d",
			leafCalls, middleOuterCalls, rootOuterCalls)
	}
}

// P10-1887 verifies that a transient failure at the leaf of multiple Expand
// layers propagates without prematurely closing or detaching any owner.
func TestNestedExpandLayersPreserveOwnershipOnLeafCancellation(t *testing.T) {
	leafCalls, middleOuterCalls, rootOuterCalls := 0, 0, 0
	leaf := &p101876CloseProbeIterator{
		closeCalls: &leafCalls,
		nextErr: context.Canceled,
	}
	middleOuter := &p101876CloseProbeIterator{closeCalls: &middleOuterCalls}
	middle := &expandTableColumnIterator{
		outer: middleOuter,
		nested: leaf,
		pendingOuter: NullValue(),
		fields: []string{"value"},
		outputNames: []string{"middleValue"},
		optionalFields: map[string]bool{"value": true},
		column: "leaf",
		outerColumnCount: 2,
	}
	rootOuter := &p101876CloseProbeIterator{closeCalls: &rootOuterCalls}
	root := &expandTableColumnIterator{
		outer: rootOuter,
		nested: middle,
		pendingOuter: NullValue(),
		fields: []string{"middleValue"},
		outputNames: []string{"rootValue"},
		optionalFields: map[string]bool{"middleValue": true},
		column: "middle",
		outerColumnCount: 2,
	}

	_, hasRow, firstErr := root.Next(NewEvaluationContext())
	if hasRow || !errors.Is(firstErr, context.Canceled) {
		t.Fatalf("first root Next=(%t,%v), want leaf cancellation", hasRow, firstErr)
	}
	if root.closed || middle.closed || root.nested != middle ||
		middle.nested != leaf || root.outer != rootOuter || middle.outer != middleOuter {
		t.Fatalf("leaf cancellation changed nested ownership: root=%+v middle=%+v", root, middle)
	}
	if leafCalls != 0 || middleOuterCalls != 0 || rootOuterCalls != 0 {
		t.Fatalf("leaf cancellation triggered cleanup: leaf=%d middleOuter=%d rootOuter=%d",
			leafCalls, middleOuterCalls, rootOuterCalls)
	}

	// Retry from a fresh evaluation context. Once the leaf reaches EOF, both
	// Expand layers must unwind in order and release all three owned cursors.
	leaf.nextErr = nil
	_, hasRow, retryErr := root.Next(NewEvaluationContext())
	if hasRow || retryErr != nil {
		t.Fatalf("retry root Next=(%t,%v), want clean EOF", hasRow, retryErr)
	}
	if !root.closed || !middle.closed || root.nested != nil || middle.nested != nil ||
		root.outer != nil || middle.outer != nil {
		t.Fatalf("successful retry retained nested iterator ownership")
	}
	if leafCalls != 1 || middleOuterCalls != 1 || rootOuterCalls != 1 {
		t.Fatalf("cleanup calls leaf=%d middleOuter=%d rootOuter=%d, want exactly one each",
			leafCalls, middleOuterCalls, rootOuterCalls)
	}
}

// P10-1888 verifies that a byte-budget failure in a multi-stage
// NestedJoin/Expand pipeline leaves the composed iterator retryable and does
// not skip or duplicate rows when a later context has sufficient capacity.
func TestMSourceNestedExpandPipelineBudgetFailureAndCancellationRecover(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1]}),
		leftMatches = Table.FromRecords({
			[key = 1, value = "L1"],
			[key = 1, value = "L2"]
		}),
		rightMatches = Table.FromRecords({
			[key = 1, value = "R1"],
			[key = 1, value = "R2"]
		}),
		firstJoin = Table.NestedJoin(base, {"id"}, leftMatches, {"key"}, "leftRows", JoinKind.LeftOuter),
		secondJoin = Table.NestedJoin(firstJoin, {"id"}, rightMatches, {"key"}, "rightRows", JoinKind.LeftOuter),
		firstExpand = Table.ExpandTableColumn(secondJoin, "leftRows", {"value"}, {"leftValue"}),
		secondExpand = Table.ExpandTableColumn(firstExpand, "rightRows", {"value"}, {"rightValue"})
	in
		secondExpand`
	value := evalWithStandardLibrary(t, source)
	table, ok := value.Table()
	if !ok {
		t.Fatalf("pipeline result kind=%v, want table", value.Kind())
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	defer iterator.Close()

	for attempt := 0; attempt < 3; attempt++ {
		limited := NewEvaluationContextWithLimits(nil, 100, 47)
		if _, hasRow, nextErr := iterator.Next(limited); hasRow || !errors.Is(nextErr, ErrEvaluationByteLimit) {
			t.Fatalf("budget attempt %d Next=(%t,%v), want retryable byte-limit failure", attempt, hasRow, nextErr)
		}
		if consumed := limited.BytesConsumed(); consumed != 0 {
			t.Fatalf("budget attempt %d retained %d bytes, want 0", attempt, consumed)
		}
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	cancelled := NewEvaluationContextWithContext(host)
	if _, hasRow, nextErr := iterator.Next(cancelled); hasRow || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("cancelled turn Next=(%t,%v), want context cancellation", hasRow, nextErr)
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 8192)
	want := []string{
		`L1/R1`, `L1/R2`, `L2/R1`, `L2/R2`,
	}
	for index, expected := range want {
		row, hasRow, nextErr := iterator.Next(ctx)
		if nextErr != nil || !hasRow {
			t.Fatalf("recovered row %d Next=(%t,%v), want row", index, hasRow, nextErr)
		}
		left, leftOK, leftErr := row.FieldWithContext("leftValue", ctx)
		if leftErr != nil || !leftOK {
			t.Fatalf("recovered row %d leftValue found=%t err=%v", index, leftOK, leftErr)
		}
		right, rightOK, rightErr := row.FieldWithContext("rightValue", ctx)
		if rightErr != nil || !rightOK {
			t.Fatalf("recovered row %d rightValue found=%t err=%v", index, rightOK, rightErr)
		}
		leftText, leftTextOK := left.Text()
		rightText, rightTextOK := right.Text()
		got := leftText + "/" + rightText
		if !leftTextOK || !rightTextOK || got != expected {
			t.Fatalf("recovered row %d=%q, want %q", index, got, expected)
		}
	}
	if _, hasRow, nextErr := iterator.Next(ctx); nextErr != nil || hasRow {
		t.Fatalf("recovered pipeline EOF=(%t,%v), want clean EOF", hasRow, nextErr)
	}
}

// P10-1889 extends budget/cancellation recovery coverage across SelectRows,
// ensuring a filter layered over two Expand stages neither advances its
// upstream cursor on transient failure nor changes the surviving row order.
func TestMSourceNestedExpandSelectRowsBudgetFailureAndCancellationRecover(t *testing.T) {
	source := `let
		base = Table.FromRecords({[id = 1]}),
		leftMatches = Table.FromRecords({
			[key = 1, value = "L1"],
			[key = 1, value = "L2"]
		}),
		rightMatches = Table.FromRecords({
			[key = 1, value = "R1"],
			[key = 1, value = "R2"]
		}),
		firstJoin = Table.NestedJoin(base, {"id"}, leftMatches, {"key"}, "leftRows", JoinKind.LeftOuter),
		secondJoin = Table.NestedJoin(firstJoin, {"id"}, rightMatches, {"key"}, "rightRows", JoinKind.LeftOuter),
		firstExpand = Table.ExpandTableColumn(secondJoin, "leftRows", {"value"}, {"leftValue"}),
		secondExpand = Table.ExpandTableColumn(firstExpand, "rightRows", {"value"}, {"rightValue"}),
		filtered = Table.SelectRows(secondExpand, each [leftValue] = "L1")
	in
		filtered`
	value := evalWithStandardLibrary(t, source)
	table, ok := value.Table()
	if !ok {
		t.Fatalf("filtered pipeline result kind=%v, want table", value.Kind())
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	defer iterator.Close()

	for attempt := 0; attempt < 2; attempt++ {
		limited := NewEvaluationContextWithLimits(nil, 100, 47)
		if _, hasRow, nextErr := iterator.Next(limited); hasRow || !errors.Is(nextErr, ErrEvaluationByteLimit) {
			t.Fatalf("budget attempt %d Next=(%t,%v), want byte-limit failure", attempt, hasRow, nextErr)
		}
		if consumed := limited.BytesConsumed(); consumed != 0 {
			t.Fatalf("budget attempt %d retained %d bytes, want 0", attempt, consumed)
		}
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	if _, hasRow, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); hasRow || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("canceled Next=(%t,%v), want context cancellation", hasRow, nextErr)
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 8192)
	for index, expected := range []string{"R1", "R2"} {
		row, hasRow, nextErr := iterator.Next(ctx)
		if nextErr != nil || !hasRow {
			t.Fatalf("recovered filtered row %d Next=(%t,%v), want row", index, hasRow, nextErr)
		}
		left, leftOK, leftErr := row.FieldWithContext("leftValue", ctx)
		if leftErr != nil || !leftOK {
			t.Fatalf("recovered row %d leftValue found=%t err=%v", index, leftOK, leftErr)
		}
		leftText, leftTextOK := left.Text()
		if !leftTextOK || leftText != "L1" {
			t.Fatalf("recovered row %d leftValue=%q valid=%t, want L1", index, leftText, leftTextOK)
		}
		right, rightOK, rightErr := row.FieldWithContext("rightValue", ctx)
		if rightErr != nil || !rightOK {
			t.Fatalf("recovered row %d rightValue found=%t err=%v", index, rightOK, rightErr)
		}
		rightText, rightTextOK := right.Text()
		if !rightTextOK || rightText != expected {
			t.Fatalf("recovered row %d rightValue=%q valid=%t, want %s", index, rightText, rightTextOK, expected)
		}
	}
	if _, hasRow, nextErr := iterator.Next(ctx); nextErr != nil || hasRow {
		t.Fatalf("filtered pipeline EOF=(%t,%v), want clean EOF", hasRow, nextErr)
	}
}

// P10-1890 composes a resumable SelectRows predicate with lazy Group. The
// predicate cancels its first evaluation; retry must reuse that completed
// decision rather than replaying or skipping the source row.
func TestMSourceSelectRowsGroupPipelineResumesCanceledPredicate(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "department", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "department", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "department", Value: TextValue("B")}),
	}
	source, err := NewTable([]TableColumn{{Name: "department"}}, rows)
	if err != nil {
		t.Fatal(err)
	}

	host, cancel := context.WithCancel(context.Background())
	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{
		Name:       "KeepDepartmentForGroup",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			predicateCalls++
			if predicateCalls == 1 {
				cancel()
			}
			_, found := args[0].Field("department")
			if !found {
				return Value{}, errors.New("source row is missing department")
			}
			return LogicalValue(true), nil
		},
		},
	)
	filtered, err := source.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := filtered.GroupLazy([]string{"department"}, nil, GroupKindGlobal)
	if err != nil {
		t.Fatal(err)
	}

	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, hasRow, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); hasRow ||
		!errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first grouped Next=(%t,%v), want cancellation during filter predicate", hasRow, nextErr)
	}
	if predicateCalls != 1 {
		t.Fatalf("predicate calls after canceled attempt=%d, want 1", predicateCalls)
	}

	var gotDepartments []string
	for {
		row, hasRow, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("grouped retry Next: %v", nextErr)
		}
		if !hasRow {
			break
		}
		department, found, fieldErr := row.FieldWithContext("department", NewEvaluationContext())
		if fieldErr != nil || !found {
			t.Fatalf("grouped row department found=%t err=%v", found, fieldErr)
		}
		name, valid := department.Text()
		if !valid {
			t.Fatalf("grouped department is not text: %v", department)
		}
		gotDepartments = append(gotDepartments, name)
	}
	if got, want := strings.Join(gotDepartments, ","), "A,B"; got != want {
		t.Fatalf("grouped departments=%q, want %q", got, want)
	}
	if predicateCalls != len(rows) {
		t.Fatalf("predicate calls after recovery=%d, want %d (no replay of completed decision)", predicateCalls, len(rows))
	}
}

// P10-1891 verifies cancellation in the downstream filter after a lazy Group
// has consumed an upstream SelectRows pipeline. Retrying must not replay the
// upstream predicate or the already-completed downstream decision.
func TestMSourceSelectRowsGroupSelectRowsPipelineCancellationRecovery(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "department", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "department", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "department", Value: TextValue("B")}),
	}
	source, err := NewTable([]TableColumn{{Name: "department"}}, rows)
	if err != nil {
		t.Fatal(err)
	}

	upstreamCalls := 0
	upstream, err := source.SelectRowsLazy(FunctionValue(&NativeFunction{
		Name: "KeepSourceRows",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			upstreamCalls++
			return LogicalValue(true), nil
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := upstream.GroupLazy([]string{"department"}, nil, GroupKindGlobal)
	if err != nil {
		t.Fatal(err)
	}

	host, cancel := context.WithCancel(context.Background())
	downstreamCalls := 0
	downstream, err := grouped.SelectRowsLazy(FunctionValue(&NativeFunction{
		Name: "CancelFirstGroupedDecision",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			downstreamCalls++
			if downstreamCalls == 1 {
				cancel()
			}
			if _, found := args[0].Field("department"); !found {
				return Value{}, errors.New("grouped row is missing department")
			}
			return LogicalValue(true), nil
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := downstream.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, hasRow, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); hasRow ||
		!errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first Next=(%t,%v), want cancellation in downstream filter", hasRow, nextErr)
	}
	if upstreamCalls != len(rows) || downstreamCalls != 1 {
		t.Fatalf("calls after cancellation upstream/downstream=%d/%d, want %d/1",
			upstreamCalls, downstreamCalls, len(rows))
	}

	var got []string
	for {
		row, hasRow, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("retry Next: %v", nextErr)
		}
		if !hasRow {
			break
		}
		department, found, fieldErr := row.FieldWithContext("department", NewEvaluationContext())
		if fieldErr != nil || !found {
			t.Fatalf("department found=%t err=%v", found, fieldErr)
		}
		name, valid := department.Text()
		if !valid {
			t.Fatalf("department is not text: %v", department)
		}
		got = append(got, name)
	}
	if strings.Join(got, ",") != "A,B" {
		t.Fatalf("grouped output=%v, want [A B]", got)
	}
	if upstreamCalls != len(rows) || downstreamCalls != 2 {
		t.Fatalf("calls after recovery upstream/downstream=%d/%d, want %d/2",
			upstreamCalls, downstreamCalls, len(rows))
	}
}
