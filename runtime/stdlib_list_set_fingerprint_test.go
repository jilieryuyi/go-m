package runtime

import (
	"errors"
	"fmt"
	"math/big"
	"math/rand"
	"strings"
	"testing"
)

func TestEagerCompositeFingerprintPreservesMEquality(t *testing.T) {
	one,err:=NumberFromString("1.00"); if err!=nil { t.Fatal(err) }
	left,err:=RecordValue(RecordField{Name:"a",Value:ListValue(one,TextValue("x"))},RecordField{Name:"b",Value:LogicalValue(true)}); if err!=nil { t.Fatal(err) }
	right,err:=RecordValue(RecordField{Name:"a",Value:ListValue(NumberFromInt64(1),TextValue("x"))},RecordField{Name:"b",Value:LogicalValue(true)}); if err!=nil { t.Fatal(err) }
	metadata,err:=RecordValue(RecordField{Name:"tag",Value:TextValue("ignored")}); if err!=nil { t.Fatal(err) }
	left,err=left.WithMetadata(metadata); if err!=nil { t.Fatal(err) }
	a,aok:=eagerCompositeFingerprint(left); b,bok:=eagerCompositeFingerprint(right)
	if !aok || !bok || a!=b { t.Fatalf("equal values have different fingerprints: %t %t",aok,bok) }
}

func TestEagerCompositeFingerprintIgnoresRecordFieldOrder(t *testing.T) {
	a, _ := RecordValue(RecordField{Name: "a", Value: NumberFromInt64(1)}, RecordField{Name: "b", Value: NumberFromInt64(2)})
	b, _ := RecordValue(RecordField{Name: "b", Value: NumberFromInt64(2)}, RecordField{Name: "a", Value: NumberFromInt64(1)})
	af, aok := eagerCompositeFingerprint(a)
	bf, bok := eagerCompositeFingerprint(b)
	if !aok || !bok || af != bf {
		t.Fatal("equal Records with reordered fields received different fingerprints")
	}
	equal, err := valuesEqualWithContext(a, b, NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("reordered Record equality = (%t, %v), want true", equal, err)
	}
}

func TestEagerCompositeFingerprintDoesNotForceLazyValues(t *testing.T) {
	calls:=0
	lazy:=lazyListValue([]*Thunk{NewThunk(func(*EvaluationContext)(Value,error){ calls++; return NumberFromInt64(1),nil })})
	if _,ok:=eagerCompositeFingerprint(lazy); ok { t.Fatal("lazy list received fingerprint") }
	record:=lazyRecordValue([]LazyRecordField{{Name:"x",Thunk:NewThunk(func(*EvaluationContext)(Value,error){ calls++; return NumberFromInt64(1),nil })}})
	if _,ok:=eagerCompositeFingerprint(record); ok { t.Fatal("lazy record received fingerprint") }
	if calls!=0 { t.Fatalf("fingerprint forced lazy values %d times",calls) }
}

func TestListValueSetFingerprintFastPathAndLazyFallback(t *testing.T) {
	set:=&listValueSet{}
	set.add(ListValue(NumberFromInt64(1),ListValue(TextValue("x"))))
	cursor:=0
	found,err:=set.contains(ListValue(NumberFromInt64(1),ListValue(TextValue("x"))),NewEvaluationContext(),&cursor)
	if err!=nil || !found || cursor!=0 { t.Fatalf("fingerprint hit=(%t,%v), cursor=%d",found,err,cursor) }
	calls:=0
	lazy:=lazyListValue([]*Thunk{NewThunk(func(*EvaluationContext)(Value,error){ calls++; return NumberFromInt64(1),nil })})
	set.add(lazy)
	cursor=0
	found,err=set.contains(ListValue(NumberFromInt64(1)),NewEvaluationContext(),&cursor)
	if err!=nil || !found || calls!=1 { t.Fatalf("eager-to-lazy fallback=(%t,%v), calls=%d",found,err,calls) }
}

