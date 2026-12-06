package semantic

import (
	"errors"
	"testing"
)

func genericTestFunction(parameter, result Type) Type {
	return Type{Kind:TypeFunction,
		Parameters:[]FunctionTypeParameter{{Name:"value",Type:parameter}},
		Return:typePointer(result),
	}
}

func TestGenericSignatureInstantiateAndEnforceBounds(t *testing.T) {
	variable := Type{Kind:TypeVariable,Name:"T"}
	upper := primitive("number")
	signature := GenericSignature{
		Parameters:[]GenericParameter{{Name:"T",UpperBound:&upper}},
		Function:genericTestFunction(variable,variable),
	}
	actual := genericTestFunction(primitive("number"),primitive("number"))
	instantiated, substitution, err := signature.Instantiate(actual)
	if err != nil { t.Fatalf("Instantiate() error = %v",err) }
	if instantiated.Return == nil || instantiated.Return.Kind != TypePrimitive || instantiated.Return.Name != "number" {
		t.Fatalf("instantiated return = %v, want number",instantiated)
	}
	if got := substitution["T"]; got.Kind != TypePrimitive || got.Name != "number" {
		t.Fatalf("substitution[T] = %v, want number",got)
	}
}

func TestGenericSignatureRejectsBoundViolation(t *testing.T) {
	variable := Type{Kind:TypeVariable,Name:"T"}
	upper := primitive("number")
	signature := GenericSignature{
		Parameters:[]GenericParameter{{Name:"T",UpperBound:&upper}},
		Function:genericTestFunction(variable,variable),
	}
	actual := genericTestFunction(primitive("text"),primitive("text"))
	_,_,err := signature.Instantiate(actual)
	var signatureErr *GenericSignatureError
	if !errors.As(err,&signatureErr) {
		t.Fatalf("Instantiate() error = %v, want GenericSignatureError",err)
	}
	if signatureErr.Variable != "T" {
		t.Fatalf("error variable = %q, want T",signatureErr.Variable)
	}
}

func TestGenericSignatureValidateRejectsDuplicateAndFreeBinders(t *testing.T) {
	variable := Type{Kind:TypeVariable,Name:"T"}
	duplicate := GenericSignature{
		Parameters:[]GenericParameter{{Name:"T"},{Name:"T"}},
		Function:genericTestFunction(variable,variable),
	}
	if err := duplicate.Validate(); err == nil {
		t.Fatal("Validate() accepted duplicate binder")
	}
	free := Type{Kind:TypeVariable,Name:"U"}
	unbound := GenericSignature{
		Parameters:[]GenericParameter{{Name:"T"}},
		Function:genericTestFunction(free,free),
	}
	if err := unbound.Validate(); err == nil {
		t.Fatal("Validate() accepted unbound function variable")
	}
}

func TestGenericSignatureRejectsInconsistentBounds(t *testing.T) {
	variable := Type{Kind:TypeVariable,Name:"T"}
	lower, upper := primitive("text"), primitive("number")
	signature := GenericSignature{
		Parameters:[]GenericParameter{{Name:"T",LowerBound:&lower,UpperBound:&upper}},
		Function:genericTestFunction(variable,variable),
	}
	if err := signature.Validate(); err == nil {
		t.Fatal("Validate() accepted incompatible lower and upper bounds")
	}
}

func TestGenericSignatureInstantiationReturnsDetachedTypes(t *testing.T) {
	variable := Type{Kind:TypeVariable,Name:"T"}
	signature := GenericSignature{
		Parameters:[]GenericParameter{{Name:"T"}},
		Function:genericTestFunction(variable,variable),
	}
	actual := genericTestFunction(primitive("number"),primitive("number"))
	instantiated, substitution, err := signature.Instantiate(actual)
	if err != nil { t.Fatal(err) }
	substitution["T"] = primitive("text")
	if instantiated.Return == nil || instantiated.Return.Name != "number" {
		t.Fatalf("instantiated type changed with substitution mutation: %v",instantiated)
	}
}

func genericTestPairFunction(first, second, result Type) Type {
	return Type{Kind:TypeFunction,
		Parameters:[]FunctionTypeParameter{
			{Name:"first",Type:first},
			{Name:"second",Type:second},
		},
		Return:typePointer(result),
	}
}

// Bounds can refer to other binders. They are resolved only after all
// substitutions have been collected, so declaration order is irrelevant.
func TestGenericSignatureResolvesDependentBoundsAcrossBinders(t *testing.T) {
	tVar := Type{Kind:TypeVariable,Name:"T"}
	uVar := Type{Kind:TypeVariable,Name:"U"}
	number := primitive("number")
	signature := GenericSignature{
		Parameters:[]GenericParameter{
			{Name:"T",LowerBound:&uVar,UpperBound:&number},
			{Name:"U",UpperBound:&number},
		},
		Function:genericTestPairFunction(tVar,uVar,tVar),
	}
	actual := genericTestPairFunction(number,number,number)
	instantiated,substitution,err := signature.Instantiate(actual)
	if err != nil { t.Fatalf("Instantiate() error = %v",err) }
	for _, name := range []string{"T","U"} {
		if got:=substitution[name]; got.Kind!=TypePrimitive||got.Name!="number" {
			t.Fatalf("substitution[%s] = %v, want number",name,got)
		}
	}
	if instantiated.Return==nil||instantiated.Return.Name!="number" {
		t.Fatalf("instantiated return = %v, want number",instantiated)
	}
}

func TestGenericSignatureRejectsDependentBoundViolation(t *testing.T) {
	tVar := Type{Kind:TypeVariable,Name:"T"}
	uVar := Type{Kind:TypeVariable,Name:"U"}
	number,textType := primitive("number"),primitive("text")
	signature := GenericSignature{
		Parameters:[]GenericParameter{
			{Name:"T",LowerBound:&uVar,UpperBound:&number},
			{Name:"U"},
		},
		Function:genericTestPairFunction(tVar,uVar,tVar),
	}
	actual := genericTestPairFunction(number,textType,number)
	_,_,err := signature.Instantiate(actual)
	if err==nil { t.Fatal("Instantiate() accepted U=text as lower bound of T=number") }
}

func TestGenericSignatureBoundDiagnosticsIgnoreBinderOrder(t *testing.T) {
	tVar := Type{Kind:TypeVariable,Name:"T"}
	uVar := Type{Kind:TypeVariable,Name:"U"}
	number := primitive("number")
	function := genericTestPairFunction(tVar,uVar,tVar)
	actual := genericTestPairFunction(primitive("text"),primitive("text"),primitive("text"))
	first := GenericSignature{
		Parameters:[]GenericParameter{{Name:"T",UpperBound:&number},{Name:"U",UpperBound:&number}},
		Function:function,
	}
	reversed := GenericSignature{
		Parameters:[]GenericParameter{{Name:"U",UpperBound:&number},{Name:"T",UpperBound:&number}},
		Function:function,
	}
	_,_,firstErr := first.Instantiate(actual)
	_,_,reversedErr := reversed.Instantiate(actual)
	var firstSignatureErr,reversedSignatureErr *GenericSignatureError
	if !errors.As(firstErr,&firstSignatureErr)||!errors.As(reversedErr,&reversedSignatureErr) {
		t.Fatalf("expected generic signature errors, got %v and %v",firstErr,reversedErr)
	}
	if firstSignatureErr.Variable!="T"||reversedSignatureErr.Variable!="T" {
		t.Fatalf("diagnostic variables = %q and %q, want stable T",firstSignatureErr.Variable,reversedSignatureErr.Variable)
	}
}
