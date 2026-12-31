package runtime

import (
	"errors"
	"testing"
)

func TestRenameColumnsMaterializesLazyEagerTableRowsAndRetries(t *testing.T) {
	payloadCalls := 0
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(1), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			if payloadCalls == 1 {
				return Value{}, ErrEvaluationByteLimit
			}
			return TextValue("ready"), nil
		})},
	})
	source := &Table{
		columns: []TableColumn{{Name: "id"}, {Name: "payload"}},
		rows:    []Value{row},
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	renames := [][2]string{{"id", "key"}}
	if _, err := source.RenameColumnsWithContext(ctx, renames); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first RenameColumns error = %v; want transient lazy-field error", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after failed RenameColumns = %d; want invocation-local reservations released", got)
	}

	result, err := source.RenameColumnsWithContext(ctx, renames)
	if err != nil {
		t.Fatalf("same-context RenameColumns retry: %v", err)
	}
	key, found, err := result.rows[0].FieldWithContext("key", ctx)
	if err != nil || !found || key.String() != "1" {
		t.Fatalf("renamed key = (%v, %v, %v); want 1", key, found, err)
	}
	payload, found, err := result.rows[0].FieldWithContext("payload", ctx)
	if err != nil || !found || payload.String() != "\"ready\"" {
		t.Fatalf("renamed payload = (%v, %v, %v); want ready", payload, found, err)
	}
	if payloadCalls != 2 {
		t.Fatalf("payload thunk calls = %d; want 2", payloadCalls)
	}
}

func TestRemoveColumnsDoesNotForceRemovedLazyFields(t *testing.T) {
	removedCalls := 0
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(2), nil
		})},
		{Name: "discard", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			removedCalls++
			return Value{}, errors.New("removed field must remain unevaluated")
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return TextValue("kept"), nil
		})},
	})
	source := &Table{
		columns: []TableColumn{{Name: "id"}, {Name: "discard"}, {Name: "payload"}},
		rows:    []Value{row},
	}
	ctx := NewEvaluationContext()
	result, err := source.RemoveColumnsWithContext(ctx, []string{"discard"})
	if err != nil {
		t.Fatalf("RemoveColumns: %v", err)
	}
	if removedCalls != 0 {
		t.Fatalf("removed field thunk calls = %d; want 0", removedCalls)
	}
	if _, found, fieldErr := result.rows[0].FieldWithContext("discard", ctx); fieldErr != nil || found {
		t.Fatalf("removed field lookup = (found=%v, err=%v); want absent", found, fieldErr)
	}
	id, found, err := result.rows[0].FieldWithContext("id", ctx)
	if err != nil || !found || id.String() != "2" {
		t.Fatalf("retained id = (%v, %v, %v); want 2", id, found, err)
	}
	payload, found, err := result.rows[0].FieldWithContext("payload", ctx)
	if err != nil || !found || payload.String() != "\"kept\"" {
		t.Fatalf("retained payload = (%v, %v, %v); want kept", payload, found, err)
	}
}
