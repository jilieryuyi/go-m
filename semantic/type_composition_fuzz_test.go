package semantic

import "testing"

func fuzzCompositionType(data []byte, cursor *int, depth int) Type {
	next := byte(0)
	if len(data) > 0 {
		next = data[*cursor%len(data)]
		*cursor++
	}
	if depth <= 0 {
		switch next % 5 {
		case 0:
			return primitive("number")
		case 1:
			return primitive("text")
		case 2:
			return AnyType()
		case 3:
			return UnknownType()
		default:
			return NeverType()
		}
	}

	child := func() Type { return fuzzCompositionType(data, cursor, depth-1) }
	switch next % 9 {
	case 0:
		return primitive("number")
	case 1:
		return NullableType(child())
	case 2:
		value := child()
		return Type{Kind: TypeList, Item: &value}
	case 3:
		value := child()
		return Type{Kind: TypeTable, Row: &value}
	case 4:
		return Type{Kind: TypeRecord, Fields: []TypeField{
			{Name: "a", Type: child(), Optional: next&0x10 != 0},
			{Name: "b", Type: child(), Optional: next&0x20 != 0},
		}, Open: next&0x40 != 0}
	case 5:
		parameter := child()
		result := child()
		return Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "p", Type: parameter, Optional: next&0x10 != 0}},
			Return: typePointer(result),
		}
	case 6:
		return AnyType()
	case 7:
		return UnknownType()
	default:
		return NeverType()
	}
}

func FuzzNestedTypeCompositionIsDeterministicAndAcyclic(f *testing.F) {
	f.Add([]byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11})
	f.Add([]byte{5, 4, 3, 2, 1, 0, 8, 7, 6})
	f.Add([]byte{4, 4, 4, 4, 4, 4, 4, 4})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 128 {
			data = data[:128]
		}
		leftCursor, rightCursor := 0, 1
		left := fuzzCompositionType(data, &leftCursor, 6)
		right := fuzzCompositionType(data, &rightCursor, 6)

		meet, meetOK := narrowerFunctionParameterType(left, right)
		meetAgain, meetAgainOK := narrowerFunctionParameterType(left, right)
		if meetOK != meetAgainOK || (meetOK && !TypesEqual(meet, meetAgain)) {
			t.Fatal("meet result is not deterministic")
		}
		if meetOK {
			if err := ValidateAcyclicType(meet); err != nil {
				t.Fatalf("meet produced a cyclic result: %v", err)
			}
		}

		join, joinOK := joinNestedBranchTypes(left, right)
		joinAgain, joinAgainOK := joinNestedBranchTypes(left, right)
		if joinOK != joinAgainOK || (joinOK && !TypesEqual(join, joinAgain)) {
			t.Fatal("join result is not deterministic")
		}
		if joinOK {
			if err := ValidateAcyclicType(join); err != nil {
				t.Fatalf("join produced a cyclic result: %v", err)
			}
		}
	})
}
