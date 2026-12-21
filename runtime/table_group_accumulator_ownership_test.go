package runtime

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"unsafe"
)

type ownershipTrackingAccumulator struct {
	closeCalls int
	addCalls int
	closeErr error
}
func (a *ownershipTrackingAccumulator) Add(Value,*EvaluationContext) error {
	a.addCalls++
	return nil
}
func (a *ownershipTrackingAccumulator) Result(*EvaluationContext)(Value,error) {
	return NumberFromInt64(int64(a.addCalls)),nil
}
func (a *ownershipTrackingAccumulator) Close() error {
	a.closeCalls++
	return a.closeErr
}

func TestGroupIncrementalFactoryPanicClosesPreviouslyCreatedAccumulators(t *testing.T) {
	row:=mustRecord(t,RecordField{Name:"key",Value:TextValue("x")})
	source,err:=TableFromRecords([]Value{row})
	if err!=nil { t.Fatal(err) }
	closeErr:=errors.New("first accumulator close failed")
	first:=&ownershipTrackingAccumulator{closeErr:closeErr}
	result,gotErr:=source.GroupIncremental(NewEvaluationContext(),[]string{"key"},[]IncrementalTableAggregation{
		{Name:"first",NewAccumulator:func()TableAccumulator{return first}},
		{Name:"second",NewAccumulator:func()TableAccumulator{panic("factory exploded")}},
	},GroupKindGlobal)
	if result!=nil { t.Fatalf("result=%#v, want nil after factory panic",result) }
	if gotErr==nil||!strings.Contains(gotErr.Error(),"factory panicked: factory exploded") {
		t.Fatalf("error=%v, want converted factory panic",gotErr)
	}
	if !errors.Is(gotErr,closeErr) { t.Fatalf("error=%v, want first accumulator cleanup error too",gotErr) }
	if first.closeCalls!=1 { t.Fatalf("first accumulator Close calls=%d, want 1",first.closeCalls) }
}

func TestGroupIncrementalRejectsReusedAccumulatorPointerAcrossGroups(t *testing.T) {
	source,err:=TableFromRecords([]Value{
		mustRecord(t,RecordField{Name:"key",Value:TextValue("a")}),
		mustRecord(t,RecordField{Name:"key",Value:TextValue("b")}),
	})
	if err!=nil { t.Fatal(err) }
	shared:=&ownershipTrackingAccumulator{}
	result,gotErr:=source.GroupIncremental(NewEvaluationContext(),[]string{"key"},[]IncrementalTableAggregation{{
		Name:"count",
		NewAccumulator:func()TableAccumulator{return shared},
	}},GroupKindGlobal)
	if result!=nil { t.Fatalf("result=%#v, want nil after ownership alias rejection",result) }
	if gotErr==nil||!strings.Contains(gotErr.Error(),"reused an accumulator instance") {
		t.Fatalf("error=%v, want reused-instance error",gotErr)
	}
	if shared.addCalls!=1 { t.Fatalf("shared accumulator Add calls=%d, want only first group's row",shared.addCalls) }
	if shared.closeCalls!=1 { t.Fatalf("shared accumulator Close calls=%d, want exactly once",shared.closeCalls) }
}

func TestGroupIncrementalRejectsTypedNilAccumulator(t *testing.T) {
	source,err:=TableFromRecords([]Value{
		mustRecord(t,RecordField{Name:"key",Value:TextValue("x")}),
	})
	if err!=nil { t.Fatal(err) }
	var typedNil *ownershipTrackingAccumulator
	result,gotErr:=source.GroupIncremental(NewEvaluationContext(),[]string{"key"},[]IncrementalTableAggregation{{
		Name:"count",NewAccumulator:func()TableAccumulator{return typedNil},
	}},GroupKindGlobal)
	if result!=nil { t.Fatalf("result=%#v, want nil for typed nil accumulator",result) }
	if gotErr==nil||!strings.Contains(gotErr.Error(),"typed nil accumulator") {
		t.Fatalf("error=%v, want typed nil accumulator error",gotErr)
	}
}

