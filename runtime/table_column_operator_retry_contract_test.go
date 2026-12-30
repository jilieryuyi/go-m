package runtime

import (
	"context"
	"errors"
	"testing"
)

// P8-36: lazy column operators retain an input row when a later field fails
// transiently. Successful earlier fields remain memoized across the retry.
func TestLazyColumnOperatorsResumeAfterTransientFieldFailure(t *testing.T) {
	tests := []struct {
		name string
		build func(*Table) (*Table, error)
		wantNames []string
	}{
		{name: "remove", build: func(source *Table) (*Table, error) {
			return source.RemoveColumnsLazy([]string{"extra"})
		}, wantNames: []string{"id", "value"}},
		{name: "rename", build: func(source *Table) (*Table, error) {
			return source.RenameColumnsLazy([][2]string{{"value", "renamed"}})
		}, wantNames: []string{"id", "renamed", "extra"}},
		{name: "duplicate", build: func(source *Table) (*Table, error) {
			result, err := tableDuplicateColumn(
				[]Value{TableValue(source), TextValue("value"), TextValue("copy")},
				NewEvaluationContext(),
			)
			if err != nil { return nil, err }
			table, ok := result.Table()
			if !ok { t.Fatalf("duplicate result kind = %v, want table", result.Kind()) }
			return table, nil
		}, wantNames: []string{"id", "value", "extra", "copy"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			idCalls, valueCalls, extraCalls := 0, 0, 0
			row := lazyRecordValue([]LazyRecordField{
				{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
					idCalls++
					return NumberFromInt64(36), nil
				})},
				{Name: "value", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
					valueCalls++
					if valueCalls == 1 { return Value{}, context.Canceled }
					return TextValue("recovered"), nil
				})},
				{Name: "extra", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
					extraCalls++
					return LogicalValue(true), nil
				})},
			})

			sourceOpens := 0
			source, err := NewLazyTable(
				[]TableColumn{{Name: "id"}, {Name: "value"}, {Name: "extra"}},
				func() (TableRowIterator, error) {
					sourceOpens++
					return &sliceTableIterator{rows: []Value{row}}, nil
				},
			)
			if err != nil { t.Fatal(err) }
			result, err := test.build(source)
			if err != nil { t.Fatal(err) }
			iterator, err := result.Iterate()
			if err != nil { t.Fatal(err) }
			defer iterator.Close()

			if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("first Next = (ok=%v, err=%v), want transient cancellation", ok, err)
			}
			if sourceOpens != 1 { t.Fatalf("source opens after failure = %d, want 1", sourceOpens) }
			if idCalls != 1 || valueCalls != 1 {
				t.Fatalf("field calls after failure: id=%d value=%d, want 1 and 1", idCalls, valueCalls)
			}

			got, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok { t.Fatalf("retry Next = (ok=%v, err=%v), want recovered row", ok, err) }
			fields, ok := got.Fields()
			if !ok || len(fields) != len(test.wantNames) { t.Fatalf("retry fields = %#v, want %v", fields, test.wantNames) }
			for i, name := range test.wantNames {
				if fields[i].Name != name { t.Fatalf("field %d = %q, want %q", i, fields[i].Name, name) }
			}
			valueName := "value"
			if test.name == "rename" { valueName = "renamed" }
			value, found := got.Field(valueName)
			if !found || value.String() != "\"recovered\"" {
				t.Fatalf("%s value = %v, found=%v", valueName, value, found)
			}
			if test.name == "duplicate" {
				copyValue, found := got.Field("copy")
				if !found || copyValue.String() != "\"recovered\"" { t.Fatalf("duplicated value = %v, found=%v", copyValue, found) }
			}
			if idCalls != 1 || valueCalls != 2 { t.Fatalf("field calls after retry: id=%d value=%d, want 1 and 2", idCalls, valueCalls) }
			if sourceOpens != 1 { t.Fatalf("source reopened during retry: %d", sourceOpens) }
			if test.name != "remove" && extraCalls != 1 { t.Fatalf("extra field calls = %d, want 1", extraCalls) }
			if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
				t.Fatalf("EOF = (ok=%v, err=%v), want clean exhaustion", ok, err)
			}
		})
	}
}
