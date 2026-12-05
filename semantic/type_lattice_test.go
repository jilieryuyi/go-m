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
