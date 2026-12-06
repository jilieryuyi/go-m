package semantic

import "testing"

func TestLeastUpperBoundBasicLaws(t *testing.T) {
	number := primitive("number")
	textType := primitive("text")
	if !TypesEqual(LeastUpperBound(number, number), number) { t.Fatal("LUB must be idempotent") }
	if !TypesEqual(LeastUpperBound(number, textType), LeastUpperBound(textType, number)) { t.Fatal("LUB must be commutative") }
	if !IsAssignable(number, LeastUpperBound(number, textType)) || !IsAssignable(textType, LeastUpperBound(number, textType)) {
		t.Fatal("LUB must accept both operands")
	}
}

func TestGreatestLowerBoundBasicLaws(t *testing.T) {
	number := primitive("number")
	textType := primitive("text")
	if !TypesEqual(GreatestLowerBound(number, number), number) { t.Fatal("GLB must be idempotent") }
	if GreatestLowerBound(number, textType).Kind != TypeNever { t.Fatal("disjoint primitives must intersect to never") }
	if !TypesEqual(GreatestLowerBound(number, AnyType()), number) { t.Fatal("intersection with any must retain the narrower operand") }
	if !IsAssignable(GreatestLowerBound(number, AnyType()), number) { t.Fatal("GLB must be assignable to both operands") }
}

func TestGreatestLowerBoundNullableIntersection(t *testing.T) {
	number := NullableType(primitive("number"))
	textType := NullableType(primitive("text"))
	intersection := GreatestLowerBound(number, textType)
	if intersection.Kind != TypeNull { t.Fatalf("incompatible nullable domains should intersect at null, got %s", intersection.String()) }
	if !IsAssignable(intersection, number) || !IsAssignable(intersection, textType) { t.Fatal("nullable intersection must be assignable to both operands") }
}

func TestGreatestLowerBoundOpenRecordIntersection(t *testing.T) {
	left := Type{Kind:TypeRecord, Open:true, Fields:[]TypeField{{Name:"id", Type:primitive("number")}}}
	right := Type{Kind:TypeRecord, Open:true, Fields:[]TypeField{{Name:"name", Type:primitive("text")}}}
	intersection := GreatestLowerBound(left, right)
	if intersection.Kind != TypeRecord || len(intersection.Fields) != 2 || !intersection.Open { t.Fatalf("unexpected open record intersection: %s", intersection.String()) }
	if !IsAssignable(intersection, left) || !IsAssignable(intersection, right) { t.Fatal("record intersection must satisfy both operands") }
}

func TestGreatestLowerBoundClosedRecordIntersection(t *testing.T) {
	left := Type{Kind:TypeRecord, Fields:[]TypeField{{Name:"id", Type:primitive("number")}}}
	right := Type{Kind:TypeRecord, Fields:[]TypeField{{Name:"name", Type:primitive("text")}}}
	if got := GreatestLowerBound(left, right); got.Kind != TypeNever { t.Fatalf("different closed record shapes must be disjoint, got %s", got.String()) }
}

func TestGreatestLowerBoundClosedAndOpenRecordIntersection(t *testing.T) {
	closed := Type{Kind:TypeRecord, Fields:[]TypeField{{Name:"id", Type:primitive("number")}}}
	open := Type{Kind:TypeRecord, Open:true, Fields:[]TypeField{{Name:"id", Type:primitive("number")}, {Name:"tag", Type:primitive("text"), Optional:true}}}
	intersection := GreatestLowerBound(closed, open)
	if intersection.Kind != TypeRecord || intersection.Open || len(intersection.Fields) != 1 { t.Fatalf("unexpected closed/open intersection: %s", intersection.String()) }
	if !IsAssignable(intersection, closed) || !IsAssignable(intersection, open) { t.Fatal("closed/open intersection must satisfy both operands") }
}

func TestGreatestLowerBoundClosedRecordsRequireExactFieldNames(t *testing.T) {
	left := Type{Kind:TypeRecord, Fields:[]TypeField{{Name:"id", Type:primitive("number")}}}
	right := Type{Kind:TypeRecord, Fields:[]TypeField{{Name:"name", Type:primitive("number")}}}
	if got := GreatestLowerBound(left, right); got.Kind != TypeNever {
		t.Fatalf("closed records with different field names must be disjoint, got %s", got.String())
	}
}