func TestGroupIncrementalReleasesWorkingSetWhenAccumulatorCloseFails(t *testing.T) {
	source,err:=TableFromRecords([]Value{
		mustRecord(t,RecordField{Name:"key",Value:TextValue("only")}),
	})
	if err!=nil { t.Fatal(err) }
	closeErr:=errors.New("accumulator close failed after result")
	acc:=&ownershipTrackingAccumulator{closeErr:closeErr}
	ctx:=NewEvaluationContextWithLimits(nil,1<<20,1<<20)
	result,gotErr:=source.GroupIncremental(ctx,[]string{"key"},[]IncrementalTableAggregation{{
		Name:"value",
		InitialRetainedBytes:64,
		NewAccumulator:func()TableAccumulator{return acc},
	}},GroupKindGlobal)
	if result!=nil { t.Fatalf("result=%#v, want nil when Close fails",result) }
	if !errors.Is(gotErr,closeErr) { t.Fatalf("error=%v, want close error",gotErr) }
	if acc.closeCalls!=1 { t.Fatalf("Close calls=%d, want exactly once",acc.closeCalls) }
	if got:=ctx.BytesConsumed(); got!=0 {
		t.Fatalf("temporary GroupIncremental bytes after Close failure=%d, want 0",got)
	}
}

func TestGroupIncrementalFactoryPanicReleasesInitialReservation(t *testing.T) {
	source,err:=TableFromRecords([]Value{
		mustRecord(t,RecordField{Name:"key",Value:TextValue("only")}),
	})
	if err!=nil { t.Fatal(err) }
	ctx:=NewEvaluationContextWithLimits(nil,1<<20,1<<20)
	result,gotErr:=source.GroupIncremental(ctx,[]string{"key"},[]IncrementalTableAggregation{{
		Name:"value",
		InitialRetainedBytes:128,
		NewAccumulator:func()TableAccumulator{panic("factory panic with reservation")},
	}},GroupKindGlobal)
	if result!=nil { t.Fatalf("result=%#v, want nil after factory panic",result) }
	if gotErr==nil||!strings.Contains(gotErr.Error(),"factory panic with reservation") {
		t.Fatalf("error=%v, want factory panic",gotErr)
	}
	if got:=ctx.BytesConsumed(); got!=0 {
		t.Fatalf("temporary GroupIncremental bytes after factory panic=%d, want 0",got)
	}
}

type panicCloseAccumulator struct {
	ownershipTrackingAccumulator
	panicOnClose bool
}
func (a *panicCloseAccumulator) Close() error {
	a.closeCalls++
	if a.panicOnClose { panic("close callback panic") }
	return a.closeErr
}

func TestGroupIncrementalContinuesCleanupAfterAccumulatorClosePanic(t *testing.T) {
	source,err:=TableFromRecords([]Value{
		mustRecord(t,RecordField{Name:"key",Value:TextValue("only")}),
	})
	if err!=nil { t.Fatal(err) }
	first:=&panicCloseAccumulator{}
	second:=&panicCloseAccumulator{panicOnClose:true}
	ctx:=NewEvaluationContextWithLimits(nil,1<<20,1<<20)
	result,gotErr:=source.GroupIncremental(ctx,[]string{"key"},[]IncrementalTableAggregation{
		{Name:"first",InitialRetainedBytes:32,NewAccumulator:func()TableAccumulator{return first}},
		{Name:"second",InitialRetainedBytes:32,NewAccumulator:func()TableAccumulator{return second}},
	},GroupKindGlobal)
	if result!=nil { t.Fatalf("result=%#v, want nil after Close panic",result) }
	if gotErr==nil||!strings.Contains(gotErr.Error(),"Close panicked: close callback panic") {
		t.Fatalf("error=%v, want recovered Close panic",gotErr)
	}
	if first.closeCalls!=1||second.closeCalls!=1 {
		t.Fatalf("Close calls first=%d second=%d, want 1/1",first.closeCalls,second.closeCalls)
	}
	if got:=ctx.BytesConsumed(); got!=0 {
		t.Fatalf("temporary GroupIncremental bytes after Close panic=%d, want 0",got)
	}
}