func TestListValueSetFingerprintFallbackResumesAfterTransientFailure(t *testing.T) {
	failed:=false
	generator:=&listGeneratorData{}
	generator.next=func(_ *EvaluationContext,index int64)(Value,bool,error) {
		if index==0 && !failed { failed=true; return Value{},false,ErrEvaluationRowLimit }
		if index==0 { return NumberFromInt64(9),true,nil }; return Value{},false,nil
	}
	set:=&listValueSet{}
	set.add(ListValue(NumberFromInt64(1)))
	set.add(ListValue(Value{kind:KindList,listGenerator:generator}))
	cursor:=0
	candidate:=ListValue(ListValue(NumberFromInt64(9)))
	if found,err:=set.contains(candidate,NewEvaluationContext(),&cursor); !errors.Is(err,ErrEvaluationRowLimit) || found { t.Fatalf("first lookup=(%t,%v)",found,err) }
	if cursor!=0 { t.Fatalf("cursor=%d, want 0 (lazy fallback cursor)",cursor) }
	if found,err:=set.contains(candidate,NewEvaluationContext(),&cursor); err!=nil || !found { t.Fatalf("retry=(%t,%v)",found,err) }
}

func TestListValueSetFingerprintTraversalHonorsRowBudgetAndRetries(t *testing.T) {
	set:=&listValueSet{}
	set.add(ListValue(NumberFromInt64(1)))
	candidate:=ListValue(NumberFromInt64(1))
	cursor:=0
	limited:=NewEvaluationContextWithRowLimit(nil,1)
	if found,err:=set.contains(candidate,limited,&cursor); !errors.Is(err,ErrEvaluationRowLimit) || found {
		t.Fatalf("limited fingerprint lookup=(%t,%v), want row-limit error",found,err)
	}
	if cursor!=0 { t.Fatalf("cursor after failed fingerprint=%d, want 0",cursor) }
	if found,err:=set.contains(candidate,NewEvaluationContext(),&cursor); err!=nil || !found {
		t.Fatalf("fingerprint retry=(%t,%v), want hit",found,err)
	}
}

func TestEagerCompositeFingerprintMatchesEqualityMatrix(t *testing.T) {
	recordA,err:=RecordValue(RecordField{Name:"n",Value:NumberFromInt64(1)},RecordField{Name:"items",Value:ListValue(TextValue("a"),NullValue())})
	if err!=nil { t.Fatal(err) }
	recordB,err:=RecordValue(RecordField{Name:"n",Value:mustNumberFromStringForFingerprintTest(t,"1.0")},RecordField{Name:"items",Value:ListValue(TextValue("a"),NullValue())})
	if err!=nil { t.Fatal(err) }
	recordReordered,err:=RecordValue(RecordField{Name:"items",Value:ListValue(TextValue("a"),NullValue())},RecordField{Name:"n",Value:NumberFromInt64(1)})
	if err!=nil { t.Fatal(err) }
	values:=[]Value{
		ListValue(),ListValue(NullValue()),ListValue(NumberFromInt64(1)),
		ListValue(NumberFromInt64(1),TextValue("a")),
		ListValue(NumberFromInt64(1),TextValue("b")),
		recordA,recordB,recordReordered,
		recordValueForFingerprintTest(t,RecordField{Name:"empty",Value:ListValue()}),
	}
	for i,left:=range values {
		leftFP,leftOK:=eagerCompositeFingerprint(left)
		for j,right:=range values {
			rightFP,rightOK:=eagerCompositeFingerprint(right)
			equal,eqErr:=valuesEqualWithContext(left,right,NewEvaluationContext())
			if eqErr!=nil { t.Fatalf("equality (%d,%d): %v",i,j,eqErr) }
			if leftOK && rightOK && (leftFP==rightFP)!=equal {
				t.Fatalf("fingerprint/equality mismatch for pair (%d,%d): fingerprintEqual=%t equality=%t",i,j,leftFP==rightFP,equal)
			}
		}
	}
}