func TestGreatestLowerBoundDisjointListsRetainsEmptyList(t *testing.T) {
	numberList := Type{Kind: TypeList, Item: typePointer(primitive("number"))}
	textList := Type{Kind: TypeList, Item: typePointer(primitive("text"))}

	got := GreatestLowerBound(numberList, textList)
	if got.Kind != TypeList || got.Item == nil || got.Item.Kind != TypeNever {
		t.Fatalf("GLB(list<number>, list<text>) = %s, want list<never>", got)
	}
	if !IsAssignable(got, numberList) || !IsAssignable(got, textList) {
		t.Fatalf("list<never> lower bound %s must be assignable to both list operands", got)
	}
	if GreatestLowerBound(numberList, textList).Kind == TypeNever {
		t.Fatal("disjoint element domains do not make the list domains disjoint: the empty list remains")
	}
}

func TestGreatestLowerBoundNestedDisjointListsRetainsEmptyContainers(t *testing.T) {
	numberLists := Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeList, Item: typePointer(primitive("number"))})}
	textLists := Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeList, Item: typePointer(primitive("text"))})}

	got := GreatestLowerBound(numberLists, textLists)
	if got.Kind != TypeList || got.Item == nil || got.Item.Kind != TypeList ||
		got.Item.Item == nil || got.Item.Item.Kind != TypeNever {
		t.Fatalf("nested list GLB = %s, want list<list<never>>", got)
	}
	if !IsAssignable(got, numberLists) || !IsAssignable(got, textLists) {
		t.Fatalf("nested lower bound %s must be assignable to both operands", got)
	}
}

func TestGreatestLowerBoundRejectsDuplicateRecordFields(t *testing.T) {
	duplicate := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "id", Type: primitive("number")},
		{Name: "id", Type: primitive("text")},
	}}
	valid := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "id", Type: primitive("number")},
	}}
	if got := GreatestLowerBound(duplicate, valid); got.Kind != TypeNever {
		t.Fatalf("GLB with duplicate record fields = %s, want never", got)
	}
	if got := GreatestLowerBound(valid, duplicate); got.Kind != TypeNever {
		t.Fatalf("reverse GLB with duplicate record fields = %s, want never", got)
	}
}

func TestGreatestLowerBoundDisjointTablesRetainsEmptyTable(t *testing.T) {
	numberRow := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "number", Type: primitive("number")}}}
	textRow := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "text", Type: primitive("text")}}}
	numberTable := Type{Kind: TypeTable, Row: typePointer(numberRow)}
	textTable := Type{Kind: TypeTable, Row: typePointer(textRow)}

	got := GreatestLowerBound(numberTable, textTable)
	if got.Kind != TypeTable || got.Row == nil || got.Row.Kind != TypeNever {
		t.Fatalf("GLB(table<number-row>, table<text-row>) = %s, want table<never>", got)
	}
	if !IsAssignable(got, numberTable) || !IsAssignable(got, textTable) {
		t.Fatalf("empty-table lower bound %s must be assignable to both table operands", got)
	}
}

func TestGreatestLowerBoundNestedTablesRetainsEmptyTableAtEachLevel(t *testing.T) {
	numberRow := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "number", Type: primitive("number")}}}
	textRow := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "text", Type: primitive("text")}}}
	numberTable := Type{Kind: TypeTable, Row: typePointer(numberRow)}
	textTable := Type{Kind: TypeTable, Row: typePointer(textRow)}
	left := Type{Kind: TypeList, Item: typePointer(numberTable)}
	right := Type{Kind: TypeList, Item: typePointer(textTable)}

	got := GreatestLowerBound(left, right)
	if got.Kind != TypeList || got.Item == nil || got.Item.Kind != TypeTable ||
		got.Item.Row == nil || got.Item.Row.Kind != TypeNever {
		t.Fatalf("nested container GLB = %s, want list<table<never>>", got)
	}
	if !IsAssignable(got, left) || !IsAssignable(got, right) {
		t.Fatalf("nested empty-table lower bound %s must satisfy both operands", got)
	}
}