type callbackPanicAccumulator struct {
	ownershipTrackingAccumulator
	panicAdd bool
	panicResult bool
	panicRetained bool
}
func (a *callbackPanicAccumulator) Add(Value, *EvaluationContext) error {
	a.addCalls++
	if a.panicAdd { panic("add callback panic") }
	return nil
}
func (a *callbackPanicAccumulator) Result(*EvaluationContext) (Value, error) {
	if a.panicResult { panic("result callback panic") }
	return NumberFromInt64(int64(a.addCalls)), nil
}
func (a *callbackPanicAccumulator) RetainedBytes() int64 {
	if a.panicRetained { panic("retained callback panic") }
	return 0
}

func TestGroupIncrementalRecoversAccumulatorAddPanicAndCloses(t *testing.T) {
	source, err := TableFromRecords([]Value{mustRecord(t, RecordField{Name:"key", Value:TextValue("x")})})
	if err != nil { t.Fatal(err) }
	acc := &callbackPanicAccumulator{panicAdd:true}
	ctx := NewEvaluationContextWithLimits(nil, 1<<20, 1<<20)
	result, gotErr := source.GroupIncremental(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name:"value", NewAccumulator:func() TableAccumulator { return acc },
	}}, GroupKindGlobal)
	if result != nil { t.Fatalf("result=%#v, want nil after Add panic", result) }
	if gotErr == nil || !strings.Contains(gotErr.Error(), "Add panicked: add callback panic") {
		t.Fatalf("error=%v, want recovered Add panic", gotErr)
	}
	if acc.closeCalls != 1 { t.Fatalf("Close calls=%d, want 1", acc.closeCalls) }
	if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("temporary bytes=%d, want 0", got) }
}

func TestGroupIncrementalRecoversAccumulatorResultPanicAndCloses(t *testing.T) {
	source, err := TableFromRecords([]Value{mustRecord(t, RecordField{Name:"key", Value:TextValue("x")})})
	if err != nil { t.Fatal(err) }
	acc := &callbackPanicAccumulator{panicResult:true}
	ctx := NewEvaluationContextWithLimits(nil, 1<<20, 1<<20)
	result, gotErr := source.GroupIncremental(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name:"value", NewAccumulator:func() TableAccumulator { return acc },
	}}, GroupKindGlobal)
	if result != nil { t.Fatalf("result=%#v, want nil after Result panic", result) }
	if gotErr == nil || !strings.Contains(gotErr.Error(), "Result panicked: result callback panic") {
		t.Fatalf("error=%v, want recovered Result panic", gotErr)
	}
	if acc.closeCalls != 1 { t.Fatalf("Close calls=%d, want 1", acc.closeCalls) }
	if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("temporary bytes=%d, want 0", got) }
}

func TestGroupIncrementalRecoversAccumulatorRetainedBytesPanicAndCloses(t *testing.T) {
	source, err := TableFromRecords([]Value{mustRecord(t, RecordField{Name:"key", Value:TextValue("x")})})
	if err != nil { t.Fatal(err) }
	acc := &callbackPanicAccumulator{panicRetained:true}
	ctx := NewEvaluationContextWithLimits(nil, 1<<20, 1<<20)
	result, gotErr := source.GroupIncremental(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name:"value", NewAccumulator:func() TableAccumulator { return acc },
	}}, GroupKindGlobal)
	if result != nil { t.Fatalf("result=%#v, want nil after RetainedBytes panic", result) }
	if gotErr == nil || !strings.Contains(gotErr.Error(), "RetainedBytes panicked: retained callback panic") {
		t.Fatalf("error=%v, want recovered RetainedBytes panic", gotErr)
	}
	if acc.closeCalls != 1 { t.Fatalf("Close calls=%d, want 1", acc.closeCalls) }
	if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("temporary bytes=%d, want 0", got) }
}


// Named map types can implement interfaces using value receivers. A nil map
// therefore crosses an interface boundary as a non-nil interface whose
// dynamic value is still nil; checking only reflect.Ptr misses this case.
type nilMapAccumulator map[string]int

func (a nilMapAccumulator) Add(Value, *EvaluationContext) error {
	a["count"]++
	return nil
}

func (a nilMapAccumulator) Result(*EvaluationContext) (Value, error) {
	return NumberFromInt64(int64(a["count"])), nil
}

