package runtime

import "testing"

func TestEagerCompositeFingerprintPreservesMEquality(t *testing.T) {
	one,err:=NumberFromString("1.00"); if err!=nil { t.Fatal(err) }
	left,err:=RecordValue(RecordField{Name:"a",Value:ListValue(one,TextValue("x"))},RecordField{Name:"b",Value:LogicalValue(true)}); if err!=nil { t.Fatal(err) }
	right,err:=RecordValue(RecordField{Name:"a",Value:ListValue(NumberFromInt64(1),TextValue("x"))},RecordField{Name:"b",Value:LogicalValue(true)}); if err!=nil { t.Fatal(err) }
	metadata,err:=RecordValue(RecordField{Name:"tag",Value:TextValue("ignored")}); if err!=nil { t.Fatal(err) }
	left,err=left.WithMetadata(metadata); if err!=nil { t.Fatal(err) }
	a,aok:=eagerCompositeFingerprint(left); b,bok:=eagerCompositeFingerprint(right)
	if !aok || !bok || a!=b { t.Fatalf("equal values have different fingerprints: %t %t",aok,bok) }
}

func TestEagerCompositeFingerprintPreservesRecordFieldOrder(t *testing.T) {
	a,_:=RecordValue(RecordField{Name:"a",Value:NumberFromInt64(1)},RecordField{Name:"b",Value:NumberFromInt64(2)})
	b,_:=RecordValue(RecordField{Name:"b",Value:NumberFromInt64(2)},RecordField{Name:"a",Value:NumberFromInt64(1)})
	af,aok:=eagerCompositeFingerprint(a); bf,bok:=eagerCompositeFingerprint(b)
	if !aok || !bok || af==bf { t.Fatal("fingerprint did not preserve Record field order") }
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
	if found,err:=set.contains(candidate,NewEvaluationContext(),&cursor); err!=ErrEvaluationRowLimit || found { t.Fatalf("first lookup=(%t,%v)",found,err) }
	if cursor!=0 { t.Fatalf("cursor=%d, want 0 (lazy fallback cursor)",cursor) }
	if found,err:=set.contains(candidate,NewEvaluationContext(),&cursor); err!=nil || !found { t.Fatalf("retry=(%t,%v)",found,err) }
}

func TestListValueSetFingerprintTraversalHonorsRowBudgetAndRetries(t *testing.T) {
	set:=&listValueSet{}
	set.add(ListValue(NumberFromInt64(1)))
	candidate:=ListValue(NumberFromInt64(1))
	cursor:=0
	limited:=NewEvaluationContextWithRowLimit(nil,1)
	if found,err:=set.contains(candidate,limited,&cursor); err!=ErrEvaluationRowLimit || found {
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
