package runtime

import "testing"

func TestStandardLibraryRegistersSingleListRangeImplementation(t *testing.T) {
	modules, err := NewStandardLibrary()
	if err != nil {
		t.Fatalf("NewStandardLibrary: %v", err)
	}

	listModule := modules["List"]
	if listModule.Kind() != KindRecord {
		t.Fatalf("List module kind = %v, want record", listModule.Kind())
	}
	rangeValue, found, err := listModule.FieldWithContext("Range", NewEvaluationContext())
	if err != nil {
		t.Fatalf("lookup List.Range: %v", err)
	}
	if !found {
		t.Fatal("List.Range is not registered")
	}
	function, ok := rangeValue.Function()
	if !ok {
		t.Fatalf("List.Range kind = %v, want function", rangeValue.Kind())
	}

	ctx := NewEvaluationContext()
	result := function.Call([]Value{
		ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
		NumberFromInt64(-2),
	})
	if callErr, isErr := result.Error(); isErr {
		t.Fatalf("invoke List.Range with negative offset: %s", callErr.Message)
	}
	items, err := result.ListWithContext(ctx)
	if err != nil {
		t.Fatalf("materialize List.Range result: %v", err)
	}
	if len(items) != 2 || items[0].String() != "2" || items[1].String() != "3" {
		t.Fatalf("List.Range(-2) = %v, want [2, 3]", items)
	}
}