func TestGroupIncrementalRejectsTypedNilMapAccumulator(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("x")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	var typedNil nilMapAccumulator
	ctx := NewEvaluationContextWithLimits(nil, 1<<20, 1<<20)
	result, gotErr := source.GroupIncremental(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name: "count",
		NewAccumulator: func() TableAccumulator { return typedNil },
	}}, GroupKindGlobal)
	if result != nil {
		t.Fatalf("result=%#v, want nil for typed nil map accumulator", result)
	}
	if gotErr == nil || !strings.Contains(gotErr.Error(), "typed nil accumulator") {
		t.Fatalf("error=%v, want typed nil accumulator error", gotErr)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("temporary GroupIncremental bytes after typed nil rejection=%d, want 0", got)
	}
}


// A named map is a reference-backed accumulator even though its interface
// value is not comparable and its methods may use value receivers.
type sharedMapAccumulator map[string]int

func (a sharedMapAccumulator) Add(Value, *EvaluationContext) error {
	a["add"]++
	return nil
}

func (a sharedMapAccumulator) Result(*EvaluationContext) (Value, error) {
	return NumberFromInt64(int64(a["add"])), nil
}

func (a sharedMapAccumulator) Close() error {
	a["close"]++
	return nil
}

func TestGroupIncrementalRejectsReusedMapAccumulatorAcrossGroups(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("first")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("second")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	shared := sharedMapAccumulator{}
	result, gotErr := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{{
		Name: "count",
		NewAccumulator: func() TableAccumulator { return shared },
	}}, GroupKindGlobal)
	if result != nil {
		t.Fatalf("result=%#v, want nil after map accumulator alias rejection", result)
	}
	if gotErr == nil || !strings.Contains(gotErr.Error(), "reused an accumulator instance") {
		t.Fatalf("error=%v, want reused-map-instance error", gotErr)
	}
	if shared["add"] != 1 {
		t.Fatalf("shared map Add calls=%d, want first group's row only", shared["add"])
	}
	if shared["close"] != 1 {
		t.Fatalf("shared map Close calls=%d, want exactly once for accepted owner", shared["close"])
	}
}


type overlappingSliceAccumulator []int

var overlappingSliceAccumulatorCloseCalls int

func (a overlappingSliceAccumulator) Add(Value, *EvaluationContext) error {
	a[0]++
	return nil
}

func (a overlappingSliceAccumulator) Result(*EvaluationContext) (Value, error) {
	return NumberFromInt64(int64(a[0])), nil
}

func (a overlappingSliceAccumulator) Close() error {
	overlappingSliceAccumulatorCloseCalls++
	return nil
}

func TestGroupIncrementalRejectsOverlappingSliceAccumulatorAcrossGroups(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("first")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("second")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	backing := make([]int, 4)
	factoryCalls := 0
	overlappingSliceAccumulatorCloseCalls = 0
	result, gotErr := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{{
		Name: "count",
		NewAccumulator: func() TableAccumulator {
			factoryCalls++
			if factoryCalls == 1 {
				return overlappingSliceAccumulator(backing[:2])
			}
			return overlappingSliceAccumulator(backing[1:3])
		},
	}}, GroupKindGlobal)
	if result != nil {
		t.Fatalf("result=%#v, want nil after overlapping slice alias rejection", result)
	}
	if gotErr == nil || !strings.Contains(gotErr.Error(), "reused an accumulator instance") {
		t.Fatalf("error=%v, want reused-slice-instance error", gotErr)
	}
	if backing[0] != 1 || backing[1] != 0 {
		t.Fatalf("backing array after rejection=%v, want only first slice mutated", backing)
	}
	if overlappingSliceAccumulatorCloseCalls != 1 {
		t.Fatalf("slice accumulator Close calls=%d, want exactly one", overlappingSliceAccumulatorCloseCalls)
	}
}

type channelAccumulator chan int

func (a channelAccumulator) Add(Value, *EvaluationContext) error {
	a <- 1
	return nil
}

func (a channelAccumulator) Result(*EvaluationContext) (Value, error) {
	return NumberFromInt64(int64(len(a))), nil
}

