package runtime

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestTypeForValueRecordInferenceChargesScratchBeforeAllocation(t *testing.T) {
	value, err := RecordValue(
		RecordField{Name: "id", Value: NumberFromInt64(1)},
		RecordField{Name: "name", Value: TextValue("Ada")},
	)
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithLimits(nil, 10, 95)
	_, err = inferRuntimeValueType(value, ctx, 0)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("record inference error = %v, want byte-limit failure", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("rejected record inference scratch consumed %d bytes, want 0", got)
	}
}

func TestTypeForValueTableInferenceChargesScratchBeforeAllocation(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, nil)
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithLimits(nil, 10, 47)
	_, err = inferRuntimeValueType(TableValue(table), ctx, 0)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("table inference error = %v, want byte-limit failure", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("rejected table inference scratch consumed %d bytes, want 0", got)
	}
}

func TestValueTypeInferenceScratchBytesOverflowAndBoundary(t *testing.T) {
	if got, err := valueTypeInferenceScratchBytes(2); err != nil || got != 96 {
		t.Fatalf("scratch bytes = (%d, %v), want (96, nil)", got, err)
	}
	if _, err := valueTypeInferenceScratchBytes(-1); err == nil {
		t.Fatal("negative field count was accepted")
	}
	maxInt := int(^uint(0) >> 1)
	if int64(maxInt) > (int64(1<<63-1))/48 {
		if _, err := valueTypeInferenceScratchBytes(maxInt); err == nil {
			t.Fatal("overflowing field count was accepted")
		}
	}
}


func TestTypeForValueGeneratedListStreamsOnceAndRetriesRowBudget(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index >= 3 { return Value{}, false, nil }
		return NumberFromInt64(index + 1), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	// The byte budget must leave room for the generator cache and its growth
	// reallocation so the row limit is what rejects the third item.
	limited := NewEvaluationContextWithLimits(nil, 2, 4096)
	if _, err := inferRuntimeValueType(list, limited, 0); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("limited inference error = %v, want row-limit failure", err)
	}
	if got := limited.RowsConsumed(); got != 2 {
		t.Fatalf("limited rows consumed = %d, want 2", got)
	}
	if calls != 3 {
		t.Fatalf("generator calls after budget rejection = %d, want 3 (third item cached)", calls)
	}
	retry := NewEvaluationContextWithLimits(nil, 3, 4096)
	inferred, err := inferRuntimeValueType(list, retry, 0)
	if err != nil { t.Fatalf("retry inference: %v", err) }
	if inferred.Kind != semantic.TypeList || inferred.Item == nil || inferred.Item.Kind != semantic.TypePrimitive || inferred.Item.Name != "number" {
		t.Fatalf("inferred type = %v, want list of number", inferred)
	}
	if got := retry.RowsConsumed(); got != 3 {
		t.Fatalf("retry rows consumed = %d, want 3", got)
	}
	if calls != 4 {
		t.Fatalf("generator calls after retry = %d, want 4 (three cached items and one EOF probe)", calls)
	}
}

func TestTypeForValueListInferenceResumesAfterTransientGeneratorError(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index == 1 && calls == 2 { return Value{}, false, context.Canceled }
		if index >= 2 { return Value{}, false, nil }
		return NumberFromInt64(index + 10), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	if _, err := inferRuntimeValueType(list, NewEvaluationContext(), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("first inference error = %v, want context cancellation", err)
	}
	ctx := NewEvaluationContext()
	inferred, err := inferRuntimeValueType(list, ctx, 0)
	if err != nil { t.Fatalf("retry inference: %v", err) }
	if inferred.Kind != semantic.TypeList || inferred.Item == nil || inferred.Item.Name != "number" {
		t.Fatalf("inferred type = %v, want list of number", inferred)
	}
	if calls != 4 {
		t.Fatalf("generator calls after retry = %d, want 4 (successful prefix, transient retry, EOF)", calls)
	}
}


func TestTypeDescriptorFieldsChargesScratchBeforeAllocatingIndexes(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	value, err := RecordValue(RecordField{Name: "amount", Value: TypeValue(number)})
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithLimits(nil, 10, 63)
	_, err = typeDescriptorFields(value, ctx, "Type.ForRecord")
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("descriptor error = %v, want byte-limit failure", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("rejected descriptor scratch consumed %d bytes, want 0", got)
	}
}

