package runtime

import ("testing"; "strings"; "reflect")

func TestProjectionPushesThroughRenameAndSkipsUnselectedLazyFields(t *testing.T) {
	calls := map[string]int{}
	row := lazyRecordValue([]LazyRecordField{
		{Name:"id", Thunk:NewThunk(func(*EvaluationContext)(Value,error){ calls["id"]++; return NumberFromInt64(7),nil })},
		{Name:"payload", Thunk:NewThunk(func(*EvaluationContext)(Value,error){ calls["payload"]++; return TextValue("kept"),nil })},
		{Name:"unused", Thunk:NewThunk(func(*EvaluationContext)(Value,error){ calls["unused"]++; return TextValue("not-read"),nil })},
	})
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name:"id"},{Name:"payload"},{Name:"unused"}},func()(TableRowIterator,error){
		opens++
		return &sliceTableIterator{rows:[]Value{row}},nil
	})
	if err != nil { t.Fatal(err) }
	renamed, err := source.RenameColumnsLazy([][2]string{{"payload","body"}})
	if err != nil { t.Fatal(err) }
	projected, err := renamed.SelectColumnsLazy([]string{"body","id"})
	if err != nil { t.Fatal(err) }
	if projected.projectionSource != source {
		t.Fatal("projection did not bypass the rename materialization stage")
	}
	if opens != 0 { t.Fatalf("source opened during planning: %d",opens) }
	it, err := projected.Iterate()
	if err != nil { t.Fatal(err) }
	defer it.Close()
	out, ok, err := it.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("Next = (ok=%v, err=%v)",ok,err) }
	fields, fieldsErr := out.FieldsWithContext(NewEvaluationContext())
	if fieldsErr != nil || len(fields)!=2 || fields[0].Name!="body" || fields[1].Name!="id" {
		t.Fatalf("projected fields = %#v (err=%v), want [body id]",fields,fieldsErr)
	}
	if calls["id"]!=1 || calls["payload"]!=1 || calls["unused"]!=0 {
		t.Fatalf("field evaluations = %#v, want id=1 payload=1 unused=0",calls)
	}
	if opens!=1 { t.Fatalf("source opened %d times, want 1",opens) }
}

func TestChainedRenamesCollapseBeforeProjection(t *testing.T) {
	calls := map[string]int{}
	row := lazyRecordValue([]LazyRecordField{
		{Name:"id", Thunk:NewThunk(func(*EvaluationContext)(Value,error){ calls["id"]++; return NumberFromInt64(9),nil })},
		{Name:"payload", Thunk:NewThunk(func(*EvaluationContext)(Value,error){ calls["payload"]++; return TextValue("value"),nil })},
		{Name:"unused", Thunk:NewThunk(func(*EvaluationContext)(Value,error){ calls["unused"]++; return TextValue("skip"),nil })},
	})
	source, err := NewLazyTable([]TableColumn{{Name:"id"},{Name:"payload"},{Name:"unused"}},func()(TableRowIterator,error){
		return &sliceTableIterator{rows:[]Value{row}},nil
	})
	if err != nil { t.Fatal(err) }
	first, err := source.RenameColumnsLazy([][2]string{{"payload","body"}})
	if err != nil { t.Fatal(err) }
	second, err := first.RenameColumnsLazy([][2]string{{"body","content"}})
	if err != nil { t.Fatal(err) }
	cloned := second.clone()
	projected, err := cloned.SelectColumnsLazy([]string{"content","id"})
	if err != nil { t.Fatal(err) }
	if projected.projectionSource != source {
		t.Fatal("projection did not collapse both rename stages to the original source")
	}
	it, err := projected.Iterate()
	if err != nil { t.Fatal(err) }
	defer it.Close()
	out, ok, err := it.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("Next = (ok=%v, err=%v)",ok,err) }
	fields, fieldsErr := out.FieldsWithContext(NewEvaluationContext())
	if fieldsErr != nil || len(fields)!=2 || fields[0].Name!="content" || fields[1].Name!="id" {
		t.Fatalf("projected fields = %#v (err=%v), want [content id]",fields,fieldsErr)
	}
	if calls["id"]!=1 || calls["payload"]!=1 || calls["unused"]!=0 {
		t.Fatalf("field evaluations = %#v, want id=1 payload=1 unused=0",calls)
	}
}