func TestGroupIncrementalRejectsReusedChannelAccumulatorAcrossGroups(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("first")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("second")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	shared := make(channelAccumulator, 4)
	factoryCalls := 0
	result, gotErr := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{{
		Name: "count",
		NewAccumulator: func() TableAccumulator {
			factoryCalls++
			return shared
		},
	}}, GroupKindGlobal)
	if result != nil {
		t.Fatalf("result=%#v, want nil after channel alias rejection", result)
	}
	if gotErr == nil || !strings.Contains(gotErr.Error(), "reused an accumulator instance") {
		t.Fatalf("error=%v, want reused-channel-instance error", gotErr)
	}
	if got := len(shared); got != 1 {
		t.Fatalf("shared channel length=%d, want only first group's Add", got)
	}
}


func TestTableAccumulatorSliceAddressRangeRejectsMultiplicationOverflow(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	_, _, ok, err := tableAccumulatorSliceAddressRange(1, maxInt, 2)
	if err == nil || ok {
		t.Fatalf("range result ok=%v err=%v, want multiplication overflow", ok, err)
	}
}

func TestTableAccumulatorSliceAddressRangeRejectsAdditionOverflow(t *testing.T) {
	maxUintptr := ^uintptr(0)
	_, _, ok, err := tableAccumulatorSliceAddressRange(maxUintptr-1, 1, 2)
	if err == nil || ok {
		t.Fatalf("range result ok=%v err=%v, want address addition overflow", ok, err)
	}
}

func TestTableAccumulatorSliceAddressRangeSkipsEmptyStorage(t *testing.T) {
	_, _, ok, err := tableAccumulatorSliceAddressRange(123, 0, 8)
	if err != nil || ok {
		t.Fatalf("empty range result ok=%v err=%v, want no range", ok, err)
	}
	_, _, ok, err = tableAccumulatorSliceAddressRange(123, 4, 0)
	if err != nil || ok {
		t.Fatalf("zero-sized element range result ok=%v err=%v, want no range", ok, err)
	}
}


func TestGroupIncrementalRejectsAccumulatorReuseAcrossAggregations(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("only-group")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	shared := sharedMapAccumulator{}
	result, gotErr := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{
		{Name: "first", NewAccumulator: func() TableAccumulator { return shared }},
		{Name: "second", NewAccumulator: func() TableAccumulator { return shared }},
	}, GroupKindGlobal)
	if result != nil {
		t.Fatalf("result=%#v, want nil after cross-aggregation alias rejection", result)
	}
	if gotErr == nil || !strings.Contains(gotErr.Error(), "reused an accumulator instance") {
		t.Fatalf("error=%v, want cross-aggregation reused-instance error", gotErr)
	}
	if shared["add"] != 1 {
		t.Fatalf("shared map Add calls=%d, want only first aggregation to run", shared["add"])
	}
	if shared["close"] != 1 {
		t.Fatalf("shared map Close calls=%d, want exactly one accepted owner", shared["close"])
	}
}


func TestGroupIncrementalRejectsSliceAccumulatorReuseAcrossAggregations(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("only-group")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	backing := make([]int, 2)
	overlappingSliceAccumulatorCloseCalls = 0
	result, gotErr := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{
		{Name: "first", NewAccumulator: func() TableAccumulator { return overlappingSliceAccumulator(backing[:1]) }},
		{Name: "second", NewAccumulator: func() TableAccumulator { return overlappingSliceAccumulator(backing[:1]) }},
	}, GroupKindGlobal)
	if result != nil {
		t.Fatalf("result=%#v, want nil after cross-aggregation slice alias rejection", result)
	}
	if gotErr == nil || !strings.Contains(gotErr.Error(), "reused an accumulator instance") {
		t.Fatalf("error=%v, want cross-aggregation reused-instance error", gotErr)
	}
	if backing[0] != 1 {
		t.Fatalf("shared backing value=%d, want only first aggregation to run", backing[0])
	}
	if overlappingSliceAccumulatorCloseCalls != 1 {
		t.Fatalf("slice accumulator Close calls=%d, want exactly one accepted owner", overlappingSliceAccumulatorCloseCalls)
	}
}