func mustNumberFromStringForFingerprintTest(t *testing.T,value string) Value {
	t.Helper()
	result,err:=NumberFromString(value)
	if err!=nil { t.Fatal(err) }
	return result
}

func recordValueForFingerprintTest(t *testing.T,fields ...RecordField) Value {
	t.Helper()
	value,err:=RecordValue(fields...)
	if err!=nil { t.Fatal(err) }
	return value
}

func TestListValueSetInsertionReusesFingerprintTraversal(t *testing.T) {
	set := &listValueSet{}
	value := ListValue(NumberFromInt64(42))
	// The List and its scalar member require exactly two fingerprint visits.
	context := NewEvaluationContextWithRowLimit(nil, 2)
	if err := set.addWithContext(value, context, "fingerprint reuse"); err != nil {
		t.Fatalf("insert with exact fingerprint row budget: %v", err)
	}
	if len(set.composites) != 1 {
		t.Fatalf("composite entries = %d, want 1", len(set.composites))
	}
}

func TestEagerLookupScansOnlyLazyCompositeFallback(t *testing.T) {
	set := &listValueSet{}
	for i := int64(0); i < 100; i++ {
		set.add(ListValue(NumberFromInt64(i)))
	}
	lazy := lazyListValue([]*Thunk{NewThunk(func(*EvaluationContext) (Value, error) {
		return NumberFromInt64(999), nil
	})})
	set.add(lazy)

	cursor := 0
	found, err := set.contains(ListValue(NumberFromInt64(1000)), NewEvaluationContext(), &cursor)
	if err != nil || found {
		t.Fatalf("eager miss = (%t, %v), want false", found, err)
	}
	if got := set.stats.CompositeComparisons; got != 1 {
		t.Fatalf("fallback comparisons = %d, want 1 (lazy entries only)", got)
	}
	if cursor != 1 {
		t.Fatalf("lazy fallback cursor = %d, want 1", cursor)
	}
}

func TestLazyLookupStillComparesAgainstEagerComposites(t *testing.T) {
	set := &listValueSet{}
	set.add(ListValue(NumberFromInt64(7)))
	lazyCandidate := lazyListValue([]*Thunk{NewThunk(func(*EvaluationContext) (Value, error) {
		return NumberFromInt64(7), nil
	})})
	cursor := 0
	found, err := set.contains(lazyCandidate, NewEvaluationContext(), &cursor)
	if err != nil || !found {
		t.Fatalf("lazy-to-eager lookup = (%t, %v), want true", found, err)
	}
	if set.stats.CompositeComparisons != 1 {
		t.Fatalf("structural comparisons = %d, want 1", set.stats.CompositeComparisons)
	}
}

func BenchmarkEagerCompositeFingerprint(b *testing.B) {
	value := ListValue(
		TextValue("stable-prefix"),
		ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
		ListValue(TextValue("payload-a"), TextValue("payload-b"), TextValue("payload-c")),
	)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, ok := eagerCompositeFingerprint(value); !ok {
			b.Fatal("eager value unexpectedly rejected")
		}
	}
}

