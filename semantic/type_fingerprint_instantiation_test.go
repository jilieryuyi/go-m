package semantic

import "testing"

func TestInstantiationFingerprintSeparatesAmbiguousDisplaySignatures(t *testing.T) {
	// Type.String is intended for diagnostics, not serialization. These two
	// shapes deliberately render identically if parameter names are concatenated
	// without boundaries, but they have different callable arity/contracts.
	left := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "x: text, y", Type: primitive("number")}},
		Return: typePointer(primitive("logical")),
	}
	right := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "x", Type: primitive("text")},
			{Name: "y", Type: primitive("number")},
		},
		Return: typePointer(primitive("logical")),
	}
	if left.String() != right.String() {
		t.Fatalf("fixture should expose display-string ambiguity: left=%q right=%q", left.String(), right.String())
	}
	if string(encodeTypeFingerprint(left)) == string(encodeTypeFingerprint(right)) {
		t.Fatal("structural fingerprint unexpectedly treats different arities as equal")
	}
	if string(encodeInstantiationTypeFingerprint(left)) == string(encodeInstantiationTypeFingerprint(right)) {
		t.Fatal("materialization fingerprint collided for distinct named-argument contracts")
	}
	if genericInstantiationKey(left, nil) == genericInstantiationKey(right, nil) {
		t.Fatal("generic instantiation cache key collided for ambiguous display signatures")
	}
}

func TestInstantiationFingerprintRetainsNestedParameterNamesAndCanonicalFields(t *testing.T) {
	makeSignature := func(parameterName string, fields []TypeField) Type {
		callback := Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: parameterName, Type: Type{Kind: TypeRecord, Fields: fields}}},
			Return: typePointer(primitive("logical")),
		}
		return Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "callback", Type: callback}},
			Return: typePointer(callback),
		}
	}
	fieldsA := []TypeField{{Name: "z", Type: primitive("text")}, {Name: "a", Type: primitive("number")}}
	fieldsB := []TypeField{{Name: "a", Type: primitive("number")}, {Name: "z", Type: primitive("text")}}
	left := makeSignature("leftName", fieldsA)
	right := makeSignature("rightName", fieldsB)
	if string(encodeTypeFingerprint(left)) != string(encodeTypeFingerprint(right)) {
		t.Fatal("ordinary structural fingerprint should ignore parameter names and record field order")
	}
	if string(encodeInstantiationTypeFingerprint(left)) == string(encodeInstantiationTypeFingerprint(right)) {
		t.Fatal("materialization fingerprint must retain nested function parameter names")
	}
	sameNameDifferentOrder := makeSignature("leftName", fieldsB)
	if string(encodeInstantiationTypeFingerprint(left)) != string(encodeInstantiationTypeFingerprint(sameNameDifferentOrder)) {
		t.Fatal("materialization fingerprint should canonicalize record field order")
	}
}