func TestGroupIncrementalRejectsChannelAccumulatorReuseAcrossAggregations(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("only-group")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	shared := make(channelAccumulator, 4)
	result, gotErr := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{
		{Name: "first", NewAccumulator: func() TableAccumulator { return shared }},
		{Name: "second", NewAccumulator: func() TableAccumulator { return shared }},
	}, GroupKindGlobal)
	if result != nil {
		t.Fatalf("result=%#v, want nil after cross-aggregation channel alias rejection", result)
	}
	if gotErr == nil || !strings.Contains(gotErr.Error(), "reused an accumulator instance") {
		t.Fatalf("error=%v, want cross-aggregation reused-instance error", gotErr)
	}
	if got := len(shared); got != 1 {
		t.Fatalf("shared channel length=%d, want only first aggregation to run", got)
	}
}


func TestTableAccumulatorOwnershipRegistryClaimsIndependentReferenceKinds(t *testing.T) {
	registry := newTableAccumulatorOwnershipRegistry()
	pointer := &ownershipTrackingAccumulator{}
	if err := registry.claim(reflect.ValueOf(pointer)); err != nil {
		t.Fatalf("claim pointer: %v", err)
	}
	if err := registry.claim(reflect.ValueOf(pointer)); err == nil || !strings.Contains(err.Error(), "reused an accumulator instance") {
		t.Fatalf("duplicate pointer claim error=%v, want reused-instance error", err)
	}

	sharedMap := sharedMapAccumulator{}
	if err := registry.claim(reflect.ValueOf(sharedMap)); err != nil {
		t.Fatalf("claim map: %v", err)
	}
	if err := registry.claim(reflect.ValueOf(sharedMap)); err == nil || !strings.Contains(err.Error(), "reused an accumulator instance") {
		t.Fatalf("duplicate map claim error=%v, want reused-instance error", err)
	}

	sharedChannel := make(channelAccumulator, 1)
	if err := registry.claim(reflect.ValueOf(sharedChannel)); err != nil {
		t.Fatalf("claim channel: %v", err)
	}
	if err := registry.claim(reflect.ValueOf(sharedChannel)); err == nil || !strings.Contains(err.Error(), "reused an accumulator instance") {
		t.Fatalf("duplicate channel claim error=%v, want reused-instance error", err)
	}
}

func TestTableAccumulatorOwnershipRegistryAcceptsDisjointSliceCapacityRanges(t *testing.T) {
	registry := newTableAccumulatorOwnershipRegistry()
	backing := make([]int, 4)
	if err := registry.claim(reflect.ValueOf(overlappingSliceAccumulator(backing[:2:2]))); err != nil {
		t.Fatalf("claim first disjoint slice: %v", err)
	}
	if err := registry.claim(reflect.ValueOf(overlappingSliceAccumulator(backing[2:4:4]))); err != nil {
		t.Fatalf("claim second disjoint slice: %v", err)
	}
}


func TestIncrementalAccumulatorOwnershipBytes(t *testing.T) {
	got, err := incrementalAccumulatorOwnershipBytes(3)
	if err != nil {
		t.Fatalf("ownership bytes: %v", err)
	}
	if got != 192 {
		t.Fatalf("ownership bytes=%d, want 192", got)
	}
}

func TestIncrementalAccumulatorOwnershipBytesRejectsNegativeCount(t *testing.T) {
	if got, err := incrementalAccumulatorOwnershipBytes(-1); err == nil || got != 0 {
		t.Fatalf("ownership bytes=%d err=%v, want negative-count error", got, err)
	}
}

func TestIncrementalAccumulatorOwnershipBytesRejectsOverflow(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	firstOverflowCount := int64(^uint64(0)>>1)/64 + 1
	if firstOverflowCount > int64(maxInt) {
		t.Skip("int cannot represent an overflowing accumulator count on this architecture")
	}
	if got, err := incrementalAccumulatorOwnershipBytes(int(firstOverflowCount)); err == nil || got != 0 {
		t.Fatalf("ownership bytes=%d err=%v, want overflow error", got, err)
	}
}