func TestProjectionRenameProjectionCollapsesToOriginalSource(t *testing.T) {
	calls := map[string]int{}
	row := lazyRecordValue([]LazyRecordField{
		{Name:"id", Thunk:NewThunk(func(*EvaluationContext)(Value,error){ calls["id"]++; return NumberFromInt64(3),nil })},
		{Name:"payload", Thunk:NewThunk(func(*EvaluationContext)(Value,error){ calls["payload"]++; return TextValue("selected"),nil })},
		{Name:"unused", Thunk:NewThunk(func(*EvaluationContext)(Value,error){ calls["unused"]++; return TextValue("not-selected"),nil })},
	})
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name:"id"},{Name:"payload"},{Name:"unused"}},func()(TableRowIterator,error){
		opens++
		return &sliceTableIterator{rows:[]Value{row}},nil
	})
	if err != nil { t.Fatal(err) }
	firstProjection, err := source.SelectColumnsLazy([]string{"payload","id"})
	if err != nil { t.Fatal(err) }
	renamed, err := firstProjection.RenameColumnsLazy([][2]string{{"payload","body"}})
	if err != nil { t.Fatal(err) }
	finalProjection, err := renamed.SelectColumnsLazy([]string{"body"})
	if err != nil { t.Fatal(err) }
	if finalProjection.projectionSource != source {
		t.Fatal("Projection → Rename → Projection did not collapse to original source")
	}
	if opens != 0 { t.Fatalf("source opened during planning: %d",opens) }
	it, err := finalProjection.Iterate()
	if err != nil { t.Fatal(err) }
	defer it.Close()
	out, ok, err := it.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("Next = (ok=%v, err=%v)",ok,err) }
	fields, fieldsErr := out.FieldsWithContext(NewEvaluationContext())
	if fieldsErr != nil || len(fields)!=1 || fields[0].Name!="body" {
		t.Fatalf("projected fields = %#v (err=%v), want [body]",fields,fieldsErr)
	}
	if calls["payload"]!=1 || calls["id"]!=0 || calls["unused"]!=0 {
		t.Fatalf("field evaluations = %#v, want payload=1 id=0 unused=0",calls)
	}
	if opens!=1 { t.Fatalf("source opened %d times, want 1",opens) }
}

func TestLongMixedProjectionRenameChainResolvesOriginalField(t *testing.T) {
	calls := map[string]int{}
	row := lazyRecordValue([]LazyRecordField{
		{Name:"id", Thunk:NewThunk(func(*EvaluationContext)(Value,error){ calls["id"]++; return NumberFromInt64(11),nil })},
		{Name:"payload", Thunk:NewThunk(func(*EvaluationContext)(Value,error){ calls["payload"]++; return TextValue("deep"),nil })},
		{Name:"unused", Thunk:NewThunk(func(*EvaluationContext)(Value,error){ calls["unused"]++; return TextValue("skip"),nil })},
	})
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name:"id"},{Name:"payload"},{Name:"unused"}},func()(TableRowIterator,error){
		opens++
		return &sliceTableIterator{rows:[]Value{row}},nil
	})
	if err != nil { t.Fatal(err) }
	p1, err := source.SelectColumnsLazy([]string{"payload","id"})
	if err != nil { t.Fatal(err) }
	r1, err := p1.RenameColumnsLazy([][2]string{{"payload","body"}})
	if err != nil { t.Fatal(err) }
	p2, err := r1.SelectColumnsLazy([]string{"body","id"})
	if err != nil { t.Fatal(err) }
	r2, err := p2.RenameColumnsLazy([][2]string{{"body","content"}})
	if err != nil { t.Fatal(err) }
	p3, err := r2.SelectColumnsLazy([]string{"content"})
	if err != nil { t.Fatal(err) }
	if p3.projectionSource != source {
		t.Fatal("mixed Project/Rename chain did not resolve to original source")
	}
	if opens != 0 { t.Fatalf("source opened during planning: %d",opens) }
	it, err := p3.Iterate()
	if err != nil { t.Fatal(err) }
	defer it.Close()
	out, ok, err := it.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("Next = (ok=%v, err=%v)",ok,err) }
	fields, fieldsErr := out.FieldsWithContext(NewEvaluationContext())
	if fieldsErr != nil || len(fields)!=1 || fields[0].Name!="content" {
		t.Fatalf("projected fields = %#v (err=%v), want [content]",fields,fieldsErr)
	}
	if calls["payload"]!=1 || calls["id"]!=0 || calls["unused"]!=0 {
		t.Fatalf("field evaluations = %#v, want payload=1 id=0 unused=0",calls)
	}
	if opens!=1 { t.Fatalf("source opened %d times, want 1",opens) }
}