func TestTypeDescriptorFieldsChargesNestedDescriptorIndexes(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	descriptor, err := RecordValue(
		RecordField{Name: "Type", Value: TypeValue(number)},
		RecordField{Name: "Optional", Value: LogicalValue(true)},
	)
	if err != nil { t.Fatal(err) }
	value, err := RecordValue(RecordField{Name: "amount", Value: descriptor})
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithLimits(nil, 10, 127)
	_, err = typeDescriptorFields(value, ctx, "Type.ForRecord")
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("nested descriptor error = %v, want byte-limit failure", err)
	}
	if got := ctx.BytesConsumed(); got != 64 {
		t.Fatalf("bytes consumed = %d, want outer reservation 64", got)
	}
}

func TestTypeDescriptorScratchBytesOverflowAndBoundary(t *testing.T) {
	if got, err := typeDescriptorScratchBytes(3, 32); err != nil || got != 96 {
		t.Fatalf("scratch bytes = (%d, %v), want (96, nil)", got, err)
	}
	if _, err := typeDescriptorScratchBytes(-1, 32); err == nil {
		t.Fatal("negative field count was accepted")
	}
	if _, err := typeDescriptorScratchBytes(1, -1); err == nil {
		t.Fatal("negative field size was accepted")
	}
	maxInt := int(^uint(0) >> 1)
	if int64(maxInt) > (int64(1<<63-1))/32 {
		if _, err := typeDescriptorScratchBytes(maxInt, 32); err == nil {
			t.Fatal("overflowing field count was accepted")
		}
	}
}


func TestTypeForFunctionChargesParameterOutputBeforeBuildingSignature(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	parameters, err := RecordValue(RecordField{Name: "amount", Value: TypeValue(number)})
	if err != nil { t.Fatal(err) }
	var function *NativeFunction
	for _, candidate := range typeConstructionStandardLibraryFunctions() {
		if candidate.Name == "Type.ForFunction" { function = candidate; break }
	}
	if function == nil { t.Fatal("Type.ForFunction was not registered") }

	ctx := NewEvaluationContextWithLimits(nil, 10, 95)
	_, err = function.Invoke([]Value{parameters, TypeValue(number)}, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Type.ForFunction error = %v, want byte-limit failure", err)
	}
	if got := ctx.BytesConsumed(); got != 64 {
		t.Fatalf("bytes consumed = %d, want 64 (outer descriptor only)", got)
	}
}

func TestTypeForFunctionBuildsSignatureWithinParameterBudget(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	parameters, err := RecordValue(RecordField{Name: "amount", Value: TypeValue(number)})
	if err != nil { t.Fatal(err) }
	var function *NativeFunction
	for _, candidate := range typeConstructionStandardLibraryFunctions() {
		if candidate.Name == "Type.ForFunction" { function = candidate; break }
	}
	if function == nil { t.Fatal("Type.ForFunction was not registered") }
	ctx := NewEvaluationContextWithLimits(nil, 10, 96)
	value, err := function.Invoke([]Value{parameters, TypeValue(number)}, ctx)
	if err != nil { t.Fatalf("Type.ForFunction: %v", err) }
	inferred, ok := value.TypeInfo()
	if !ok || inferred.Kind != semantic.TypeFunction || len(inferred.Parameters) != 1 {
		t.Fatalf("function type = %#v, want one-parameter function", inferred)
	}
	if inferred.Parameters[0].Name != "amount" || inferred.Parameters[0].Type.String() != "number" {
		t.Fatalf("parameter = %#v, want amount: number", inferred.Parameters[0])
	}
	if got := ctx.BytesConsumed(); got != 96 {
		t.Fatalf("bytes consumed = %d, want 96", got)
	}
}


func TestInferredTypeMergeScratchBudgetRejectsBeforeMerge(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	left := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "a", Type: number}}}
	right := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "b", Type: number}}}
	ctx := NewEvaluationContextWithLimits(nil, 10, 1)
	_, err := mergeInferredTypesWithContext(left, right, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("merge error = %v, want byte-limit failure", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("rejected merge consumed %d bytes, want 0", got)
	}
}

func TestInferredTypeMergeScratchBudgetAccountsNestedGraph(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	leftItem := semantic.Type{Kind: semantic.TypeList, Item: &number}
	rightItem := semantic.Type{Kind: semantic.TypeList, Item: &textType}
	left := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "items", Type: leftItem}}}
	right := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "items", Type: rightItem}}}
	bytes, work, err := inferredTypeMergeResources(left, right, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if bytes <= 2*96 {
		t.Fatalf("nested merge scratch = %d, want graph nodes and field slots accounted", bytes)
	}
	estimatorBytes := NewEvaluationContext()
	_, _, err = inferredTypeMergeResources(left, right, estimatorBytes)
	if err != nil { t.Fatal(err) }
	reservedBytes := estimatorBytes.BytesConsumed() + bytes
	reservedWork := estimatorBytes.WorkConsumed() + work
	ctx := NewEvaluationContextWithExecutionLimitsAndWork(nil, 10, reservedBytes, 32, reservedWork)
	merged, err := mergeInferredTypesWithContext(left, right, ctx)
	if err != nil { t.Fatalf("merge within exact budget: %v", err) }
	if merged.Kind != semantic.TypeRecord || len(merged.Fields) != 1 || merged.Fields[0].Type.Kind != semantic.TypeList {
		t.Fatalf("merged type = %s, want record with list field", merged.String())
	}
	if got := ctx.BytesConsumed(); got != reservedBytes {
		t.Fatalf("bytes consumed = %d, want %d", got, reservedBytes)
	}
	if got := ctx.WorkConsumed(); got != reservedWork {
		t.Fatalf("work consumed = %d, want %d", got, reservedWork)
	}
}