func TestTableAccumulatorOwnershipRegistryRejectsPointerUnsafePointerAliases(t *testing.T) {
	t.Run("pointer then unsafe pointer", func(t *testing.T) {
		registry := newTableAccumulatorOwnershipRegistry()
		target := new(int)
		if err := registry.claim(reflect.ValueOf(target)); err != nil {
			t.Fatalf("claim pointer: %v", err)
		}
		if err := registry.claim(reflect.ValueOf(unsafe.Pointer(target))); err == nil || !strings.Contains(err.Error(), "reused an accumulator instance") {
			t.Fatalf("cross-kind alias error=%v, want reused-instance error", err)
		}
	})

	t.Run("unsafe pointer then pointer", func(t *testing.T) {
		registry := newTableAccumulatorOwnershipRegistry()
		target := new(int)
		if err := registry.claim(reflect.ValueOf(unsafe.Pointer(target))); err != nil {
			t.Fatalf("claim unsafe pointer: %v", err)
		}
		if err := registry.claim(reflect.ValueOf(target)); err == nil || !strings.Contains(err.Error(), "reused an accumulator instance") {
			t.Fatalf("cross-kind alias error=%v, want reused-instance error", err)
		}
	})
}

// A failing accumulator Close and a failing Group working-set refund are
// independent cleanup failures. GroupIncremental must preserve both causes
// while honoring the accumulator contract that Close is invoked exactly once.
type dualCleanupFailureAccumulator struct {
	ownershipTrackingAccumulator
	context *EvaluationContext
	closeErr error
}

func (a *dualCleanupFailureAccumulator) Close() error {
	a.closeCalls++
	if a.context != nil {
		// Deliberately corrupt the aggregate ledger by one byte so the
		// invocation-owned working-set token cannot refund successfully.
		a.context.releaseBytes(1)
	}
	return a.closeErr
}

func TestGroupIncrementalJoinsAccumulatorAndWorkingSetCleanupFailures(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("only")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	closeErr := errors.New("accumulator close failure")
	ctx := NewEvaluationContextWithLimits(nil, 1<<20, 1<<20)
	acc := &dualCleanupFailureAccumulator{context: ctx, closeErr: closeErr}

	result, gotErr := source.GroupIncremental(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name: "value",
		InitialRetainedBytes: 64,
		NewAccumulator: func() TableAccumulator { return acc },
	}}, GroupKindGlobal)

	if result != nil {
		t.Fatalf("result=%#v, want nil when cleanup is incomplete", result)
	}
	if !errors.Is(gotErr, closeErr) {
		t.Fatalf("error=%v, want accumulator Close cause", gotErr)
	}
	if gotErr == nil || !strings.Contains(gotErr.Error(), "working-set release") {
		t.Fatalf("error=%v, want working-set refund failure too", gotErr)
	}
	if acc.closeCalls != 1 {
		t.Fatalf("accumulator Close calls=%d, want exactly once despite its error", acc.closeCalls)
	}
}

type resultAndCloseFailureAccumulator struct {
	ownershipTrackingAccumulator
	resultErr error
	closeErr error
}

func (a *resultAndCloseFailureAccumulator) Result(*EvaluationContext) (Value, error) {
	return Value{}, a.resultErr
}

func (a *resultAndCloseFailureAccumulator) Close() error {
	a.closeCalls++
	return a.closeErr
}

func TestGroupIncrementalJoinsResultAndAccumulatorCloseFailures(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("only")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	resultErr := errors.New("accumulator result failed")
	closeErr := errors.New("accumulator close failed after result")
	acc := &resultAndCloseFailureAccumulator{resultErr: resultErr, closeErr: closeErr}
	ctx := NewEvaluationContextWithLimits(nil, 1<<20, 1<<20)

	result, gotErr := source.GroupIncremental(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name: "value",
		InitialRetainedBytes: 32,
		NewAccumulator: func() TableAccumulator { return acc },
	}}, GroupKindGlobal)

	if result != nil {
		t.Fatalf("result=%#v, want nil after aggregation Result failure", result)
	}
	if !errors.Is(gotErr, resultErr) || !errors.Is(gotErr, closeErr) {
		t.Fatalf("error=%v, want both Result and Close causes", gotErr)
	}
	if acc.closeCalls != 1 {
		t.Fatalf("accumulator Close calls=%d, want exactly once", acc.closeCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("temporary GroupIncremental bytes after dual failure=%d, want 0", got)
	}
}