func TestEagerCompositeFingerprintRandomizedEqualityConformance(t *testing.T) {
	rng := rand.New(rand.NewSource(101))
	var makeValue func(int) Value
	makeValue = func(depth int) Value {
		if depth >= 3 {
			switch rng.Intn(5) {
			case 0:
				return NullValue()
			case 1:
				return LogicalValue(rng.Intn(2) == 1)
			case 2:
				return NumberFromInt64(int64(rng.Intn(9) - 4))
			case 3:
				return TextValue(string(rune('a' + rng.Intn(4))))
			default:
				return Value{}
			}
		}
		switch rng.Intn(3) {
		case 0:
			return ListValue(makeValue(depth+1), makeValue(depth+1))
		case 1:
			fields := []RecordField{
				{Name: "a", Value: makeValue(depth+1)},
				{Name: "b", Value: makeValue(depth+1)},
				{Name: "c", Value: makeValue(depth+1)},
			}
			rng.Shuffle(len(fields), func(i, j int) { fields[i], fields[j] = fields[j], fields[i] })
			value, err := RecordValue(fields...)
			if err != nil {
				t.Fatalf("construct random Record: %v", err)
			}
			return value
		default:
			return makeValue(3)
		}
	}

	values := make([]Value, 180)
	for i := range values {
		values[i] = makeValue(0)
	}
	for i, left := range values {
		leftFingerprint, leftOK := eagerCompositeFingerprint(left)
		for j := i; j < len(values); j++ {
			right := values[j]
			rightFingerprint, rightOK := eagerCompositeFingerprint(right)
			equal, err := valuesEqualWithContext(left, right, NewEvaluationContext())
			if err != nil {
				t.Fatalf("equality pair (%d,%d): %v", i, j, err)
			}
			if leftOK && rightOK && (leftFingerprint == rightFingerprint) != equal {
				t.Fatalf("fingerprint/equality mismatch for pair (%d,%d): fingerprintEqual=%t equality=%t; left=%s right=%s",
					i, j, leftFingerprint == rightFingerprint, equal, left.String(), right.String())
			}
		}
	}
}

func TestEagerCompositeFingerprintDoesNotReorderRecordStorage(t *testing.T) {
	record, err := RecordValue(
		RecordField{Name: "z", Value: NumberFromInt64(1)},
		RecordField{Name: "a", Value: NumberFromInt64(2)},
		RecordField{Name: "m", Value: NumberFromInt64(3)},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := eagerCompositeFingerprint(record); !ok {
		t.Fatal("eager Record fingerprint unexpectedly rejected")
	}
	want := []string{"z", "a", "m"}
	for index, name := range want {
		field, fieldErr := record.RecordFieldAtWithContext(int64(index), NewEvaluationContext())
		if fieldErr != nil {
			t.Fatalf("read field %d: %v", index, fieldErr)
		}
		if field.Name != name {
			t.Fatalf("field %d = %q, want original order %q", index, field.Name, name)
		}
	}
}

func BenchmarkEagerRecordFingerprintFieldCounts(b *testing.B) {
	for _, count := range []int{4, 32, 256} {
		for _, order := range []string{"canonical", "reverse"} {
			b.Run(fmt.Sprintf("fields-%d/%s", count, order), func(b *testing.B) {
				fields := make([]RecordField, count)
				for index := range fields {
					nameIndex := index
					if order == "reverse" {
						nameIndex = count - index
					}
					fields[index] = RecordField{
						Name: fmt.Sprintf("field-%04d", nameIndex),
						Value: ListValue(NumberFromInt64(int64(index)), TextValue("payload")),
					}
				}
				value, err := RecordValue(fields...)
				if err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				for index := 0; index < b.N; index++ {
					if _, ok := eagerCompositeFingerprint(value); !ok {
						b.Fatal("eager Record fingerprint unexpectedly rejected")
					}
				}
			})
		}
	}
}

func TestEagerCompositeFingerprintReservesRecordSortScratchBeforeCopy(t *testing.T) {
	value, err := RecordValue(
		RecordField{Name: "z", Value: NumberFromInt64(1)},
		RecordField{Name: "a", Value: NumberFromInt64(2)},
	)
	if err != nil {
		t.Fatal(err)
	}
	// The initial encoder reservation succeeds, but the exact Go-layout
	// reservation for the shallow Record-field slice must fail before copy.
	limit := int64(128) + 2*distinctFingerprintRecordFieldScratchBytes - 1
	ctx := NewEvaluationContextWithLimits(nil, 100, limit)
	if _, ok, err := eagerCompositeFingerprintWithContext(value, ctx); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("fingerprint = (ok=%t, err=%v), want byte-limit error", ok, err)
	}
	if got := ctx.BytesConsumed(); got != 128 {
		t.Fatalf("bytes consumed = %d, want only the initial 128-byte encoder reservation", got)
	}
}