func TestProjectionLineageStopsAtFilterBarrier(t *testing.T) {
	row, err := RecordValue(RecordField{Name:"id",Value:NumberFromInt64(1)},RecordField{Name:"payload",Value:TextValue("x")})
	if err != nil { t.Fatal(err) }
	source, err := NewLazyTable([]TableColumn{{Name:"id"},{Name:"payload"}},func()(TableRowIterator,error){
		return &sliceTableIterator{rows:[]Value{row}},nil
	})
	if err != nil { t.Fatal(err) }
	predicate := FunctionValue(&NativeFunction{
		Name: "AlwaysKeep", Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) { return LogicalValue(true), nil },
	})
	filtered, err := source.SelectRowsLazy(predicate)
	if err != nil { t.Fatal(err) }
	projected, err := filtered.SelectColumnsLazy([]string{"payload"})
	if err != nil { t.Fatal(err) }
	if projected.projectionSource != filtered {
		t.Fatal("projection crossed Filter barrier and could change predicate-visible fields")
	}
}

func TestProjectionPlanExposesStructuredColumnLineage(t *testing.T) {
	row, err := RecordValue(
		RecordField{Name:"id", Value:NumberFromInt64(1)},
		RecordField{Name:"payload", Value:TextValue("value")},
	)
	if err != nil { t.Fatal(err) }
	source, err := NewLazyTable([]TableColumn{{Name:"id"},{Name:"payload"}}, func()(TableRowIterator,error) {
		return &sliceTableIterator{rows:[]Value{row}}, nil
	})
	if err != nil { t.Fatal(err) }
	renamed, err := source.RenameColumnsLazy([][2]string{{"payload","body"}})
	if err != nil { t.Fatal(err) }
	projected, err := renamed.SelectColumnsLazy([]string{"body"})
	if err != nil { t.Fatal(err) }
	plan := projected.Plan()
	if len(plan.ColumnLineage) != 1 {
		t.Fatalf("plan lineage count=%d, want 1: %#v",len(plan.ColumnLineage),plan)
	}
	got := plan.ColumnLineage[0]
	if got.OutputName!="body" || got.SourceName!="payload" || got.SourceOperation!="LazySource" {
		t.Fatalf("column lineage=%#v, want body <- payload from LazySource",got)
	}
	explain := projected.Explain()
	if !strings.Contains(explain,"body<-payload") {
		t.Fatalf("Explain() does not expose column lineage: %s",explain)
	}
	cloned := projected.clone()
	clonedPlan := cloned.Plan()
	if len(clonedPlan.ColumnLineage)!=1 || !reflect.DeepEqual(clonedPlan.ColumnLineage[0], got) {
		t.Fatalf("clone lost column lineage: %#v",clonedPlan.ColumnLineage)
	}
}

func TestRenamePlanExposesIdentityAndRenamedColumnLineage(t *testing.T) {
	row, err := RecordValue(
		RecordField{Name:"id", Value:NumberFromInt64(1)},
		RecordField{Name:"payload", Value:TextValue("value")},
	)
	if err != nil { t.Fatal(err) }
	source, err := NewLazyTable([]TableColumn{{Name:"id"},{Name:"payload"}}, func()(TableRowIterator,error) {
		return &sliceTableIterator{rows:[]Value{row}}, nil
	})
	if err != nil { t.Fatal(err) }
	renamed, err := source.RenameColumnsLazy([][2]string{{"payload","body"}})
	if err != nil { t.Fatal(err) }
	lineage := renamed.Plan().ColumnLineage
	if len(lineage)!=2 {
		t.Fatalf("rename lineage count=%d, want 2: %#v",len(lineage),lineage)
	}
	if !reflect.DeepEqual(lineage[0], ColumnLineage{OutputName:"id",SourceName:"id",SourceOperation:"LazySource"}) ||
		!reflect.DeepEqual(lineage[1], ColumnLineage{OutputName:"body",SourceName:"payload",SourceOperation:"LazySource"}) {
		t.Fatalf("rename lineage=%#v",lineage)
	}
}