func TestGreatestLowerBoundTableLaws(t *testing.T) {
	numberRow := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: primitive("number")}}}
	textRow := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: primitive("text")}}}
	openNumberRow := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{{Name: "value", Type: primitive("number")}}}
	values := []Type{
		{Kind: TypeTable, Row: typePointer(numberRow)},
		{Kind: TypeTable, Row: typePointer(textRow)},
		{Kind: TypeTable, Row: typePointer(openNumberRow)},
		{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Open: true})},
	}
	for i, left := range values {
		if got := GreatestLowerBound(left, left); !TypesEqual(got, left) {
			t.Errorf("table GLB idempotence[%d]: got %s, want %s", i, got, left)
		}
		for j, right := range values {
			lr := GreatestLowerBound(left, right)
			rl := GreatestLowerBound(right, left)
			if !IsAssignable(lr, rl) || !IsAssignable(rl, lr) {
				t.Errorf("table GLB commutativity[%d,%d]: %s and %s are not equivalent", i, j, lr, rl)
			}
			if !IsAssignable(lr, left) || !IsAssignable(lr, right) {
				t.Errorf("table GLB lower-bound validity[%d,%d]: %s is not below both operands", i, j, lr)
			}
		}
	}
}

func TestGreatestLowerBoundTableAssociativity(t *testing.T) {
	rows := []Type{
		{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: primitive("number")}}},
		{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: primitive("text")}}},
		{Kind: TypeRecord, Open: true, Fields: []TypeField{{Name: "value", Type: primitive("number")}}},
		{Kind: TypeRecord, Open: true},
	}
	tables := make([]Type, len(rows))
	for index, row := range rows {
		tables[index] = Type{Kind: TypeTable, Row: typePointer(row)}
	}
	for i, a := range tables {
		for j, b := range tables {
			for k, c := range tables {
				left := GreatestLowerBound(GreatestLowerBound(a, b), c)
				right := GreatestLowerBound(a, GreatestLowerBound(b, c))
				if !IsAssignable(left, right) || !IsAssignable(right, left) {
					t.Errorf("table GLB associativity[%d,%d,%d]: (%s ∩ %s) ∩ %s = %s; %s ∩ (%s ∩ %s) = %s",
						i, j, k, a, b, c, left, a, b, c, right)
				}
			}
		}
	}
}

func TestGreatestLowerBoundDeepListIsStackSafe(t *testing.T) {
	const depth = 25000
	left := primitive("number")
	right := primitive("text")
	for i := 0; i < depth; i++ {
		left = Type{Kind: TypeList, Item: typePointer(left)}
		right = Type{Kind: TypeList, Item: typePointer(right)}
	}

	got := GreatestLowerBound(left, right)
	for i := 0; i < depth; i++ {
		if got.Kind != TypeList || got.Item == nil {
			t.Fatalf("intersection lost list layer %d at depth %d", i, depth)
		}
		got = *got.Item
	}
	if got.Kind != TypeNever {
		t.Fatalf("deep list leaf = %s, want never", got)
	}
}

func TestGreatestLowerBoundDeepRecordIsStackSafe(t *testing.T) {
	const depth = 12000
	left := primitive("number")
	right := primitive("text")
	for i := 0; i < depth; i++ {
		left = Type{Kind: TypeRecord, Open: true, Fields: []TypeField{{Name: "next", Type: left}}}
		right = Type{Kind: TypeRecord, Open: true, Fields: []TypeField{{Name: "next", Type: right}}}
	}

	got := GreatestLowerBound(left, right)
	for i := 0; i < depth; i++ {
		if got.Kind != TypeRecord || len(got.Fields) != 1 || got.Fields[0].Name != "next" {
			t.Fatalf("intersection lost record layer %d at depth %d", i, depth)
		}
		got = got.Fields[0].Type
	}
	if got.Kind != TypeNever {
		t.Fatalf("deep record leaf = %s, want never", got)
	}
}

func TestMergeTypesDeepListIsStackSafe(t *testing.T) {
	const depth = 25000
	left := primitive("number")
	right := primitive("text")
	for i := 0; i < depth; i++ {
		left = Type{Kind: TypeList, Item: typePointer(left)}
		right = Type{Kind: TypeList, Item: typePointer(right)}
	}

	got := MergeTypes(left, right)
	for i := 0; i < depth; i++ {
		if got.Kind != TypeList || got.Item == nil {
			t.Fatalf("merged type lost list layer %d at depth %d", i, depth)
		}
		got = *got.Item
	}
	if got.Kind != TypeAny {
		t.Fatalf("deep list leaf = %s, want any", got)
	}
}