func TestRationalFingerprintStringUpperBound(t *testing.T) {
	values := []*big.Rat{
		new(big.Rat).SetInt64(0),
		new(big.Rat).SetInt64(1),
		new(big.Rat).SetInt64(-123456789),
		new(big.Rat).SetFrac(big.NewInt(1), big.NewInt(3)),
		new(big.Rat).SetFrac(new(big.Int).Lsh(big.NewInt(1), 4096), new(big.Int).Lsh(big.NewInt(1), 2048)),
		new(big.Rat).SetFrac(new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 8192)), new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 4096), big.NewInt(1))),
	}
	for index, value := range values {
		got, ok := rationalFingerprintStringUpperBound(value)
		if !ok {
			t.Fatalf("value %d unexpectedly overflowed size estimate", index)
		}
		if got < int64(len(value.RatString())) {
			t.Fatalf("value %d estimate %d is smaller than RatString length %d", index, got, len(value.RatString()))
		}
	}
}

func TestEagerCompositeFingerprintReservesRationalTemporaryBeforeFormatting(t *testing.T) {
	rational := new(big.Rat).SetFrac(
		new(big.Int).Lsh(big.NewInt(1), 4096),
		new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 2048), big.NewInt(1)),
	)
	value := ListValue(NumberValue(rational))
	estimate, ok := rationalFingerprintStringUpperBound(rational)
	if !ok {
		t.Fatal("rational size estimate overflowed")
	}
	// Reserve the initial buffer, the conservative encoder growth, and
	// all but one byte of the rational formatter's temporary allowance.
	encoderGrowth := estimate + 149
	limit := int64(128) + encoderGrowth + 2*estimate - 1
	ctx := NewEvaluationContextWithLimits(nil, 100, limit)
	if _, fingerprintOK, err := eagerCompositeFingerprintWithContext(value, ctx); fingerprintOK || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("fingerprint = (ok=%t, err=%v), want byte-limit error", fingerprintOK, err)
	}
	wantConsumed := int64(128) + encoderGrowth
	if got := ctx.BytesConsumed(); got != wantConsumed {
		t.Fatalf("bytes consumed = %d, want encoder reservation %d before formatter reservation fails", got, wantConsumed)
	}
}


// P10-567: encoder growth must be charged before strings.Builder allocates.
func TestEagerCompositeFingerprintReservesEncoderGrowthBeforeWrite(t *testing.T) {
	value := ListValue(TextValue(strings.Repeat("x", 1024)))
	ctx := NewEvaluationContextWithLimits(nil, 100, 128)

	if _, ok, err := eagerCompositeFingerprintWithContext(value, ctx); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("fingerprint = (ok=%t, err=%v), want byte-limit error", ok, err)
	}
	if got := ctx.BytesConsumed(); got != 128 {
		t.Fatalf("bytes consumed = %d, want only the initial 128-byte encoder reservation", got)
	}
}


// Rational formatting must not start when its encoded destination cannot
// reserve the required Builder growth.
func TestEagerCompositeFingerprintPreflightsRationalEncoderBeforeFormatting(t *testing.T) {
	rational := new(big.Rat).SetFrac(
		new(big.Int).Lsh(big.NewInt(1), 4096),
		new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 2048), big.NewInt(1)),
	)
	value := ListValue(NumberValue(rational))
	ctx := NewEvaluationContextWithLimits(nil, 100, 128)

	if _, ok, err := eagerCompositeFingerprintWithContext(value, ctx); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("fingerprint = (ok=%t, err=%v), want encoder byte-limit error", ok, err)
	}
	if got := ctx.BytesConsumed(); got != 128 {
		t.Fatalf("bytes consumed = %d, want only initial encoder reservation before formatting", got)
	}
}