func TestInferredTypeMergeWorkBudgetRejectsAtomically(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	left := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "a", Type: number}}}
	right := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "b", Type: number}}}
	ctx := NewEvaluationContextWithExecutionLimitsAndWork(nil, 10, 1<<20, 32, 4)
	_, err := mergeInferredTypesWithContext(left, right, ctx)
	if !errors.Is(err, ErrEvaluationWorkLimit) {
		t.Fatalf("merge error = %v, want work-limit failure", err)
	}
	if got := ctx.BytesConsumed(); got != 256 {
		t.Fatalf("estimator bytes consumed = %d, want 256; merge reservation must be atomic", got)
	}
	if got := ctx.WorkConsumed(); got != 4 {
		t.Fatalf("estimator work consumed = %d, want 4; merge reservation must be atomic", got)
	}
}

func TestInferredTypeMergeWideRecordWorkEstimateScalesWithSort(t *testing.T) {
	fields := make([]semantic.TypeField, 256)
	for i := range fields {
		fields[i] = semantic.TypeField{Name: fmt.Sprintf("field_%03d", i), Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}}
	}
	left := semantic.Type{Kind: semantic.TypeRecord, Fields: fields}
	right := semantic.Type{Kind: semantic.TypeRecord, Fields: fields}
	_, work, err := inferredTypeMergeResources(left, right, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if work <= int64(len(fields))*2 {
		t.Fatalf("wide-record work = %d, want logarithmic sort work above linear slots", work)
	}
}

func TestInferredTypeMergeScratchBytesHandlesCycles(t *testing.T) {
	cyclic := semantic.Type{Kind: semantic.TypeList}
	cyclic.Item = &cyclic
	bytes, _, err := inferredTypeMergeResources(cyclic, semantic.AnyType(), NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if bytes <= 0 {
		t.Fatalf("cyclic graph scratch = %d, want positive bounded estimate", bytes)
	}
}


func TestInferredTypeMergeEstimatorStopsAtScratchBudget(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	left := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "value", Type: number}}}
	ctx := NewEvaluationContextWithLimits(nil, 10, 200)
	_, _, err := inferredTypeMergeResources(left, semantic.AnyType(), ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("estimator error = %v, want byte-limit failure", err)
	}
	if got := ctx.BytesConsumed(); got != 192 {
		t.Fatalf("estimator charged %d bytes, want initial 192-byte scratch only", got)
	}
}

func TestInferredTypeMergeEstimatorStopsAtWorkBudget(t *testing.T) {
	ctx := NewEvaluationContextWithExecutionLimitsAndWork(nil, 10, 1<<20, 32, 1)
	_, _, err := inferredTypeMergeResources(semantic.AnyType(), semantic.AnyType(), ctx)
	if !errors.Is(err, ErrEvaluationWorkLimit) {
		t.Fatalf("estimator error = %v, want work-limit failure", err)
	}
	if got := ctx.WorkConsumed(); got != 1 {
		t.Fatalf("estimator charged %d work, want exactly one visited node", got)
	}
}


func TestInferRuntimeValueTypeAccumulatesHeterogeneousMergeBudget(t *testing.T) {
	values := make([]Value, 0, 12)
	for i := 0; i < 6; i++ {
		values = append(values, NumberFromInt64(int64(i)), TextValue(fmt.Sprintf("v%d", i)))
	}
	ctx := NewEvaluationContextWithExecutionLimitsAndWork(nil, 32, 1<<20, 32, 12)
	_, err := inferRuntimeValueType(ListValue(values...), ctx, 0)
	if !errors.Is(err, ErrEvaluationWorkLimit) {
		t.Fatalf("heterogeneous inference error = %v, want cumulative work-limit failure", err)
	}
	if got := ctx.WorkConsumed(); got != 12 {
		t.Fatalf("work consumed = %d, want cumulative budget exhausted at 12", got)
	}
}