func TestMergeTypesDeepRecordIsStackSafe(t *testing.T) {
	const depth = 12000
	left := primitive("number")
	right := primitive("text")
	for i := 0; i < depth; i++ {
		left = Type{Kind: TypeRecord, Open: true, Fields: []TypeField{{Name: "next", Type: left}}}
		right = Type{Kind: TypeRecord, Open: true, Fields: []TypeField{{Name: "next", Type: right}}}
	}

	got := MergeTypes(left, right)
	for i := 0; i < depth; i++ {
		if got.Kind != TypeRecord || len(got.Fields) != 1 || got.Fields[0].Name != "next" {
			t.Fatalf("merged type lost record layer %d at depth %d", i, depth)
		}
		got = got.Fields[0].Type
	}
	if got.Kind != TypeAny {
		t.Fatalf("deep record leaf = %s, want any", got)
	}
}

func TestMergeTypesDeepFunctionReturnsAreStackSafe(t *testing.T) {
	const depth = 8000
	left := primitive("number")
	right := primitive("text")
	for i := 0; i < depth; i++ {
		left = Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "x", Type: primitive("number")}},
			Return: typePointer(left)}
		right = Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "x", Type: primitive("number")}},
			Return: typePointer(right)}
	}

	got := MergeTypes(left, right)
	for i := 0; i < depth; i++ {
		if got.Kind != TypeFunction || len(got.Parameters) != 1 || got.Return == nil {
			t.Fatalf("merged type lost function layer %d at depth %d", i, depth)
		}
		got = *got.Return
	}
	if got.Kind != TypeAny {
		t.Fatalf("deep function return leaf = %s, want any", got)
	}
}

func TestMeetAndJoinShareStackSafeNullableTraversal(t *testing.T) {
	const depth = 10000
	left := primitive("number")
	right := primitive("text")
	for i := 0; i < depth; i++ {
		left = Type{Kind: TypeNullable, Item: typePointer(left)}
		right = Type{Kind: TypeNullable, Item: typePointer(right)}
	}

	meet := GreatestLowerBound(left, right)
	join := LeastUpperBound(left, right)
	for i := 0; i < depth; i++ {
		if meet.Kind != TypeNullable || meet.Item == nil {
			t.Fatalf("meet lost nullable layer %d at depth %d", i, depth)
		}
		if join.Kind != TypeNullable || join.Item == nil {
			t.Fatalf("join lost nullable layer %d at depth %d", i, depth)
		}
		meet = *meet.Item
		join = *join.Item
	}
	if meet.Kind != TypeNull {
		t.Fatalf("deep nullable meet leaf = %s, want null", meet)
	}
	if join.Kind != TypeAny {
		t.Fatalf("deep nullable join leaf = %s, want any", join)
	}
}

func TestMeetAndJoinStructuralBoundsAcrossSharedWorklist(t *testing.T) {
	number := primitive("number")
	text := primitive("text")
	values := []Type{
		number,
		text,
		NullableType(number),
		Type{Kind: TypeList, Item: typePointer(number)},
		Type{Kind: TypeList, Item: typePointer(text)},
		Type{Kind: TypeRecord, Open: true, Fields: []TypeField{{Name: "id", Type: number}}},
		Type{Kind: TypeRecord, Open: true, Fields: []TypeField{{Name: "id", Type: text}, {Name: "tag", Type: text, Optional: true}}},
		Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "id", Type: number}}})},
	}
	for i, left := range values {
		for j, right := range values {
			meet := GreatestLowerBound(left, right)
			join := LeastUpperBound(left, right)
			if !IsAssignable(meet, left) || !IsAssignable(meet, right) {
				t.Errorf("meet[%d,%d]=%s is not a lower bound of %s and %s", i, j, meet, left, right)
			}
			if !IsAssignable(left, join) || !IsAssignable(right, join) {
				t.Errorf("join[%d,%d]=%s is not an upper bound of %s and %s", i, j, join, left, right)
			}
		}
	}
}