// Nested Record copies are separate scratch allocations and must each be
// reserved before their corresponding shallow copy is made.
func TestEagerCompositeFingerprintReservesNestedRecordSortScratch(t *testing.T) {
	inner, err := RecordValue(
		RecordField{Name: "b", Value: NumberFromInt64(2)},
		RecordField{Name: "a", Value: NumberFromInt64(1)},
	)
	if err != nil {
		t.Fatal(err)
	}
	outer, err := RecordValue(RecordField{Name: "nested", Value: inner})
	if err != nil {
		t.Fatal(err)
	}

	oneRecordScratch := distinctFingerprintRecordFieldScratchBytes
	limit := int64(128) + oneRecordScratch*3 - 1
	ctx := NewEvaluationContextWithLimits(nil, 100, limit)
	if _, ok, err := eagerCompositeFingerprintWithContext(outer, ctx); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("fingerprint = (ok=%t, err=%v), want nested Record scratch byte-limit error", ok, err)
	}
	wantConsumed := int64(128) + oneRecordScratch
	if got := ctx.BytesConsumed(); got != wantConsumed {
		t.Fatalf("bytes consumed = %d, want %d after reserving only outer Record scratch", got, wantConsumed)
	}
}


func TestEagerCompositeFingerprintCanonicalizesMixedRecordFieldNames(t *testing.T) {
	left, err := RecordValue(
		RecordField{Name: "zeta", Value: NumberFromInt64(1)},
		RecordField{Name: "A", Value: TextValue("upper")},
		RecordField{Name: "ä", Value: LogicalValue(true)},
		RecordField{Name: "a", Value: TextValue("lower")},
	)
	if err != nil {
		t.Fatal(err)
	}
	right, err := RecordValue(
		RecordField{Name: "a", Value: TextValue("lower")},
		RecordField{Name: "ä", Value: LogicalValue(true)},
		RecordField{Name: "A", Value: TextValue("upper")},
		RecordField{Name: "zeta", Value: NumberFromInt64(1)},
	)
	if err != nil {
		t.Fatal(err)
	}
	leftFingerprint, leftOK := eagerCompositeFingerprint(left)
	rightFingerprint, rightOK := eagerCompositeFingerprint(right)
	if !leftOK || !rightOK || leftFingerprint != rightFingerprint {
		t.Fatalf("reordered mixed-name Records produced different fingerprints: (%t, %q), (%t, %q)",
			leftOK, leftFingerprint, rightOK, rightFingerprint)
	}
	equal, err := valuesEqualWithContext(left, right, NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("Record equality = (%t, %v), want true", equal, err)
	}
}


func TestEagerRecordFingerprintSkipsCanonicalSortScratch(t *testing.T) {
	canonical := recordValueForFingerprintTest(t,
		RecordField{Name: "a", Value: NumberFromInt64(1)},
		RecordField{Name: "b", Value: NumberFromInt64(2)},
	)
	ctx := NewEvaluationContextWithLimits(nil, 100, 128)
	if _, ok, err := eagerCompositeFingerprintWithContext(canonical, ctx); err != nil || !ok {
		t.Fatalf("canonical Record fingerprint = (ok=%t, err=%v), want success without sort scratch", ok, err)
	}
	if got := ctx.BytesConsumed(); got != 128 {
		t.Fatalf("canonical Record consumed %d bytes, want only initial 128-byte encoder reservation", got)
	}
}

func TestEagerRecordFingerprintStillBudgetsUnsortedCopy(t *testing.T) {
	unsorted := recordValueForFingerprintTest(t,
		RecordField{Name: "b", Value: NumberFromInt64(2)},
		RecordField{Name: "a", Value: NumberFromInt64(1)},
	)
	ctx := NewEvaluationContextWithLimits(nil, 100, 128)
	if _, ok, err := eagerCompositeFingerprintWithContext(unsorted, ctx); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("unsorted Record fingerprint = (ok=%t, err=%v), want sort scratch byte-limit error", ok, err)
	}
	if got := ctx.BytesConsumed(); got != 128 {
		t.Fatalf("unsorted Record consumed %d bytes, want no unreserved sort allocation", got)
	}
}
