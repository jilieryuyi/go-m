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
		name      string
		build     func(*Table) (*Table, error)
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
			if err != nil {
				return nil, err
			}
			table, ok := result.Table()
			if !ok {
				t.Fatalf("duplicate result kind = %v, want table", result.Kind())
			}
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
					if valueCalls == 1 {
						return Value{}, context.Canceled
					}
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
			if err != nil {
				t.Fatal(err)
			}
			result, err := test.build(source)
			if err != nil {
				t.Fatal(err)
			}
			iterator, err := result.Iterate()
			if err != nil {
				t.Fatal(err)
			}
			defer iterator.Close()

			var got Value
			lazyProjection := test.name == "remove" || test.name == "rename"
			if lazyProjection {
				// Remove/Rename preserve selected lazy field thunks. Next returns
				// the projected row without forcing any field; the retry boundary
				// is the selected field read, not iterator advancement.
				var ok bool
				got, ok, err = iterator.Next(NewEvaluationContext())
				if err != nil || !ok {
					t.Fatalf("first Next = (ok=%v, err=%v), want lazy projected row", ok, err)
				}
				if idCalls != 0 || valueCalls != 0 || extraCalls != 0 {
					t.Fatalf("lazy projection forced fields during Next: id=%d value=%d extra=%d", idCalls, valueCalls, extraCalls)
				}
				valueName := "value"
				if test.name == "rename" {
					valueName = "renamed"
				}
				_, found, fieldErr := got.FieldWithContext(valueName, NewEvaluationContext())
				if !found || !errors.Is(fieldErr, context.Canceled) {
					t.Fatalf("first projected value read = (found=%v, err=%v), want transient cancellation", found, fieldErr)
				}
				if valueCalls != 1 {
					t.Fatalf("value evaluations after transient field read = %d, want 1", valueCalls)
				}
			} else {
				// DuplicateColumn materializes the source record before publishing
				// the duplicated row, so its interrupted read is reported by Next.
				if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || !errors.Is(nextErr, context.Canceled) {
					t.Fatalf("first Next = (ok=%v, err=%v), want transient cancellation", ok, nextErr)
				}
				if idCalls != 1 || valueCalls != 1 || extraCalls != 0 {
					t.Fatalf("field calls after failure: id=%d value=%d extra=%d, want 1, 1, 0", idCalls, valueCalls, extraCalls)
				}
				var ok bool
				got, ok, err = iterator.Next(NewEvaluationContext())
				if err != nil || !ok {
					t.Fatalf("retry Next = (ok=%v, err=%v), want recovered row", ok, err)
				}
			}

			if sourceOpens != 1 {
				t.Fatalf("source opens during retry = %d, want 1", sourceOpens)
			}
			gotNames := make([]string, 0, len(test.wantNames))
			if got.lazyFields != nil {
				for _, field := range got.lazyFields {
					gotNames = append(gotNames, field.Name)
				}
			} else {
				fields, fieldsOK := got.Fields()
				if !fieldsOK {
					t.Fatalf("retry row kind = %v, want record", got.Kind())
				}
				for _, field := range fields {
					gotNames = append(gotNames, field.Name)
				}
			}
			if len(gotNames) != len(test.wantNames) {
				t.Fatalf("retry field names = %v, want %v", gotNames, test.wantNames)
			}
			for i, name := range test.wantNames {
				if gotNames[i] != name {
					t.Fatalf("field %d = %q, want %q", i, gotNames[i], name)
				}
			}

			valueName := "value"
			if test.name == "rename" {
				valueName = "renamed"
			}
			value, found, err := got.FieldWithContext(valueName, NewEvaluationContext())
			if err != nil || !found || value.String() != "\"recovered\"" {
				t.Fatalf("%s value = (%v, found=%v, err=%v), want recovered", valueName, value, found, err)
			}
			if test.name == "duplicate" {
				copyValue, found, err := got.FieldWithContext("copy", NewEvaluationContext())
				if err != nil || !found || copyValue.String() != "\"recovered\"" {
					t.Fatalf("duplicated value = (%v, found=%v, err=%v), want recovered", copyValue, found, err)
				}
			}
			if lazyProjection {
				id, found, fieldErr := got.FieldWithContext("id", NewEvaluationContext())
				if fieldErr != nil || !found || id.String() != "36" {
					t.Fatalf("projected id = (%v, found=%v, err=%v), want 36", id, found, fieldErr)
				}
				if test.name == "rename" {
					extra, found, fieldErr := got.FieldWithContext("extra", NewEvaluationContext())
					if fieldErr != nil || !found || extra.String() != "true" {
						t.Fatalf("projected extra = (%v, found=%v, err=%v), want true", extra, found, fieldErr)
					}
				}
			}
			if idCalls != 1 || valueCalls != 2 {
				t.Fatalf("field calls after retry: id=%d value=%d, want 1 and 2", idCalls, valueCalls)
			}
			wantExtraCalls := 1
			if test.name == "remove" {
				wantExtraCalls = 0
			}
			if extraCalls != wantExtraCalls {
				t.Fatalf("extra field calls = %d, want %d", extraCalls, wantExtraCalls)
			}
			if sourceOpens != 1 {
				t.Fatalf("source reopened during retry: %d", sourceOpens)
			}
			if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
				t.Fatalf("EOF = (ok=%v, err=%v), want clean exhaustion", ok, err)
			}
		})
	}
}
