package runtime

import "testing"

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
	fields, ok := out.Fields()
	if !ok || len(fields)!=2 || fields[0].Name!="body" || fields[1].Name!="id" {
		t.Fatalf("projected fields = %#v, want [body id]",fields)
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
	fields, ok := out.Fields()
	if !ok || len(fields)!=2 || fields[0].Name!="content" || fields[1].Name!="id" {
		t.Fatalf("projected fields = %#v, want [content id]",fields)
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
	fields, ok := out.Fields()
	if !ok || len(fields)!=1 || fields[0].Name!="body" {
		t.Fatalf("projected fields = %#v, want [body]",fields)
	}
	if calls["payload"]!=1 || calls["id"]!=0 || calls["unused"]!=0 {
		t.Fatalf("field evaluations = %#v, want payload=1 id=0 unused=0",calls)
	}
	if opens!=1 { t.Fatalf("source opened %d times, want 1",opens) }
}