type groupIncrementalTripleFailureSource struct {
	row Value
	nextCalls int
	closeCalls int
	closeErr error
	panicOnClose bool
}

func (s *groupIncrementalTripleFailureSource) Next(*EvaluationContext) (Value, bool, error) {
	s.nextCalls++
	if s.nextCalls == 1 { return s.row, true, nil }
	return Value{}, false, nil
}

func (s *groupIncrementalTripleFailureSource) Close() error {
	s.closeCalls++
	if s.panicOnClose { panic("source close panic") }
	return s.closeErr
}

func (s *groupIncrementalTripleFailureSource) tableIteratorCleanupPending() bool { return false }

func TestGroupIncrementalJoinsResultAccumulatorAndSourceCloseFailures(t *testing.T) {
	resultErr := errors.New("aggregation result failure")
	accumulatorCloseErr := errors.New("aggregation close failure")
	sourceCloseErr := errors.New("source iterator close failure")
	source := &groupIncrementalTripleFailureSource{
		row: mustRecord(t, RecordField{Name: "key", Value: TextValue("only")}),
		closeErr: sourceCloseErr,
	}
	table, err := NewLazyTable([]TableColumn{{Name: "key", TypeName: "text"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil { t.Fatal(err) }
	acc := &resultAndCloseFailureAccumulator{resultErr: resultErr, closeErr: accumulatorCloseErr}
	ctx := NewEvaluationContextWithLimits(nil, 1<<20, 1<<20)
	result, gotErr := table.GroupIncremental(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name: "value", InitialRetainedBytes: 32,
		NewAccumulator: func() TableAccumulator { return acc },
	}}, GroupKindGlobal)
	if result != nil { t.Fatalf("result=%#v, want nil after multiple failures", result) }
	for name, want := range map[string]error{
		"aggregation result": resultErr,
		"accumulator close": accumulatorCloseErr,
		"source close": sourceCloseErr,
	} {
		if !errors.Is(gotErr, want) { t.Errorf("error=%v does not preserve %s cause %v", gotErr, name, want) }
	}
	if acc.closeCalls != 1 { t.Errorf("accumulator Close calls=%d, want exactly once", acc.closeCalls) }
	if source.closeCalls != 1 { t.Errorf("source Close calls=%d, want exactly once", source.closeCalls) }
	if got := ctx.BytesConsumed(); got != 0 { t.Errorf("temporary GroupIncremental bytes=%d, want 0", got) }
}

func TestGroupIncrementalRecoversSourceClosePanicAndClosesAccumulators(t *testing.T) {
	source := &groupIncrementalTripleFailureSource{
		row: mustRecord(t, RecordField{Name: "key", Value: TextValue("only")}),
		panicOnClose: true,
	}
	table, err := NewLazyTable([]TableColumn{{Name: "key", TypeName: "text"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil { t.Fatal(err) }
	acc := &ownershipTrackingAccumulator{}
	ctx := NewEvaluationContextWithLimits(nil, 1<<20, 1<<20)
	result, gotErr := table.GroupIncremental(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name: "value", InitialRetainedBytes: 32,
		NewAccumulator: func() TableAccumulator { return acc },
	}}, GroupKindGlobal)
	if result != nil { t.Fatalf("result=%#v, want nil after source Close panic", result) }
	if gotErr == nil || !strings.Contains(gotErr.Error(), "source iterator close: table iterator Close panicked: source close panic") {
		t.Fatalf("error=%v, want recovered source Close panic", gotErr)
	}
	if acc.closeCalls != 1 { t.Errorf("accumulator Close calls=%d, want exactly once", acc.closeCalls) }
	if source.closeCalls != 1 { t.Errorf("source Close calls=%d, want exactly once", source.closeCalls) }
	if got := ctx.BytesConsumed(); got != 0 { t.Errorf("temporary bytes=%d, want 0", got) }
}
