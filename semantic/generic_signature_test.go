package semantic

import (
	"errors"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/token"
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

func TestGenericSignatureDependentBoundsComposeNullableListRecordAndTable(t *testing.T) {
	uVar := Type{Kind:TypeVariable,Name:"U"}
	nullableU := NullableType(uVar)
	listU := Type{Kind:TypeList,Item:typePointer(nullableU)}
	row := Type{Kind:TypeRecord,Fields:[]TypeField{
		{Name:"values",Type:listU},
	}}
	table := Type{Kind:TypeTable,Row:typePointer(row)}
	bound := Type{Kind:TypeRecord,Fields:[]TypeField{
		{Name:"data",Type:table},
	}}
	tVar := Type{Kind:TypeVariable,Name:"T"}
	signature := GenericSignature{
		Parameters:[]GenericParameter{
			{Name:"T",UpperBound:&bound},
			{Name:"U"},
		},
		Function:genericTestPairFunction(tVar,uVar,tVar),
	}

	number := primitive("number")
	actualList := Type{Kind:TypeList,Item:typePointer(NullableType(number))}
	actualRow := Type{Kind:TypeRecord,Fields:[]TypeField{
		{Name:"values",Type:actualList},
	}}
	actualTable := Type{Kind:TypeTable,Row:typePointer(actualRow)}
	actualRecord := Type{Kind:TypeRecord,Fields:[]TypeField{
		{Name:"data",Type:actualTable},
	}}
	actual := genericTestPairFunction(actualRecord,number,actualRecord)
	instantiated,substitution,err := signature.Instantiate(actual)
	if err != nil { t.Fatalf("Instantiate() error = %v",err) }
	if got:=substitution["U"]; got.Kind!=TypePrimitive||got.Name!="number" {
		t.Fatalf("substitution[U] = %v, want number",got)
	}
	if instantiated.Return==nil||instantiated.Return.Kind!=TypeRecord {
		t.Fatalf("instantiated return = %v, want concrete record",instantiated)
	}
}

func TestGenericSignatureRejectsNestedDependentBoundViolation(t *testing.T) {
	uVar := Type{Kind:TypeVariable,Name:"U"}
	listU := Type{Kind:TypeList,Item:typePointer(uVar)}
	bound := Type{Kind:TypeRecord,Fields:[]TypeField{
		{Name:"items",Type:listU},
	}}
	tVar := Type{Kind:TypeVariable,Name:"T"}
	signature := GenericSignature{
		Parameters:[]GenericParameter{
			{Name:"T",UpperBound:&bound},
			{Name:"U"},
		},
		Function:genericTestPairFunction(tVar,uVar,tVar),
	}
	actualRecord := Type{Kind:TypeRecord,Fields:[]TypeField{
		{Name:"items",Type:Type{Kind:TypeList,Item:typePointer(primitive("text"))}},
	}}
	actual := genericTestPairFunction(actualRecord,primitive("number"),actualRecord)
	if _,_,err:=signature.Instantiate(actual); err==nil {
		t.Fatal("Instantiate() accepted nested list bound violation")
	}
}


func TestGenericSignatureInstantiationUsesVarianceAwareConstraintSolver(t *testing.T) {
	tVar := Type{Kind:TypeVariable,Name:"T"}
	callbackPattern := genericTestFunction(tVar,tVar)
	pattern := genericTestFunction(callbackPattern,primitive("number"))
	callbackActual := genericTestFunction(primitive("text"),primitive("number"))
	actual := genericTestFunction(callbackActual,primitive("number"))
	signature := GenericSignature{
		Parameters:[]GenericParameter{{Name:"T"}},
		Function:pattern,
	}
	_,_,err := signature.Instantiate(actual)
	var constraintErr *GenericConstraintError
	if !errors.As(err,&constraintErr) {
		t.Fatalf("Instantiate() error = %v, want variance constraint conflict",err)
	}
	if constraintErr.Variable!="T" || constraintErr.Constraint!="lower bound is not assignable to upper bound" {
		t.Fatalf("unexpected variance diagnostic: %#v",constraintErr)
	}
}

func TestGenericSignatureInstantiateCachedSharesConstraintSolverResults(t *testing.T) {
	tVar := Type{Kind:TypeVariable,Name:"T"}
	signature := GenericSignature{
		Parameters:[]GenericParameter{{Name:"T"}},
		Function:genericTestFunction(tVar,tVar),
	}
	actual := genericTestFunction(primitive("number"),primitive("number"))
	cache := NewGenericInferenceCache(8)
	for attempt:=0;attempt<2;attempt++ {
		instantiated,substitution,err:=signature.InstantiateCached(actual,cache)
		if err!=nil { t.Fatalf("attempt %d: %v",attempt,err) }
		if instantiated.Return==nil || instantiated.Return.Name!="number" || substitution["T"].Name!="number" {
			t.Fatalf("attempt %d produced %v / %v",attempt,instantiated,substitution)
		}
	}
	stats:=cache.Stats()
	if stats.SolveCalls!=1 || stats.Hits!=1 {
		t.Fatalf("cache stats = %#v, want one solve and one hit",stats)
	}
}


func TestGenericSignatureInstantiationCompletesUpperOnlyVariableStructurally(t *testing.T) {
	tVar := Type{Kind:TypeVariable,Name:"T"}
	callbackPattern := genericTestFunction(tVar,primitive("number"))
	pattern := genericTestFunction(callbackPattern,primitive("number"))
	callbackActual := genericTestFunction(primitive("text"),primitive("number"))
	actual := genericTestFunction(callbackActual,primitive("number"))
	signature := GenericSignature{
		Parameters:[]GenericParameter{{Name:"T"}},
		Function:pattern,
	}
	instantiated,substitution,err:=signature.Instantiate(actual)
	if err!=nil { t.Fatalf("Instantiate() error = %v",err) }
	if got:=substitution["T"];got.Kind!=TypePrimitive||got.Name!="text" {
		t.Fatalf("substitution[T] = %v, want text from upper-only structural completion",got)
	}
	if instantiated.Parameters[0].Type.Parameters[0].Type.Name!="text" {
		t.Fatalf("instantiated callback parameter = %v, want text",instantiated.Parameters[0].Type.Parameters[0].Type)
	}
}


// Generic signatures are public semantic inputs. Reject recursive type graphs
// before free-variable traversal, constraint collection, or substitution.
func TestGenericSignatureValidateRejectsRecursiveFunctionType(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	recursive := Type{Kind: TypeList}
	recursive.Item = &recursive
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}},
		Function: genericTestFunction(recursive, variable),
	}
	if err := signature.Validate(); err == nil {
		t.Fatal("Validate() accepted a recursive function type")
	}
}

func TestGenericSignatureValidateRejectsRecursiveDependentBound(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	recursive := Type{Kind: TypeList}
	recursive.Item = &recursive
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T", UpperBound: &recursive}},
		Function: genericTestFunction(variable, variable),
	}
	var signatureErr *GenericSignatureError
	if err := signature.Validate(); !errors.As(err, &signatureErr) {
		t.Fatalf("Validate() error = %v, want GenericSignatureError", err)
	}
	if signatureErr.Variable != "T" {
		t.Fatalf("error variable = %q, want T", signatureErr.Variable)
	}
}

func TestGenericSignatureInstantiateRejectsRecursiveActualType(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}},
		Function: genericTestFunction(variable, variable),
	}
	recursive := Type{Kind: TypeList}
	recursive.Item = &recursive
	actual := genericTestFunction(recursive, recursive)
	var signatureErr *GenericSignatureError
	if _, _, err := signature.Instantiate(actual); !errors.As(err, &signatureErr) {
		t.Fatalf("Instantiate() error = %v, want GenericSignatureError", err)
	}
}


// Optional generic parameters contribute their underlying value type as
// evidence; the implicit nullability of the parameter domain must not leak
// into the inferred type variable.
func TestGenericSignatureOptionalParameterInfersUnderlyingType(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}},
		Function: Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "value", Type: variable, Optional: true}},
			Return: typePointer(variable),
		},
	}
	actual := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number"), Optional: true}},
		Return: typePointer(primitive("number")),
	}
	instantiated, substitution, err := signature.Instantiate(actual)
	if err != nil {
		t.Fatalf("Instantiate() error = %v", err)
	}
	if got := substitution["T"]; got.Kind != TypePrimitive || got.Name != "number" {
		t.Fatalf("substitution[T] = %v, want number (not nullable<number>)", got)
	}
	if instantiated.Return == nil || instantiated.Return.Kind != TypePrimitive || instantiated.Return.Name != "number" {
		t.Fatalf("instantiated return = %v, want number", instantiated.Return)
	}
	if len(instantiated.Parameters) != 1 || !instantiated.Parameters[0].Optional {
		t.Fatalf("instantiated optional parameter metadata lost: %#v", instantiated.Parameters)
	}
}

func TestGenericSignatureOptionalParameterRejectsRequiredActual(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}},
		Function: Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "value", Type: variable, Optional: true}},
			Return: typePointer(variable),
		},
	}
	actual := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number")}},
		Return: typePointer(primitive("number")),
	}
	if _, _, err := signature.Instantiate(actual); err == nil {
		t.Fatal("Instantiate() accepted a required actual parameter for an optional generic contract")
	}
}


// Distinct binders must collect evidence independently across nested
// parameter positions and both must be substituted throughout the result.
func TestGenericSignatureInfersMultipleBindersAcrossNestedParameters(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	uVar := Type{Kind: TypeVariable, Name: "U"}
	listT := Type{Kind: TypeList, Item: typePointer(tVar)}
	tableU := Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: uVar}}})}
	result := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Items", Type: listT},
		{Name: "Rows", Type: tableU},
	}}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}, {Name: "U"}},
		Function: Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{
				{Name: "items", Type: listT},
				{Name: "rows", Type: tableU},
			},
			Return: typePointer(result),
		},
	}
	number, textType := primitive("number"), primitive("text")
	actualTable := Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: textType}}})}
	actualResult := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Items", Type: Type{Kind: TypeList, Item: typePointer(number)}},
		{Name: "Rows", Type: actualTable},
	}}
	actual := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "items", Type: Type{Kind: TypeList, Item: typePointer(number)}},
			{Name: "rows", Type: actualTable},
		},
		Return: typePointer(actualResult),
	}
	instantiated, substitution, err := signature.Instantiate(actual)
	if err != nil {
		t.Fatalf("Instantiate() error = %v", err)
	}
	if got := substitution["T"]; got.Kind != TypePrimitive || got.Name != "number" {
		t.Fatalf("substitution[T] = %v, want number", got)
	}
	if got := substitution["U"]; got.Kind != TypePrimitive || got.Name != "text" {
		t.Fatalf("substitution[U] = %v, want text", got)
	}
	if instantiated.Return == nil || instantiated.Return.String() != actualResult.String() {
		t.Fatalf("instantiated return = %v, want %v", instantiated.Return, actualResult)
	}
}

func TestGenericSignatureReportsBinderMissingAcrossAllArguments(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}, {Name: "U"}},
		Function: genericTestPairFunction(tVar, primitive("number"), tVar),
	}
	actual := genericTestPairFunction(primitive("number"), primitive("number"), primitive("number"))
	_, _, err := signature.Instantiate(actual)
	var signatureErr *GenericSignatureError
	if !errors.As(err, &signatureErr) {
		t.Fatalf("Instantiate() error = %v, want GenericSignatureError for uninferred U", err)
	}
	if signatureErr.Variable != "U" {
		t.Fatalf("error variable = %q, want U", signatureErr.Variable)
	}
}


// Declared binder-to-binder bounds participate in solving, rather than
// waiting until after inference when one side may have no direct evidence.
func TestGenericSignatureUsesDependentVariableBoundsDuringInference(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	uVar := Type{Kind: TypeVariable, Name: "U"}
	unknown := Type{Kind: TypeUnknown}

	t.Run("lower bound propagates U into T", func(t *testing.T) {
		signature := GenericSignature{
			Parameters: []GenericParameter{
				{Name: "T", LowerBound: typePointer(uVar)},
				{Name: "U"},
			},
			Function: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
				{Name: "t", Type: tVar}, {Name: "u", Type: uVar},
			}, Return: typePointer(primitive("boolean"))},
		}
		actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
			{Name: "t", Type: unknown}, {Name: "u", Type: primitive("number")},
		}, Return: typePointer(primitive("boolean"))}
		_, substitution, err := signature.Instantiate(actual)
		if err != nil { t.Fatalf("Instantiate() error = %v", err) }
		for _, name := range []string{"T", "U"} {
			if got := substitution[name].String(); got != "number" {
				t.Fatalf("substitution[%s] = %s, want number", name, got)
			}
		}
	})

	t.Run("upper bound propagates T into U", func(t *testing.T) {
		signature := GenericSignature{
			Parameters: []GenericParameter{
				{Name: "T"},
				{Name: "U", UpperBound: typePointer(tVar)},
			},
			Function: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
				{Name: "t", Type: tVar}, {Name: "u", Type: uVar},
			}, Return: typePointer(primitive("boolean"))},
		}
		actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
			{Name: "t", Type: primitive("number")}, {Name: "u", Type: unknown},
		}, Return: typePointer(primitive("boolean"))}
		_, substitution, err := signature.Instantiate(actual)
		if err != nil { t.Fatalf("Instantiate() error = %v", err) }
		for _, name := range []string{"T", "U"} {
			if got := substitution[name].String(); got != "number" {
				t.Fatalf("substitution[%s] = %s, want number", name, got)
			}
		}
	})
}


// Structural dependent bounds feed nested generic evidence back into the
// shared solver, including across more than one binder dependency pass.
func TestGenericSignaturePropagatesStructuralDependentBounds(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	uVar := Type{Kind: TypeVariable, Name: "U"}
	vVar := Type{Kind: TypeVariable, Name: "V"}
	list := func(item Type) Type { return Type{Kind: TypeList, Item: typePointer(item)} }
	unknown := Type{Kind: TypeUnknown}

	t.Run("lower bound extracts nested upper evidence", func(t *testing.T) {
		signature := GenericSignature{
			Parameters: []GenericParameter{
				{Name: "T", LowerBound: typePointer(list(uVar))},
				{Name: "U"},
			},
			Function: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
				{Name: "t", Type: tVar}, {Name: "u", Type: uVar},
			}, Return: typePointer(primitive("boolean"))},
		}
		actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
			{Name: "t", Type: list(primitive("number"))}, {Name: "u", Type: primitive("text")},
		}, Return: typePointer(primitive("boolean"))}
		_, _, err := signature.Instantiate(actual)
		var conflict *GenericConstraintError
		if !errors.As(err, &conflict) {
			t.Fatalf("Instantiate() error = %v, want a propagated generic constraint conflict", err)
		}
		if conflict.Variable != "U" || conflict.Constraint != "lower bound is not assignable to upper bound" {
			t.Fatalf("unexpected propagated conflict: %#v", conflict)
		}
		if !strings.Contains(conflict.FirstPath, "parameter.u") || !strings.Contains(conflict.SecondPath, "declared.T.lower") {
			t.Fatalf("propagated conflict lost source paths: %#v", conflict)
		}
	})

	t.Run("upper bound extracts nested lower evidence", func(t *testing.T) {
		signature := GenericSignature{
			Parameters: []GenericParameter{
				{Name: "T"},
				{Name: "U", UpperBound: typePointer(list(vVar))},
				{Name: "V"},
			},
			Function: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
				{Name: "t", Type: tVar}, {Name: "u", Type: uVar}, {Name: "v", Type: vVar},
			}, Return: typePointer(primitive("boolean"))},
		}
		actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
			{Name: "t", Type: primitive("number")}, {Name: "u", Type: list(primitive("text"))}, {Name: "v", Type: unknown},
		}, Return: typePointer(primitive("boolean"))}
		_, substitution, err := signature.Instantiate(actual)
		if err != nil { t.Fatalf("Instantiate() error = %v", err) }
		if got := substitution["V"].String(); got != "text" {
			t.Fatalf("V = %s, want text", got)
		}
	})
}


// Structural dependencies can require multiple solver rounds: the first
// bound infers U, whose own dependent bound then provides evidence for V.
package semantic

import (
	"errors"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/token"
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

func TestGenericSignatureDependentBoundsComposeNullableListRecordAndTable(t *testing.T) {
	uVar := Type{Kind:TypeVariable,Name:"U"}
	nullableU := NullableType(uVar)
	listU := Type{Kind:TypeList,Item:typePointer(nullableU)}
	row := Type{Kind:TypeRecord,Fields:[]TypeField{
		{Name:"values",Type:listU},
	}}
	table := Type{Kind:TypeTable,Row:typePointer(row)}
	bound := Type{Kind:TypeRecord,Fields:[]TypeField{
		{Name:"data",Type:table},
	}}
	tVar := Type{Kind:TypeVariable,Name:"T"}
	signature := GenericSignature{
		Parameters:[]GenericParameter{
			{Name:"T",UpperBound:&bound},
			{Name:"U"},
		},
		Function:genericTestPairFunction(tVar,uVar,tVar),
	}

	number := primitive("number")
	actualList := Type{Kind:TypeList,Item:typePointer(NullableType(number))}
	actualRow := Type{Kind:TypeRecord,Fields:[]TypeField{
		{Name:"values",Type:actualList},
	}}
	actualTable := Type{Kind:TypeTable,Row:typePointer(actualRow)}
	actualRecord := Type{Kind:TypeRecord,Fields:[]TypeField{
		{Name:"data",Type:actualTable},
	}}
	actual := genericTestPairFunction(actualRecord,number,actualRecord)
	instantiated,substitution,err := signature.Instantiate(actual)
	if err != nil { t.Fatalf("Instantiate() error = %v",err) }
	if got:=substitution["U"]; got.Kind!=TypePrimitive||got.Name!="number" {
		t.Fatalf("substitution[U] = %v, want number",got)
	}
	if instantiated.Return==nil||instantiated.Return.Kind!=TypeRecord {
		t.Fatalf("instantiated return = %v, want concrete record",instantiated)
	}
}

func TestGenericSignatureRejectsNestedDependentBoundViolation(t *testing.T) {
	uVar := Type{Kind:TypeVariable,Name:"U"}
	listU := Type{Kind:TypeList,Item:typePointer(uVar)}
	bound := Type{Kind:TypeRecord,Fields:[]TypeField{
		{Name:"items",Type:listU},
	}}
	tVar := Type{Kind:TypeVariable,Name:"T"}
	signature := GenericSignature{
		Parameters:[]GenericParameter{
			{Name:"T",UpperBound:&bound},
			{Name:"U"},
		},
		Function:genericTestPairFunction(tVar,uVar,tVar),
	}
	actualRecord := Type{Kind:TypeRecord,Fields:[]TypeField{
		{Name:"items",Type:Type{Kind:TypeList,Item:typePointer(primitive("text"))}},
	}}
	actual := genericTestPairFunction(actualRecord,primitive("number"),actualRecord)
	if _,_,err:=signature.Instantiate(actual); err==nil {
		t.Fatal("Instantiate() accepted nested list bound violation")
	}
}


func TestGenericSignatureInstantiationUsesVarianceAwareConstraintSolver(t *testing.T) {
	tVar := Type{Kind:TypeVariable,Name:"T"}
	callbackPattern := genericTestFunction(tVar,tVar)
	pattern := genericTestFunction(callbackPattern,primitive("number"))
	callbackActual := genericTestFunction(primitive("text"),primitive("number"))
	actual := genericTestFunction(callbackActual,primitive("number"))
	signature := GenericSignature{
		Parameters:[]GenericParameter{{Name:"T"}},
		Function:pattern,
	}
	_,_,err := signature.Instantiate(actual)
	var constraintErr *GenericConstraintError
	if !errors.As(err,&constraintErr) {
		t.Fatalf("Instantiate() error = %v, want variance constraint conflict",err)
	}
	if constraintErr.Variable!="T" || constraintErr.Constraint!="lower bound is not assignable to upper bound" {
		t.Fatalf("unexpected variance diagnostic: %#v",constraintErr)
	}
}

func TestGenericSignatureInstantiateCachedSharesConstraintSolverResults(t *testing.T) {
	tVar := Type{Kind:TypeVariable,Name:"T"}
	signature := GenericSignature{
		Parameters:[]GenericParameter{{Name:"T"}},
		Function:genericTestFunction(tVar,tVar),
	}
	actual := genericTestFunction(primitive("number"),primitive("number"))
	cache := NewGenericInferenceCache(8)
	for attempt:=0;attempt<2;attempt++ {
		instantiated,substitution,err:=signature.InstantiateCached(actual,cache)
		if err!=nil { t.Fatalf("attempt %d: %v",attempt,err) }
		if instantiated.Return==nil || instantiated.Return.Name!="number" || substitution["T"].Name!="number" {
			t.Fatalf("attempt %d produced %v / %v",attempt,instantiated,substitution)
		}
	}
	stats:=cache.Stats()
	if stats.SolveCalls!=1 || stats.Hits!=1 {
		t.Fatalf("cache stats = %#v, want one solve and one hit",stats)
	}
}


func TestGenericSignatureInstantiationCompletesUpperOnlyVariableStructurally(t *testing.T) {
	tVar := Type{Kind:TypeVariable,Name:"T"}
	callbackPattern := genericTestFunction(tVar,primitive("number"))
	pattern := genericTestFunction(callbackPattern,primitive("number"))
	callbackActual := genericTestFunction(primitive("text"),primitive("number"))
	actual := genericTestFunction(callbackActual,primitive("number"))
	signature := GenericSignature{
		Parameters:[]GenericParameter{{Name:"T"}},
		Function:pattern,
	}
	instantiated,substitution,err:=signature.Instantiate(actual)
	if err!=nil { t.Fatalf("Instantiate() error = %v",err) }
	if got:=substitution["T"];got.Kind!=TypePrimitive||got.Name!="text" {
		t.Fatalf("substitution[T] = %v, want text from upper-only structural completion",got)
	}
	if instantiated.Parameters[0].Type.Parameters[0].Type.Name!="text" {
		t.Fatalf("instantiated callback parameter = %v, want text",instantiated.Parameters[0].Type.Parameters[0].Type)
	}
}


// Generic signatures are public semantic inputs. Reject recursive type graphs
// before free-variable traversal, constraint collection, or substitution.
func TestGenericSignatureValidateRejectsRecursiveFunctionType(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	recursive := Type{Kind: TypeList}
	recursive.Item = &recursive
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}},
		Function: genericTestFunction(recursive, variable),
	}
	if err := signature.Validate(); err == nil {
		t.Fatal("Validate() accepted a recursive function type")
	}
}

func TestGenericSignatureValidateRejectsRecursiveDependentBound(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	recursive := Type{Kind: TypeList}
	recursive.Item = &recursive
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T", UpperBound: &recursive}},
		Function: genericTestFunction(variable, variable),
	}
	var signatureErr *GenericSignatureError
	if err := signature.Validate(); !errors.As(err, &signatureErr) {
		t.Fatalf("Validate() error = %v, want GenericSignatureError", err)
	}
	if signatureErr.Variable != "T" {
		t.Fatalf("error variable = %q, want T", signatureErr.Variable)
	}
}

func TestGenericSignatureInstantiateRejectsRecursiveActualType(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}},
		Function: genericTestFunction(variable, variable),
	}
	recursive := Type{Kind: TypeList}
	recursive.Item = &recursive
	actual := genericTestFunction(recursive, recursive)
	var signatureErr *GenericSignatureError
	if _, _, err := signature.Instantiate(actual); !errors.As(err, &signatureErr) {
		t.Fatalf("Instantiate() error = %v, want GenericSignatureError", err)
	}
}


// Optional generic parameters contribute their underlying value type as
// evidence; the implicit nullability of the parameter domain must not leak
// into the inferred type variable.
func TestGenericSignatureOptionalParameterInfersUnderlyingType(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}},
		Function: Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "value", Type: variable, Optional: true}},
			Return: typePointer(variable),
		},
	}
	actual := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number"), Optional: true}},
		Return: typePointer(primitive("number")),
	}
	instantiated, substitution, err := signature.Instantiate(actual)
	if err != nil {
		t.Fatalf("Instantiate() error = %v", err)
	}
	if got := substitution["T"]; got.Kind != TypePrimitive || got.Name != "number" {
		t.Fatalf("substitution[T] = %v, want number (not nullable<number>)", got)
	}
	if instantiated.Return == nil || instantiated.Return.Kind != TypePrimitive || instantiated.Return.Name != "number" {
		t.Fatalf("instantiated return = %v, want number", instantiated.Return)
	}
	if len(instantiated.Parameters) != 1 || !instantiated.Parameters[0].Optional {
		t.Fatalf("instantiated optional parameter metadata lost: %#v", instantiated.Parameters)
	}
}

func TestGenericSignatureOptionalParameterRejectsRequiredActual(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}},
		Function: Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "value", Type: variable, Optional: true}},
			Return: typePointer(variable),
		},
	}
	actual := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number")}},
		Return: typePointer(primitive("number")),
	}
	if _, _, err := signature.Instantiate(actual); err == nil {
		t.Fatal("Instantiate() accepted a required actual parameter for an optional generic contract")
	}
}


// Distinct binders must collect evidence independently across nested
// parameter positions and both must be substituted throughout the result.
func TestGenericSignatureInfersMultipleBindersAcrossNestedParameters(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	uVar := Type{Kind: TypeVariable, Name: "U"}
	listT := Type{Kind: TypeList, Item: typePointer(tVar)}
	tableU := Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: uVar}}})}
	result := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Items", Type: listT},
		{Name: "Rows", Type: tableU},
	}}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}, {Name: "U"}},
		Function: Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{
				{Name: "items", Type: listT},
				{Name: "rows", Type: tableU},
			},
			Return: typePointer(result),
		},
	}
	number, textType := primitive("number"), primitive("text")
	actualTable := Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: textType}}})}
	actualResult := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Items", Type: Type{Kind: TypeList, Item: typePointer(number)}},
		{Name: "Rows", Type: actualTable},
	}}
	actual := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "items", Type: Type{Kind: TypeList, Item: typePointer(number)}},
			{Name: "rows", Type: actualTable},
		},
		Return: typePointer(actualResult),
	}
	instantiated, substitution, err := signature.Instantiate(actual)
	if err != nil {
		t.Fatalf("Instantiate() error = %v", err)
	}
	if got := substitution["T"]; got.Kind != TypePrimitive || got.Name != "number" {
		t.Fatalf("substitution[T] = %v, want number", got)
	}
	if got := substitution["U"]; got.Kind != TypePrimitive || got.Name != "text" {
		t.Fatalf("substitution[U] = %v, want text", got)
	}
	if instantiated.Return == nil || instantiated.Return.String() != actualResult.String() {
		t.Fatalf("instantiated return = %v, want %v", instantiated.Return, actualResult)
	}
}

func TestGenericSignatureReportsBinderMissingAcrossAllArguments(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}, {Name: "U"}},
		Function: genericTestPairFunction(tVar, primitive("number"), tVar),
	}
	actual := genericTestPairFunction(primitive("number"), primitive("number"), primitive("number"))
	_, _, err := signature.Instantiate(actual)
	var signatureErr *GenericSignatureError
	if !errors.As(err, &signatureErr) {
		t.Fatalf("Instantiate() error = %v, want GenericSignatureError for uninferred U", err)
	}
	if signatureErr.Variable != "U" {
		t.Fatalf("error variable = %q, want U", signatureErr.Variable)
	}
}


// Declared binder-to-binder bounds participate in solving, rather than
// waiting until after inference when one side may have no direct evidence.
func TestGenericSignatureUsesDependentVariableBoundsDuringInference(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	uVar := Type{Kind: TypeVariable, Name: "U"}
	unknown := Type{Kind: TypeUnknown}

	t.Run("lower bound propagates U into T", func(t *testing.T) {
		signature := GenericSignature{
			Parameters: []GenericParameter{
				{Name: "T", LowerBound: typePointer(uVar)},
				{Name: "U"},
			},
			Function: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
				{Name: "t", Type: tVar}, {Name: "u", Type: uVar},
			}, Return: typePointer(primitive("boolean"))},
		}
		actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
			{Name: "t", Type: unknown}, {Name: "u", Type: primitive("number")},
		}, Return: typePointer(primitive("boolean"))}
		_, substitution, err := signature.Instantiate(actual)
		if err != nil { t.Fatalf("Instantiate() error = %v", err) }
		for _, name := range []string{"T", "U"} {
			if got := substitution[name].String(); got != "number" {
				t.Fatalf("substitution[%s] = %s, want number", name, got)
			}
		}
	})

	t.Run("upper bound propagates T into U", func(t *testing.T) {
		signature := GenericSignature{
			Parameters: []GenericParameter{
				{Name: "T"},
				{Name: "U", UpperBound: typePointer(tVar)},
			},
			Function: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
				{Name: "t", Type: tVar}, {Name: "u", Type: uVar},
			}, Return: typePointer(primitive("boolean"))},
		}
		actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
			{Name: "t", Type: primitive("number")}, {Name: "u", Type: unknown},
		}, Return: typePointer(primitive("boolean"))}
		_, substitution, err := signature.Instantiate(actual)
		if err != nil { t.Fatalf("Instantiate() error = %v", err) }
		for _, name := range []string{"T", "U"} {
			if got := substitution[name].String(); got != "number" {
				t.Fatalf("substitution[%s] = %s, want number", name, got)
			}
		}
	})
}


// Structural dependent bounds feed nested generic evidence back into the
// shared solver, including across more than one binder dependency pass.
func TestGenericSignaturePropagatesStructuralDependentBounds(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	uVar := Type{Kind: TypeVariable, Name: "U"}
	vVar := Type{Kind: TypeVariable, Name: "V"}
	list := func(item Type) Type { return Type{Kind: TypeList, Item: typePointer(item)} }
	unknown := Type{Kind: TypeUnknown}

	t.Run("lower bound extracts nested upper evidence", func(t *testing.T) {
		signature := GenericSignature{
			Parameters: []GenericParameter{
				{Name: "T", LowerBound: typePointer(list(uVar))},
				{Name: "U"},
			},
			Function: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
				{Name: "t", Type: tVar}, {Name: "u", Type: uVar},
			}, Return: typePointer(primitive("boolean"))},
		}
		actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
			{Name: "t", Type: list(primitive("number"))}, {Name: "u", Type: primitive("text")},
		}, Return: typePointer(primitive("boolean"))}
		_, _, err := signature.Instantiate(actual)
		var conflict *GenericConstraintError
		if !errors.As(err, &conflict) {
			t.Fatalf("Instantiate() error = %v, want a propagated generic constraint conflict", err)
		}
		if conflict.Variable != "U" || conflict.Constraint != "lower bound is not assignable to upper bound" {
			t.Fatalf("unexpected propagated conflict: %#v", conflict)
		}
		if !strings.Contains(conflict.FirstPath, "parameter.u") || !strings.Contains(conflict.SecondPath, "declared.T.lower") {
			t.Fatalf("propagated conflict lost source paths: %#v", conflict)
		}
	})

	t.Run("upper bound extracts nested lower evidence", func(t *testing.T) {
		signature := GenericSignature{
			Parameters: []GenericParameter{
				{Name: "T"},
				{Name: "U", UpperBound: typePointer(list(vVar))},
				{Name: "V"},
			},
			Function: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
				{Name: "t", Type: tVar}, {Name: "u", Type: uVar}, {Name: "v", Type: vVar},
			}, Return: typePointer(primitive("boolean"))},
		}
		actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
			{Name: "t", Type: primitive("number")}, {Name: "u", Type: list(primitive("text"))}, {Name: "v", Type: unknown},
		}, Return: typePointer(primitive("boolean"))}
		_, substitution, err := signature.Instantiate(actual)
		if err != nil { t.Fatalf("Instantiate() error = %v", err) }
		if got := substitution["V"].String(); got != "text" {
			t.Fatalf("V = %s, want text", got)
		}
	})
}


// Structural dependencies can require multiple solver rounds: the first
// bound infers U, whose own dependent bound then provides evidence for V.
func TestGenericSignaturePropagatesMultiHopStructuralBoundsWithUnknownFormalArguments(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	uVar := Type{Kind: TypeVariable, Name: "U"}
	vVar := Type{Kind: TypeVariable, Name: "V"}
	list := func(item Type) Type { return Type{Kind: TypeList, Item: typePointer(item)} }
	unknown := Type{Kind: TypeUnknown}

	signature := GenericSignature{
		Parameters: []GenericParameter{
			{Name: "T", UpperBound: typePointer(list(uVar))},
			{Name: "U", UpperBound: typePointer(list(vVar))},
			{Name: "V"},
		},
		Function: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
			{Name: "t", Type: tVar}, {Name: "u", Type: uVar}, {Name: "v", Type: vVar},
		}, Return: typePointer(primitive("boolean"))},
	}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "t", Type: list(list(primitive("number")))},
		{Name: "u", Type: unknown},
		{Name: "v", Type: unknown},
	}, Return: typePointer(primitive("boolean"))}

	_, substitution, err := signature.Instantiate(actual)
	if err != nil { t.Fatalf("Instantiate() error = %v", err) }
	if got := substitution["U"].String(); got != "list<number>" {
		t.Fatalf("U = %s, want list<number>", got)
	}
	if got := substitution["V"].String(); got != "number" {
		t.Fatalf("V = %s, want number", got)
	}
}


// Each staged propagation round has a distinct constraint fingerprint. Reusing
// the inference cache must hit the initial and propagated states independently,
// rather than returning the first-round solution for the later round.
func TestGenericSignatureStructuralPropagationUsesVersionedCacheEntries(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	uVar := Type{Kind: TypeVariable, Name: "U"}
	list := func(item Type) Type { return Type{Kind: TypeList, Item: typePointer(item)} }
	signature := GenericSignature{
		Parameters: []GenericParameter{
			{Name: "T", UpperBound: typePointer(list(uVar))},
			{Name: "U"},
		},
		Function: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
			{Name: "t", Type: tVar}, {Name: "u", Type: uVar},
		}, Return: typePointer(primitive("boolean"))},
	}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "t", Type: list(primitive("number"))},
		{Name: "u", Type: Type{Kind: TypeUnknown}},
	}, Return: typePointer(primitive("boolean"))}
	cache := NewGenericInferenceCache(8)

	for attempt := 0; attempt < 2; attempt++ {
		_, substitution, err := signature.InstantiateCached(actual, cache)
		if err != nil { t.Fatalf("attempt %d: InstantiateCached() error = %v", attempt, err) }
		if got := substitution["U"].String(); got != "number" {
			t.Fatalf("attempt %d: U = %s, want number", attempt, got)
		}
	}
	stats := cache.Stats()
	if stats.Misses != 2 || stats.Hits != 2 || stats.Entries != 2 {
		t.Fatalf("cache stats = %+v, want two distinct solver states reused on second instantiation", stats)
	}
}

// Mutually dependent structural bounds with incompatible finite candidates
// must fail rather than recursively expanding types or exhausting propagation.
func TestGenericSignatureRejectsIncompatibleStructuralBoundCycle(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	uVar := Type{Kind: TypeVariable, Name: "U"}
	list := func(item Type) Type { return Type{Kind: TypeList, Item: typePointer(item)} }
	signature := GenericSignature{
		Parameters: []GenericParameter{
			{Name: "T", UpperBound: typePointer(list(uVar))},
			{Name: "U", UpperBound: typePointer(list(tVar))},
		},
		Function: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
			{Name: "t", Type: tVar}, {Name: "u", Type: uVar},
		}, Return: typePointer(primitive("boolean"))},
	}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "t", Type: list(primitive("number"))},
		{Name: "u", Type: Type{Kind: TypeUnknown}},
	}, Return: typePointer(primitive("boolean"))}
	if _, _, err := signature.Instantiate(actual); err == nil {
		t.Fatal("Instantiate() accepted mutually dependent structural bounds with incompatible finite candidates")
	}
}


// Callback variance must compose through table, record, and list structure.
// The callback input contributes an upper bound while its result contributes
// a lower bound, even though both occur inside the same dependent T bound.
func TestGenericSignaturePropagatesCallbackVarianceThroughTableRecordList(t *testing.T) {
	uVar := Type{Kind: TypeVariable, Name: "U"}
	vVar := Type{Kind: TypeVariable, Name: "V"}
	callback := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "input", Type: uVar}},
		Return: typePointer(vVar),
	}
	boundRow := Type{Kind: TypeRecord, Fields: []TypeField{{
		Name: "Items",
		Type: Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Transform", Type: callback}}})},
	}}}
	bound := Type{Kind: TypeTable, Row: typePointer(boundRow)}
	tVar := Type{Kind: TypeVariable, Name: "T"}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T", UpperBound: &bound}, {Name: "U"}, {Name: "V"}},
		Function: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
			{Name: "table", Type: tVar}, {Name: "inputEvidence", Type: uVar}, {Name: "resultEvidence", Type: vVar},
		}, Return: typePointer(tVar)},
	}

	actualCallback := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number")}},
		Return: typePointer(primitive("text")),
	}
	actualRow := Type{Kind: TypeRecord, Fields: []TypeField{{
		Name: "Items",
		Type: Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Transform", Type: actualCallback}}})},
	}}}
	actualTable := Type{Kind: TypeTable, Row: typePointer(actualRow)}
	unknown := Type{Kind: TypeUnknown}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "table", Type: actualTable}, {Name: "inputEvidence", Type: unknown}, {Name: "resultEvidence", Type: unknown},
	}, Return: typePointer(actualTable)}

	_, substitution, err := signature.Instantiate(actual)
	if err != nil { t.Fatalf("Instantiate() error = %v", err) }
	if got, want := substitution["U"].String(), "number"; got != want {
		t.Fatalf("callback input substitution U = %s, want %s", got, want)
	}
	if got, want := substitution["V"].String(), "text"; got != want {
		t.Fatalf("callback result substitution V = %s, want %s", got, want)
	}
}


func TestCollectGenericBoundsRejectsNestedCallbackShapeMismatchAtomically(t *testing.T) {
	uVar := Type{Kind: TypeVariable, Name: "U"}
	patternCallback := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "input", Type: uVar}},
		Return: typePointer(primitive("text")),
	}
	actualCallback := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "first", Type: primitive("number")}, {Name: "second", Type: primitive("number")}},
		Return: typePointer(primitive("text")),
	}
	pattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "callback", Type: patternCallback}}}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "callback", Type: actualCallback}}}
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBoundAt("Existing", primitive("logical"), "seed"); err != nil { t.Fatal(err) }
	before := constraints.Fingerprint()
	if collectFunctionSignatureGenericConstraints(pattern, actual, constraints) {
		t.Fatal("collector accepted callback arity mismatch")
	}
	if got := constraints.Fingerprint(); got != before {
		t.Fatalf("failed callback collection mutated constraints: before %s, after %s", before, got)
	}
}


// Two nested callback parameter positions reverse variance twice. The
// innermost U therefore receives lower-bound evidence from the concrete
// callback input, not an upper bound.
func TestGenericSignaturePropagatesDoubleCallbackVariance(t *testing.T) {
	uVar := Type{Kind: TypeVariable, Name: "U"}
	innerPattern := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: uVar}},
		Return: typePointer(primitive("text")),
	}
	outerPattern := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "transform", Type: innerPattern}},
		Return: typePointer(primitive("text")),
	}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "U"}},
		Function: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "handler", Type: outerPattern}},
			Return: typePointer(primitive("boolean")),
		},
	}
	innerActual := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "item", Type: primitive("number")}},
		Return: typePointer(primitive("text")),
	}
	outerActual := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "callback", Type: innerActual}},
		Return: typePointer(primitive("text")),
	}
	actual := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "handler", Type: outerActual}},
		Return: typePointer(primitive("boolean")),
	}
	_, substitution, err := signature.Instantiate(actual)
	if err != nil { t.Fatalf("Instantiate() error = %v", err) }
	if got := substitution["U"].String(); got != "number" {
		t.Fatalf("double-contravariant callback inferred U = %s, want number", got)
	}
}

func TestCollectGenericBoundsRejectsNestedCallbackOptionalMismatchAtomically(t *testing.T) {
	uVar := Type{Kind: TypeVariable, Name: "U"}
	patternCallback := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: uVar, Optional: true}},
		Return: typePointer(primitive("text")),
	}
	actualCallback := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number")}},
		Return: typePointer(primitive("text")),
	}
	pattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "callback", Type: patternCallback}}}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "callback", Type: actualCallback}}}
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBoundAt("Existing", primitive("logical"), "seed"); err != nil { t.Fatal(err) }
	before := constraints.Fingerprint()
	if collectFunctionSignatureGenericConstraints(pattern, actual, constraints) {
		t.Fatal("collector accepted required actual callback parameter for optional contract")
	}
	if got := constraints.Fingerprint(); got != before {
		t.Fatalf("failed optional callback collection mutated constraints: before %s, after %s", before, got)
	}
}


func TestGenericSignatureReportsNestedCallbackOptionalMismatchPath(t *testing.T) {
	uVar := Type{Kind: TypeVariable, Name: "U"}
	patternCallback := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: uVar, Optional: true}},
		Return: typePointer(primitive("text")),
	}
	actualCallback := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number")}},
		Return: typePointer(primitive("text")),
	}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "U"}},
		Function: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "handler", Type: patternCallback}},
			Return: typePointer(primitive("boolean")),
		},
	}
	actual := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "handler", Type: actualCallback}},
		Return: typePointer(primitive("boolean")),
	}
	_, _, err := signature.Instantiate(actual)
	var signatureErr *GenericSignatureError
	if !errors.As(err, &signatureErr) {
		t.Fatalf("Instantiate() error = %v, want GenericSignatureError", err)
	}
	wantPath := "function.callback.handler.callback.value.optional"
	if !strings.Contains(signatureErr.Reason, wantPath) {
		t.Fatalf("error reason = %q, want nested path %q", signatureErr.Reason, wantPath)
	}
}


// P9-190: shape diagnostics should identify the first incompatible nested
// record field, including required-field absence and concrete kind mismatch.
func TestGenericSignatureReportsNestedRecordShapeMismatchPaths(t *testing.T) {
	t.Run("missing required field", func(t *testing.T) {
		expected := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Required", Type: primitive("number")}}}
		actual := Type{Kind: TypeRecord}
		signature := GenericSignature{
			Function: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "payload", Type: expected}}, Return: typePointer(primitive("boolean"))},
		}
		actualFunction := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "payload", Type: actual}}, Return: typePointer(primitive("boolean"))}
		_, _, err := signature.Instantiate(actualFunction)
		var signatureErr *GenericSignatureError
		if !errors.As(err, &signatureErr) { t.Fatalf("Instantiate() error = %v, want GenericSignatureError", err) }
		if want := "function.callback.payload.field.Required"; !strings.Contains(signatureErr.Reason, want) {
			t.Fatalf("error reason = %q, want path %q", signatureErr.Reason, want)
		}
	})

	t.Run("nested container kind mismatch", func(t *testing.T) {
		expected := Type{Kind: TypeRecord, Fields: []TypeField{{
			Name: "Items", Type: Type{Kind: TypeList, Item: typePointer(primitive("number"))},
		}}}
		actual := Type{Kind: TypeRecord, Fields: []TypeField{{
			Name: "Items", Type: Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord})},
		}}}
		signature := GenericSignature{
			Function: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "payload", Type: expected}}, Return: typePointer(primitive("boolean"))},
		}
		actualFunction := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "payload", Type: actual}}, Return: typePointer(primitive("boolean"))}
		_, _, err := signature.Instantiate(actualFunction)
		var signatureErr *GenericSignatureError
		if !errors.As(err, &signatureErr) { t.Fatalf("Instantiate() error = %v, want GenericSignatureError", err) }
		if want := "function.callback.payload.field.Items.kind"; !strings.Contains(signatureErr.Reason, want) {
			t.Fatalf("error reason = %q, want path %q", signatureErr.Reason, want)
		}
	})
}


// P9-191: the first reported Record mismatch is stable regardless of field
// declaration order in either the expected or actual structural type.
func TestGenericSignatureRecordMismatchDiagnosticIsDeterministic(t *testing.T) {
	makeRecord := func(fields ...TypeField) Type { return Type{Kind: TypeRecord, Fields: fields} }
	makeSignature := func(expected Type) GenericSignature {
		return GenericSignature{Function: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "payload", Type: expected}},
			Return: typePointer(primitive("boolean")),
		}}
	}
	makeActual := func(actual Type) Type {
		return Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "payload", Type: actual}},
			Return: typePointer(primitive("boolean")),
		}
	}
	expectedA := makeRecord(
		TypeField{Name: "Zulu", Type: primitive("number")},
		TypeField{Name: "Alpha", Type: primitive("number")},
	)
	expectedB := makeRecord(
		TypeField{Name: "Alpha", Type: primitive("number")},
		TypeField{Name: "Zulu", Type: primitive("number")},
	)
	actualA := makeRecord(
		TypeField{Name: "Zulu", Type: primitive("text")},
		TypeField{Name: "Alpha", Type: primitive("text")},
	)
	actualB := makeRecord(
		TypeField{Name: "Alpha", Type: primitive("text")},
		TypeField{Name: "Zulu", Type: primitive("text")},
	)

	for name, pair := range map[string]struct{ expected, actual Type }{
		"forward": {expectedA, actualA},
		"reverse": {expectedB, actualB},
	} {
		_, _, err := makeSignature(pair.expected).Instantiate(makeActual(pair.actual))
		var signatureErr *GenericSignatureError
		if !errors.As(err, &signatureErr) { t.Fatalf("%s: error = %v, want GenericSignatureError", name, err) }
		if want := "function.callback.payload.field.Alpha.kind"; !strings.Contains(signatureErr.Reason, want) {
			t.Fatalf("%s: error reason = %q, want deterministic path %q", name, signatureErr.Reason, want)
		}
	}
}

func TestGenericSignatureClosedRecordUnexpectedFieldDiagnosticIsDeterministic(t *testing.T) {
	expected := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Known", Type: primitive("number")}}}
	actualA := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Zulu", Type: primitive("text")}, {Name: "Alpha", Type: primitive("text")},
		{Name: "Known", Type: primitive("number")},
	}}
	actualB := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Alpha", Type: primitive("text")}, {Name: "Known", Type: primitive("number")},
		{Name: "Zulu", Type: primitive("text")},
	}}
	signature := GenericSignature{Function: Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "payload", Type: expected}},
		Return: typePointer(primitive("boolean")),
	}}
	for name, actual := range map[string]Type{"forward": actualA, "reverse": actualB} {
		actualFunction := Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "payload", Type: actual}},
			Return: typePointer(primitive("boolean")),
		}
		_, _, err := signature.Instantiate(actualFunction)
		var signatureErr *GenericSignatureError
		if !errors.As(err, &signatureErr) { t.Fatalf("%s: error = %v, want GenericSignatureError", name, err) }
		if want := "function.callback.payload.field.Alpha.unexpected"; !strings.Contains(signatureErr.Reason, want) {
			t.Fatalf("%s: error reason = %q, want deterministic path %q", name, signatureErr.Reason, want)
		}
	}
}


// P9-192: callers can consume stable diagnostic codes and paths without
// parsing the human-readable error message.
func TestGenericSignatureShapeMismatchExposesStructuredDiagnostic(t *testing.T) {
	expected := Type{Kind: TypeRecord, Fields: []TypeField{{
		Name: "Items", Type: Type{Kind: TypeList, Item: typePointer(primitive("number"))},
	}}}
	actual := Type{Kind: TypeRecord, Fields: []TypeField{{
		Name: "Items", Type: Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord})},
	}}}
	signature := GenericSignature{Function: Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "payload", Type: expected}},
		Return: typePointer(primitive("boolean")),
	}}
	actualFunction := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "payload", Type: actual}},
		Return: typePointer(primitive("boolean")),
	}
	_, _, err := signature.Instantiate(actualFunction)
	var signatureErr *GenericSignatureError
	if !errors.As(err, &signatureErr) { t.Fatalf("Instantiate() error = %v, want GenericSignatureError", err) }
	if signatureErr.Code != GenericDiagnosticShapeMismatch {
		t.Fatalf("diagnostic code = %q, want %q", signatureErr.Code, GenericDiagnosticShapeMismatch)
	}
	if want := "function.callback.payload.field.Items.kind"; signatureErr.Path != want {
		t.Fatalf("diagnostic path = %q, want %q", signatureErr.Path, want)
	}
	if signatureErr.Reason == "" { t.Fatal("human-readable reason must remain available") }
}

func TestGenericSignatureDependentBoundShapeMismatchExposesStructuredDiagnostic(t *testing.T) {
	u := Type{Kind: TypeVariable, Name: "U"}
	bound := Type{Kind: TypeRecord, Fields: []TypeField{{
		Name: "Items", Type: Type{Kind: TypeList, Item: typePointer(u)},
	}}}
	actualRecord := Type{Kind: TypeRecord, Fields: []TypeField{{
		Name: "Items", Type: Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord})},
	}}}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T", UpperBound: &bound}, {Name: "U"}},
		Function: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "value", Type: Type{Kind: TypeVariable, Name: "T"}}},
			Return: typePointer(Type{Kind: TypeVariable, Name: "T"}),
		},
	}
	actual := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: actualRecord}},
		Return: typePointer(actualRecord),
	}
	_, _, err := signature.Instantiate(actual)
	var signatureErr *GenericSignatureError
	if !errors.As(err, &signatureErr) { t.Fatalf("Instantiate() error = %v, want GenericSignatureError", err) }
	if signatureErr.Code != GenericDiagnosticShapeMismatch {
		t.Fatalf("diagnostic code = %q, want %q (reason: %s)", signatureErr.Code, GenericDiagnosticShapeMismatch, signatureErr.Reason)
	}
	if want := "declared.T.upper.field.Items.kind"; signatureErr.Path != want {
		t.Fatalf("diagnostic path = %q, want %q", signatureErr.Path, want)
	}
}


// P9-193: a conflict retains both original evidence locations and the
// variable-to-variable propagation routes used to bring them together.
func TestGenericConstraintConflictExposesEvidenceChain(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBoundAt("A", primitive("number"), "argument.value"); err != nil {
		t.Fatalf("AddLowerBoundAt() error = %v", err)
	}
	if err := constraints.AddSubtypeRelation("A", "B"); err != nil {
		t.Fatalf("AddSubtypeRelation() error = %v", err)
	}
	if err := constraints.AddUpperBoundAt("B", primitive("text"), "declared.B.upper"); err != nil {
		t.Fatalf("AddUpperBoundAt() error = %v", err)
	}
	_, err := constraints.Solve()
	var conflict *GenericConstraintError
	if !errors.As(err, &conflict) { t.Fatalf("Solve() error = %v, want GenericConstraintError", err) }
	if conflict.Code != GenericDiagnosticBoundViolation {
		t.Fatalf("diagnostic code = %q, want %q", conflict.Code, GenericDiagnosticBoundViolation)
	}
	if len(conflict.Evidence) != 2 {
		t.Fatalf("evidence count = %d, want 2 (%+v)", len(conflict.Evidence), conflict.Evidence)
	}
	var lower, upper *GenericConstraintEvidence
	for index := range conflict.Evidence {
		evidence := &conflict.Evidence[index]
		switch evidence.BoundKind {
		case "lower": lower = evidence
		case "upper": upper = evidence
		}
	}
	if lower == nil || upper == nil { t.Fatalf("evidence must contain lower and upper bounds: %+v", conflict.Evidence) }
	if lower.SourcePath != "argument.value" { t.Fatalf("lower source = %q", lower.SourcePath) }
	if upper.SourcePath != "declared.B.upper" { t.Fatalf("upper source = %q", upper.SourcePath) }
	if lower.PropagationPath != "A" { t.Fatalf("lower route = %q, want A", lower.PropagationPath) }
	if upper.PropagationPath != "B -> A" { t.Fatalf("upper route = %q, want B -> A", upper.PropagationPath) }
	if conflict.MismatchPath == "" { t.Fatal("expected a concrete mismatch path") }
}


// P9-194: signature and solver errors expose the same diagnostic envelope.
func TestGenericDiagnosticUnifiesSignatureAndConstraintErrors(t *testing.T) {
	signatureErr := &GenericSignatureError{
		Variable:"T", Reason:"incompatible shape",
		Code:GenericDiagnosticShapeMismatch, Path:"parameter.value.field.Items",
	}
	signatureDiagnostic := signatureErr.Diagnostic()
	if signatureDiagnostic.Code != GenericDiagnosticShapeMismatch ||
		signatureDiagnostic.Path != "parameter.value.field.Items" ||
		signatureDiagnostic.Message == "" {
		t.Fatalf("signature diagnostic = %+v", signatureDiagnostic)
	}

	constraintErr := &GenericConstraintError{
		Code:GenericDiagnosticBoundViolation, Variable:"T",
		First:primitive("number"), Second:primitive("text"),
		FirstPath:"argument.value", SecondPath:"declared.T.upper",
		Constraint:"violates upper bound", MismatchPath:"kind",
		Evidence:[]GenericConstraintEvidence{{
			Type:primitive("number"), SourcePath:"argument.value",
			PropagationPath:"T", BoundKind:"lower",
		}},
	}
	constraintDiagnostic := constraintErr.Diagnostic()
	if constraintDiagnostic.Code != GenericDiagnosticBoundViolation ||
		constraintDiagnostic.Path != "kind" ||
		len(constraintDiagnostic.Evidence) != 1 {
		t.Fatalf("constraint diagnostic = %+v", constraintDiagnostic)
	}
	if constraintDiagnostic.Message != constraintErr.Error() {
		t.Fatalf("diagnostic message = %q, want Error() %q", constraintDiagnostic.Message, constraintErr.Error())
	}
	// The diagnostic snapshot must not share mutable nested type data with
	// the original error evidence.
	constraintErr.Evidence[0].Type.Name = "mutated"
	if constraintDiagnostic.Evidence[0].Type.Name == "mutated" {
		t.Fatal("diagnostic evidence aliases original error type")
	}
}

func TestGenericDiagnosticNilReceivers(t *testing.T) {
	var signatureErr *GenericSignatureError
	var constraintErr *GenericConstraintError
	if got := signatureErr.Diagnostic(); got.Code != "" || got.Path != "" || got.Message != "" || len(got.Evidence) != 0 {
		t.Fatalf("nil signature diagnostic = %+v", got)
	}
	if got := constraintErr.Diagnostic(); got.Code != "" || got.Path != "" || got.Message != "" || len(got.Evidence) != 0 {
		t.Fatalf("nil constraint diagnostic = %+v", got)
	}
}


func TestGenericDiagnosticPreservesSourceLocations(t *testing.T) {
	primary := &SourceSpan{
		File:"query.m", Start:10, End:18,
		StartLine:2, StartColumn:3, EndLine:2, EndColumn:11,
	}
	related := []GenericRelatedInformation{{
		Message:"upper bound declared here",
		Location:SourceSpan{File:"types.m", Start:40, End:48, StartLine:5, StartColumn:1, EndLine:5, EndColumn:9},
	}}
	signatureErr := &GenericSignatureError{
		Variable:"T", Reason:"bound mismatch", Code:GenericDiagnosticBoundViolation,
		Path:"parameter.value", Location:primary, Related:related,
	}
	got := signatureErr.Diagnostic()
	if got.Location == nil || got.Location.File != "query.m" ||
		len(got.Related) != 1 || got.Related[0].Location.File != "types.m" {
		t.Fatalf("source locations missing from signature diagnostic: %+v", got)
	}
	primary.File = "mutated.m"
	related[0].Location.File = "mutated-types.m"
	if got.Location.File != "query.m" || got.Related[0].Location.File != "types.m" {
		t.Fatal("signature diagnostic aliases source location inputs")
	}

	constraintErr := &GenericConstraintError{
		Code:GenericDiagnosticBoundViolation, Variable:"T",
		First:primitive("number"), Second:primitive("text"),
		Constraint:"bound conflict", Location:&SourceSpan{File:"argument.m", Start:1, End:4},
		Related:[]GenericRelatedInformation{{Message:"declared upper bound", Location:SourceSpan{File:"signature.m", Start:9, End:12}}},
		Evidence:[]GenericConstraintEvidence{{
			Type:primitive("number"), SourcePath:"argument.value", BoundKind:"lower",
			Location:&SourceSpan{File:"argument.m", Start:1, End:4},
		}},
	}
	diagnostic := constraintErr.Diagnostic()
	if diagnostic.Location == nil || diagnostic.Location.File != "argument.m" ||
		len(diagnostic.Related) != 1 || diagnostic.Related[0].Location.File != "signature.m" ||
		diagnostic.Evidence[0].Location == nil || diagnostic.Evidence[0].Location.File != "argument.m" {
		t.Fatalf("constraint source locations missing: %+v", diagnostic)
	}
	constraintErr.Evidence[0].Location.File = "changed.m"
	if diagnostic.Evidence[0].Location.File != "argument.m" {
		t.Fatal("constraint diagnostic evidence aliases source span")
	}
}


func TestSourceSpanFromASTUsesTokenRange(t *testing.T) {
	node := &ast.TypeVariable{
		Base:ast.Base{Range:ast.Span{
			Start:token.Position{Offset:12, Line:3, Column:5},
			End:token.Position{Offset:20, Line:3, Column:13},
		}},
		Name:"T",
	}
	span := SourceSpanFromAST(node, "query.m")
	if span == nil {
		t.Fatal("expected source span")
	}
	want := SourceSpan{
		File:"query.m", Start:12, End:20,
		StartLine:3, StartColumn:5, EndLine:3, EndColumn:13,
	}
	if *span != want {
		t.Fatalf("source span = %+v, want %+v", *span, want)
	}
	related, ok := GenericRelatedInformationFromAST("type variable declared here", node, "query.m")
	if !ok || related.Message != "type variable declared here" || related.Location != want {
		t.Fatalf("related information = %+v, ok=%v", related, ok)
	}
	if SourceSpanFromAST(nil, "query.m") != nil {
		t.Fatal("nil AST node must not produce a source span")
	}
	if _, ok := GenericRelatedInformationFromAST("missing", nil, "query.m"); ok {
		t.Fatal("nil AST node must not produce related information")
	}
}


func TestGenericSignatureCarriesBinderAndBoundLocationsIntoDiagnostics(t *testing.T) {
	variable := Type{Kind:TypeVariable, Name:"T"}
	upper := primitive("number")
	binderSpan := &SourceSpan{File:"signature.m", Start:2, End:3, StartLine:1, StartColumn:3, EndLine:1, EndColumn:4}
	boundSpan := &SourceSpan{File:"signature.m", Start:10, End:16, StartLine:1, StartColumn:11, EndLine:1, EndColumn:17}
	signature := GenericSignature{
		Parameters:[]GenericParameter{{
			Name:"T", UpperBound:&upper, Location:binderSpan,
			UpperBoundLocation:boundSpan,
		}},
		Function:genericTestFunction(variable,variable),
	}
	actual := genericTestFunction(primitive("text"),primitive("text"))
	_, _, err := signature.Instantiate(actual)
	var signatureErr *GenericSignatureError
	if !errors.As(err, &signatureErr) {
		t.Fatalf("Instantiate() error = %v, want GenericSignatureError", err)
	}
	if signatureErr.Code != GenericDiagnosticBoundViolation ||
		signatureErr.Location == nil || signatureErr.Location.File != "signature.m" ||
		signatureErr.Location.Start != boundSpan.Start {
		t.Fatalf("primary bound location missing: %+v", signatureErr)
	}
	if len(signatureErr.Related) != 1 ||
		signatureErr.Related[0].Message != "generic parameter declared here" ||
		signatureErr.Related[0].Location != *binderSpan {
		t.Fatalf("binder related location missing: %+v", signatureErr.Related)
	}
}

func TestGenericConstraintConflictReceivesDeclarationRelatedLocations(t *testing.T) {
	binderSpan := &SourceSpan{File:"signature.m", Start:1, End:2}
	lowerSpan := &SourceSpan{File:"signature.m", Start:5, End:10}
	upperSpan := &SourceSpan{File:"signature.m", Start:15, End:20}
	parameters := []GenericParameter{{
		Name:"T", Location:binderSpan,
		LowerBoundLocation:lowerSpan, UpperBoundLocation:upperSpan,
	}}
	conflict := &GenericConstraintError{
		Variable:"T", Code:GenericDiagnosticBoundViolation,
		First:primitive("number"), Second:primitive("text"),
		Constraint:"lower bound is not assignable to upper bound",
	}
	attachGenericConstraintDeclarationLocations(conflict, parameters)
	diagnostic := conflict.Diagnostic()
	if len(diagnostic.Related) != 3 {
		t.Fatalf("related locations = %+v, want binder and both bounds", diagnostic.Related)
	}
	seen := map[string]bool{}
	for _, item := range diagnostic.Related { seen[item.Message] = true }
	for _, want := range []string{"generic parameter declared here", "lower bound declared here", "upper bound declared here"} {
		if !seen[want] { t.Fatalf("missing related location %q: %+v", want, diagnostic.Related) }
	}
}


func TestGenericSignatureInstantiateFromASTAttachesInvocationArgumentLocations(t *testing.T) {
	variable := Type{Kind:TypeVariable, Name:"T"}
	signature := GenericSignature{
		Parameters:[]GenericParameter{{Name:"T"}},
		Function:genericTestPairFunction(variable, variable, variable),
	}
	actual := genericTestPairFunction(primitive("number"), primitive("text"), primitive("number"))
	first := &ast.Literal{Base:ast.Base{Range:ast.Span{
		Start:token.Position{Offset:12, Line:2, Column:3},
		End:token.Position{Offset:18, Line:2, Column:9},
	}}, Kind:token.Identifier, Value:"first"}
	second := &ast.Literal{Base:ast.Base{Range:ast.Span{
		Start:token.Position{Offset:24, Line:2, Column:15},
		End:token.Position{Offset:30, Line:2, Column:21},
	}}, Kind:token.Identifier, Value:"second"}
	invocation := &ast.InvokeExpr{Arguments:[]*ast.Argument{
		{Value:first}, {Value:second},
	}}

	_, _, err := signature.InstantiateFromAST(actual, invocation, "call.m")
	var conflict *GenericConstraintError
	if !errors.As(err, &conflict) {
		t.Fatalf("InstantiateFromAST() error = %v, want GenericConstraintError", err)
	}
	if len(conflict.Evidence) != 2 {
		t.Fatalf("evidence count = %d, want 2: %+v", len(conflict.Evidence), conflict.Evidence)
	}
	locations := map[string]SourceSpan{}
	for _, evidence := range conflict.Evidence {
		if evidence.Location == nil {
			t.Fatalf("evidence has no invocation location: %+v", evidence)
		}
		locations[evidence.SourcePath] = *evidence.Location
	}
	firstLocation, ok := locations["parameter.first"]
	if !ok || firstLocation.File != "call.m" || firstLocation.Start != 12 || firstLocation.StartLine != 2 {
		t.Fatalf("first argument location = %+v, ok=%v", firstLocation, ok)
	}
	secondLocation, ok := locations["parameter.second"]
	if !ok || secondLocation.File != "call.m" || secondLocation.Start != 24 || secondLocation.StartColumn != 15 {
		t.Fatalf("second argument location = %+v, ok=%v", secondLocation, ok)
	}
	if conflict.Location == nil || conflict.Location.Start != 12 {
		t.Fatalf("primary diagnostic location = %+v, want first conflicting argument", conflict.Location)
	}
}


func TestGenericSignatureInstantiateFromASTMapsNamedArguments(t *testing.T) {
	variable := Type{Kind:TypeVariable, Name:"T"}
	signature := GenericSignature{
		Parameters:[]GenericParameter{{Name:"T"}},
		Function:genericTestPairFunction(variable, variable, variable),
	}
	actual := genericTestPairFunction(primitive("number"), primitive("text"), primitive("number"))
	first := &ast.Literal{Base:ast.Base{Range:ast.Span{
		Start:token.Position{Offset:40, Line:4, Column:5},
		End:token.Position{Offset:46, Line:4, Column:11},
	}}, Kind:token.Identifier, Value:"first"}
	second := &ast.Literal{Base:ast.Base{Range:ast.Span{
		Start:token.Position{Offset:10, Line:2, Column:7},
		End:token.Position{Offset:16, Line:2, Column:13},
	}}, Kind:token.Identifier, Value:"second"}
	invocation := &ast.InvokeExpr{Arguments:[]*ast.Argument{
		{Name:&ast.Identifier{Name:"second"}, Value:second},
		{Name:&ast.Identifier{Name:"first"}, Value:first},
	}}

	_, _, err := signature.InstantiateFromAST(actual, invocation, "named-call.m")
	var conflict *GenericConstraintError
	if !errors.As(err, &conflict) {
		t.Fatalf("InstantiateFromAST() error = %v, want GenericConstraintError", err)
	}
	locations := map[string]SourceSpan{}
	for _, evidence := range conflict.Evidence {
		if evidence.Location != nil { locations[evidence.SourcePath] = *evidence.Location }
	}
	if got := locations["parameter.first"]; got.File != "named-call.m" || got.Start != 40 {
		t.Fatalf("named first argument location = %+v", got)
	}
	if got := locations["parameter.second"]; got.File != "named-call.m" || got.Start != 10 {
		t.Fatalf("named second argument location = %+v", got)
	}
}


func TestGenericSignatureInstantiateFromASTMapsMixedArgumentsWithoutReusingNamedSlots(t *testing.T) {
	variable := Type{Kind:TypeVariable, Name:"T"}
	signature := GenericSignature{
		Parameters:[]GenericParameter{{Name:"T"}},
		Function:genericTestPairFunction(variable, variable, variable),
	}
	actual := genericTestPairFunction(primitive("number"), primitive("text"), primitive("number"))
	namedFirst := &ast.Literal{Base:ast.Base{Range:ast.Span{
		Start:token.Position{Offset:5, Line:1, Column:6},
		End:token.Position{Offset:11, Line:1, Column:12},
	}}, Kind:token.Identifier, Value:"first"}
	positionalSecond := &ast.Literal{Base:ast.Base{Range:ast.Span{
		Start:token.Position{Offset:20, Line:1, Column:21},
		End:token.Position{Offset:26, Line:1, Column:27},
	}}, Kind:token.Identifier, Value:"second"}
	invocation := &ast.InvokeExpr{Arguments:[]*ast.Argument{
		{Name:&ast.Identifier{Name:"first"}, Value:namedFirst},
		{Value:positionalSecond},
	}}

	_, _, err := signature.InstantiateFromAST(actual, invocation, "mixed-call.m")
	var conflict *GenericConstraintError
	if !errors.As(err, &conflict) {
		t.Fatalf("InstantiateFromAST() error = %v, want GenericConstraintError", err)
	}
	locations := map[string]SourceSpan{}
	for _, evidence := range conflict.Evidence {
		if evidence.Location != nil { locations[evidence.SourcePath] = *evidence.Location }
	}
	if got := locations["parameter.first"]; got.File != "mixed-call.m" || got.Start != 5 {
		t.Fatalf("named first argument location = %+v", got)
	}
	if got := locations["parameter.second"]; got.File != "mixed-call.m" || got.Start != 20 {
		t.Fatalf("positional second argument location = %+v", got)
	}
}


func TestGenericSignaturePropagatesDeclaredRelationSourceLocations(t *testing.T) {
	a := Type{Kind: TypeVariable, Name: "A"}
	b := Type{Kind: TypeVariable, Name: "B"}
	lowerLocation := &SourceSpan{
		File: "signature.m", Start: 20, End: 25,
		StartLine: 2, StartColumn: 5, EndLine: 2, EndColumn: 10,
	}
	upperLocation := &SourceSpan{
		File: "signature.m", Start: 40, End: 44,
		StartLine: 4, StartColumn: 5, EndLine: 4, EndColumn: 9,
	}
	upper := primitive("text")
	signature := GenericSignature{
		Parameters: []GenericParameter{
			{Name: "A"},
			{Name: "B", LowerBound: &a, LowerBoundLocation: lowerLocation,
				UpperBound: &upper, UpperBoundLocation: upperLocation},
		},
		Function: Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{
				{Name: "first", Type: a},
				{Name: "second", Type: b},
			},
			Return: typePointer(a),
		},
	}
	actual := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "first", Type: primitive("number")},
			{Name: "second", Type: primitive("text")},
		},
		Return: typePointer(primitive("number")),
	}
	_, _, err := signature.Instantiate(actual)
	conflict, ok := err.(*GenericConstraintError)
	if !ok {
		t.Fatalf("Instantiate() error = %T %v, want propagated GenericConstraintError", err, err)
	}
	if conflict.Variable != "B" {
		t.Fatalf("conflict variable = %q, want B", conflict.Variable)
	}
	foundRelation := false
	for _, evidence := range conflict.Evidence {
		for _, edge := range evidence.PropagationEdges {
			if edge.RelationID == "" {
				continue
			}
			foundRelation = true
			if edge.RelationSub != "A" || edge.RelationSuper != "B" ||
				edge.From != "A" || edge.To != "B" ||
				edge.RelationLocation == nil || *edge.RelationLocation != *lowerLocation {
				t.Fatalf("declared lower-bound relation provenance = %+v", edge)
			}
		}
	}
	if !foundRelation {
		t.Fatalf("propagated evidence omitted declared relation provenance: %+v", conflict.Evidence)
	}
	foundDeclaration := false
	for _, related := range conflict.Related {
		if related.Message == "lower bound declared here" && related.Location == *lowerLocation {
			foundDeclaration = true
		}
	}
	if !foundDeclaration {
		t.Fatalf("lower-bound declaration location missing from related diagnostics: %+v", conflict.Related)
	}
}


func TestGenericSignaturePropagatesDeclaredUpperRelationSourceLocations(t *testing.T) {
	a := Type{Kind: TypeVariable, Name: "A"}
	b := Type{Kind: TypeVariable, Name: "B"}
	upperLocation := &SourceSpan{
		File: "signature.m", Start: 50, End: 55,
		StartLine: 5, StartColumn: 5, EndLine: 5, EndColumn: 10,
	}
	number := primitive("number")
	signature := GenericSignature{
		Parameters: []GenericParameter{
			{Name: "A", UpperBound: &b, UpperBoundLocation: upperLocation},
			{Name: "B", UpperBound: &number},
		},
		Function: Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{
				{Name: "first", Type: a},
				{Name: "second", Type: b},
			},
			Return: typePointer(a),
		},
	}
	actual := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "first", Type: primitive("text")},
			{Name: "second", Type: primitive("number")},
		},
		Return: typePointer(primitive("text")),
	}
	_, _, err := signature.Instantiate(actual)
	conflict, ok := err.(*GenericConstraintError)
	if !ok {
		t.Fatalf("Instantiate() error = %T %v, want propagated GenericConstraintError", err, err)
	}
	if conflict.Variable != "A" {
		t.Fatalf("conflict variable = %q, want A", conflict.Variable)
	}
	foundRelation := false
	for _, evidence := range conflict.Evidence {
		for _, edge := range evidence.PropagationEdges {
			if edge.RelationID == "" {
				continue
			}
			foundRelation = true
			if edge.RelationSub != "A" || edge.RelationSuper != "B" ||
				edge.From != "B" || edge.To != "A" || edge.BoundKind != "upper" ||
				edge.RelationLocation == nil || *edge.RelationLocation != *upperLocation {
				t.Fatalf("declared upper-bound relation provenance = %+v", edge)
			}
		}
	}
	if !foundRelation {
		t.Fatalf("propagated evidence omitted declared upper relation provenance: %+v", conflict.Evidence)
	}
}


func TestGenericSignatureStructuralConflictReportsOriginatingBoundLocation(t *testing.T) {
	u := Type{Kind: TypeVariable, Name: "U"}
	t := Type{Kind: TypeVariable, Name: "T"}
	list := func(item Type) Type {
		return Type{Kind: TypeList, Item: typePointer(item)}
	}
	lowerSpan := &SourceSpan{
		File: "signature.m", Start: 30, End: 42,
		StartLine: 3, StartColumn: 8, EndLine: 3, EndColumn: 20,
	}
	binderSpan := &SourceSpan{File: "signature.m", Start: 10, End: 11}
	signature := GenericSignature{
		Parameters: []GenericParameter{
			{Name: "T", LowerBound: typePointer(list(u)), Location: binderSpan, LowerBoundLocation: lowerSpan},
			{Name: "U"},
		},
		Function: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
			{Name: "items", Type: t},
			{Name: "value", Type: u},
		}, Return: typePointer(primitive("boolean"))},
	}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "items", Type: list(primitive("number"))},
		{Name: "value", Type: primitive("text")},
	}, Return: typePointer(primitive("boolean"))}

	firstArgument := &ast.Literal{Base: ast.Base{Range: ast.Span{
		Start: token.Position{Offset: 12, Line: 2, Column: 3},
		End: token.Position{Offset: 20, Line: 2, Column: 11},
	}}, Kind: token.Identifier, Value: "items"}
	secondArgument := &ast.Literal{Base: ast.Base{Range: ast.Span{
		Start: token.Position{Offset: 24, Line: 2, Column: 15},
		End: token.Position{Offset: 29, Line: 2, Column: 20},
	}}, Kind: token.Identifier, Value: "value"}
	invocation := &ast.InvokeExpr{Arguments: []*ast.Argument{
		{Value: firstArgument}, {Value: secondArgument},
	}}
	_, _, err := signature.InstantiateFromAST(actual, invocation, "call.m")
	var conflict *GenericConstraintError
	if !errors.As(err, &conflict) {
		t.Fatalf("InstantiateFromAST() error = %v, want structural dependent-bound conflict", err)
	}
	if conflict.Variable != "U" {
		t.Fatalf("conflict variable = %q, want U", conflict.Variable)
	}
	foundOriginEvidence := false
	for _, evidence := range conflict.Evidence {
		if evidence.SourcePath == "declared.T.lower" {
			foundOriginEvidence = true
			if evidence.Location == nil || *evidence.Location != *lowerSpan {
				t.Fatalf("structural bound evidence location = %+v, want %+v", evidence.Location, lowerSpan)
			}
		}
	}
	if !foundOriginEvidence {
		t.Fatalf("conflict evidence omitted originating structural bound: %+v", conflict.Evidence)
	}
	foundCallSiteEvidence := false
	for _, evidence := range conflict.Evidence {
		if evidence.SourcePath == "parameter.value" {
			foundCallSiteEvidence = true
			if evidence.Location == nil || evidence.Location.File != "call.m" ||
				evidence.Location.Start != 24 || evidence.Location.StartColumn != 15 {
				t.Fatalf("call-site evidence location = %+v, want second argument span", evidence.Location)
			}
		}
	}
	if !foundCallSiteEvidence {
		t.Fatalf("conflict evidence omitted call-site argument: %+v", conflict.Evidence)
	}
	foundBoundRelated := false
	for _, related := range conflict.Related {
		if related.Message == "lower bound declared here" && related.Location == *lowerSpan {
			foundBoundRelated = true
		}
	}
	if !foundBoundRelated {
		t.Fatalf("diagnostic omitted originating T lower-bound declaration: %+v", conflict.Related)
	}
}

func TestGenericConstraintConflictReportsNestedRelationDeclaration(t *testing.T) {
	relationSpan := SourceSpan{
		File: "signature.m", Start: 70, End: 82,
		StartLine: 7, StartColumn: 4, EndLine: 7, EndColumn: 16,
	}
	conflict := &GenericConstraintError{
		Variable: "B",
		Evidence: []GenericConstraintEvidence{{
			SourcePath: "parameter.value",
			SourceSegments: []string{"parameter.value"},
			PropagationEdges: []GenericConstraintPropagationStep{{
				From: "A", To: "B", RelationSub: "A", RelationSuper: "B",
				RelationID: "A<:B", RelationLocation: &relationSpan,
			}},
		}},
	}
	attachGenericConstraintDeclarationLocations(conflict, []GenericParameter{{Name: "B"}})
	diagnostic := conflict.Diagnostic()
	if len(diagnostic.Related) != 1 ||
		diagnostic.Related[0].Message != "generic relation A <: B declared here" ||
		diagnostic.Related[0].Location != relationSpan {
		t.Fatalf("nested relation declaration missing from diagnostic: %+v", diagnostic.Related)
	}
}


func TestGenericConstraintRelatedLocationsHaveCanonicalOrderAndDeduplicate(t *testing.T) {
	spanA := SourceSpan{File: "a.m", Start: 10, End: 15}
	spanB := SourceSpan{File: "b.m", Start: 20, End: 25}
	spanC := SourceSpan{File: "c.m", Start: 30, End: 35}
	parameters := []GenericParameter{
		{Name: "Z", UpperBoundLocation: &spanC},
		{Name: "A", LowerBoundLocation: &spanA, Location: &spanB},
	}
	evidenceA := GenericConstraintEvidence{
		SourceSegments: []string{"declared.Z.upper", "declared.A.lower"},
		PropagationEdges: []GenericConstraintPropagationStep{{
			RelationSub: "A", RelationSuper: "Z", RelationLocation: &spanB,
		}},
	}
	evidenceB := GenericConstraintEvidence{
		SourceSegments: []string{"declared.A.lower"},
		PropagationEdges: []GenericConstraintPropagationStep{{
			RelationSub: "A", RelationSuper: "Z", RelationLocation: &spanB,
		}},
	}
	build := func(evidence []GenericConstraintEvidence, params []GenericParameter) []GenericRelatedInformation {
		conflict := &GenericConstraintError{Variable: "A", Evidence: evidence}
		attachGenericConstraintDeclarationLocations(conflict, params)
		return append([]GenericRelatedInformation(nil), conflict.Related...)
	}
	first := build([]GenericConstraintEvidence{evidenceA, evidenceB}, parameters)
	second := build([]GenericConstraintEvidence{evidenceB, evidenceA}, []GenericParameter{
		parameters[1], parameters[0],
	})
	if len(first) != 4 {
		t.Fatalf("related locations = %+v, want four unique source/message pairs", first)
	}
	if len(second) != len(first) {
		t.Fatalf("permuted related locations = %+v, want %d entries", second, len(first))
	}
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("related ordering depends on collection order at %d: first=%+v second=%+v", i, first, second)
		}
	}
	if first[0].Location.File != "a.m" || first[1].Location.File != "b.m" ||
		first[2].Location.File != "b.m" || first[3].Location.File != "c.m" {
		t.Fatalf("related locations are not in canonical file/range order: %+v", first)
	}
}


func TestGenericConstraintMergePreservesAllBoundOrigins(t *testing.T) {
	left := NewGenericConstraintSet()
	right := NewGenericConstraintSet()
	bound := primitive("number")
	if err := left.AddLowerBoundAt("T", bound, "declared.T.lower"); err != nil {
		t.Fatal(err)
	}
	if err := right.AddLowerBoundAt("T", bound, "argument.first"); err != nil {
		t.Fatal(err)
	}
	if err := right.AddLowerBoundAt("T", bound, "argument.second"); err != nil {
		t.Fatal(err)
	}
	if err := left.Merge(right); err != nil {
		t.Fatalf("Merge() error = %v", err)
	}
	got := left.lowerSources["T"][bound.String()]
	want := "argument.first; argument.second; declared.T.lower"
	if got != want {
		t.Fatalf("merged lower-bound origins = %q, want %q", got, want)
	}
	if source := genericBoundSource(left.lowerSources, "T", bound); source != want {
		t.Fatalf("solver-visible lower-bound origin = %q, want %q", source, want)
	}
}

func TestGenericConstraintCloneDetachesBoundProvenanceMaps(t *testing.T) {
	original := NewGenericConstraintSet()
	bound := primitive("number")
	if err := original.AddLowerBoundAt("T", bound, "declared.T.lower"); err != nil {
		t.Fatal(err)
	}
	clone := original.Clone()
	if err := clone.AddLowerBoundAt("T", bound, "argument.value"); err != nil {
		t.Fatal(err)
	}
	if got := genericBoundSource(original.lowerSources, "T", bound); got != "declared.T.lower" {
		t.Fatalf("original provenance mutated through clone: %q", got)
	}
	if got := genericBoundSource(clone.lowerSources, "T", bound); got != "argument.value; declared.T.lower" {
		t.Fatalf("clone provenance = %q, want both origins", got)
	}
}

func TestGenericInferenceCacheReturnsDetachedNestedTypes(t *testing.T) {
	constraints := NewGenericConstraintSet()
	cache := NewGenericInferenceCache(4)
	nested := Type{Kind: TypeList, Item: typePointer(primitive("number"))}
	cache.Store(constraints, map[string]Type{"T": nested})

	first, ok := cache.Get(constraints)
	if !ok {
		t.Fatal("cache.Get() missed stored substitution")
	}
	firstType := first["T"]
	if firstType.Item == nil {
		t.Fatal("cached list item is nil")
	}
	firstType.Item.Name = "corrupted"
	first["T"] = firstType

	second, ok := cache.Get(constraints)
	if !ok {
		t.Fatal("second cache.Get() missed stored substitution")
	}
	if second["T"].Item == nil || second["T"].Item.Name != "number" {
		t.Fatalf("cache entry was mutated through returned substitution: %#v", second["T"])
	}
}


func TestGenericSubtypeRelationRetainsAllDeclarationLocations(t *testing.T) {
	first := SourceSpan{File: "z.m", Start: 40, End: 45, StartLine: 4, StartColumn: 1, EndLine: 4, EndColumn: 6}
	second := SourceSpan{File: "a.m", Start: 10, End: 15, StartLine: 1, StartColumn: 2, EndLine: 1, EndColumn: 7}
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelationAt("T", "U", &first); err != nil { t.Fatal(err) }
	if err := constraints.AddSubtypeRelationAt("T", "U", &second); err != nil { t.Fatal(err) }
	if err := constraints.AddSubtypeRelationAt("T", "U", &first); err != nil { t.Fatal(err) }
	if len(constraints.relations) != 1 { t.Fatalf("logical relation count = %d, want 1", len(constraints.relations)) }
	relation := constraints.relations[0]
	if relation.Location == nil || *relation.Location != first {
		t.Fatalf("primary relation location = %+v, want first declaration %+v", relation.Location, first)
	}
	if len(relation.Locations) != 2 || relation.Locations[0] != second || relation.Locations[1] != first {
		t.Fatalf("relation locations = %+v, want sorted unique spans [%+v %+v]", relation.Locations, second, first)
	}
}

func TestGenericSubtypeRelationMergeCloneAndFingerprintRetainLocations(t *testing.T) {
	first := SourceSpan{File: "first.m", Start: 1, End: 3}
	second := SourceSpan{File: "second.m", Start: 5, End: 8}
	left := NewGenericConstraintSet()
	right := NewGenericConstraintSet()
	if err := left.AddSubtypeRelationAt("T", "U", &first); err != nil { t.Fatal(err) }
	if err := right.AddSubtypeRelationAt("T", "U", &second); err != nil { t.Fatal(err) }
	before := left.Fingerprint()
	if err := left.Merge(right); err != nil { t.Fatalf("Merge() error = %v", err) }
	if left.Fingerprint() == before { t.Fatal("fingerprint did not change after adding relation declaration provenance") }
	if got := left.relations[0].Locations; len(got) != 2 || got[0] != first || got[1] != second {
		t.Fatalf("merged relation locations = %+v, want both declarations", got)
	}
	clone := left.Clone()
	if len(clone.relations[0].Locations) != 2 { t.Fatalf("cloned relation locations = %+v", clone.relations[0].Locations) }
	clone.relations[0].Locations[0].File = "mutated.m"
	if left.relations[0].Locations[0].File != "first.m" {
		t.Fatal("mutating cloned relation locations changed original")
	}
}

func TestGenericConstraintEvidenceCarriesAllRelationDeclarationLocations(t *testing.T) {
	first := SourceSpan{File: "one.m", Start: 1, End: 2}
	second := SourceSpan{File: "two.m", Start: 3, End: 4}
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelationAt("T", "U", &first); err != nil { t.Fatal(err) }
	if err := constraints.AddSubtypeRelationAt("T", "U", &second); err != nil { t.Fatal(err) }
	evidence := genericConstraintEvidence(primitive("number"), "argument.value", "T -> U", "lower", constraints.relations...)
	if len(evidence.PropagationEdges) != 1 { t.Fatalf("propagation edges = %+v", evidence.PropagationEdges) }
	edge := evidence.PropagationEdges[0]
	if len(edge.RelationLocations) != 2 || edge.RelationLocations[0] != first || edge.RelationLocations[1] != second {
		t.Fatalf("evidence relation locations = %+v, want both declaration spans", edge.RelationLocations)
	}
	if len(edge.RelationOrigins) != 2 || edge.RelationOrigins[0].ID == "" || edge.RelationOrigins[1].ID == "" {
		t.Fatalf("evidence relation origins = %+v, want stable origin IDs", edge.RelationOrigins)
	}
	diagnostic := (&GenericConstraintError{Evidence: []GenericConstraintEvidence{evidence}}).Diagnostic()
	diagnostic.Evidence[0].PropagationEdges[0].RelationLocations[0].File = "diagnostic.m"
	if evidence.PropagationEdges[0].RelationLocations[0].File != "one.m" {
		t.Fatal("Diagnostic() returned aliased relation declaration locations")
	}
}


func TestGenericConstraintDiagnosticReportsEveryRelationDeclaration(t *testing.T) {
	first := SourceSpan{File: "alpha.m", Start: 10, End: 14}
	second := SourceSpan{File: "beta.m", Start: 20, End: 24}
	constraintErr := &GenericConstraintError{
		Variable: "T",
		Evidence: []GenericConstraintEvidence{{
			PropagationEdges: []GenericConstraintPropagationStep{{
				RelationSub: "T", RelationSuper: "U",
				RelationLocation: &second,
				RelationLocations: []SourceSpan{second, first},
			}},
		}},
	}
	attachGenericConstraintDeclarationLocations(constraintErr, nil)
	if len(constraintErr.Related) != 2 {
		t.Fatalf("related declarations = %+v, want both spans", constraintErr.Related)
	}
	if constraintErr.Related[0].Location != first || constraintErr.Related[1].Location != second {
		t.Fatalf("related declarations not canonical: %+v", constraintErr.Related)
	}
}


func TestGenericRelationOriginIDsAreStableAndIndependentlyRemovable(t *testing.T) {
	first := SourceSpan{File: "origin-a.m", Start: 10, End: 15, StartLine: 2, StartColumn: 1, EndLine: 2, EndColumn: 6}
	second := SourceSpan{File: "origin-b.m", Start: 20, End: 25, StartLine: 4, StartColumn: 1, EndLine: 4, EndColumn: 6}
	build := func(reverse bool) *GenericConstraintSet {
		set := NewGenericConstraintSet()
		locations := []SourceSpan{first, second}
		if reverse { locations[0], locations[1] = locations[1], locations[0] }
		for _, location := range locations {
			if err := set.AddSubtypeRelationAt("T", "U", &location); err != nil { t.Fatal(err) }
		}
		return set
	}
	left, right := build(false), build(true)
	leftOrigins := canonicalGenericRelationOrigins(left.relations[0])
	rightOrigins := canonicalGenericRelationOrigins(right.relations[0])
	if len(leftOrigins) != 2 || len(rightOrigins) != 2 { t.Fatalf("origin counts: left=%+v right=%+v", leftOrigins, rightOrigins) }
	for i := range leftOrigins {
		if leftOrigins[i] != rightOrigins[i] { t.Fatalf("origin IDs depend on insertion order: left=%+v right=%+v", leftOrigins, rightOrigins) }
	}
	if left.Fingerprint() != right.Fingerprint() { t.Fatal("relation fingerprint depends on declaration insertion order") }
	if !left.RemoveSubtypeRelationOrigin(leftOrigins[0].ID) { t.Fatal("RemoveSubtypeRelationOrigin() did not remove known origin") }
	if len(left.relations) != 1 { t.Fatalf("removing one origin removed logical relation: %+v", left.relations) }
	remaining := canonicalGenericRelationOrigins(left.relations[0])
	if len(remaining) != 1 || remaining[0].ID != leftOrigins[1].ID { t.Fatalf("remaining origins = %+v, want %+v", remaining, leftOrigins[1]) }
	if left.RemoveSubtypeRelationOrigin(leftOrigins[0].ID) { t.Fatal("removed origin was removed twice") }
	if !left.RemoveSubtypeRelationOrigin(leftOrigins[1].ID) { t.Fatal("last origin was not removable") }
	if len(left.relations[0].Locations) != 0 || left.relations[0].Location != nil { t.Fatalf("last origin removal left stale locations: %+v", left.relations[0]) }
}

func TestGenericRelationOriginIDsParticipateInFingerprintAndSnapshots(t *testing.T) {
	first := SourceSpan{File: "one.m", Start: 1, End: 2}
	second := SourceSpan{File: "two.m", Start: 3, End: 4}
	set := NewGenericConstraintSet()
	if err := set.AddSubtypeRelationAt("T", "U", &first); err != nil { t.Fatal(err) }
	before := set.Fingerprint()
	if err := set.AddSubtypeRelationAt("T", "U", &second); err != nil { t.Fatal(err) }
	if set.Fingerprint() == before { t.Fatal("adding origin did not change fingerprint") }
	snapshot := set.GraphSnapshot()
	if len(snapshot.Edges) != 1 || len(snapshot.Edges[0].Origins) != 2 { t.Fatalf("snapshot origins = %+v", snapshot.Edges) }
	for _, origin := range snapshot.Edges[0].Origins {
		if origin.ID == "" || origin.ID != genericRelationOriginID(snapshot.Edges[0].ID, origin.Location) {
			t.Fatalf("invalid stable origin identity: %+v", origin)
		}
	}
	snapshot.Edges[0].Origins[0].Location.File = "mutated.m"
	again := set.GraphSnapshot()
	if again.Edges[0].Origins[0].Location.File == "mutated.m" { t.Fatal("snapshot origin locations alias constraint set") }
}


func TestRemoveSubtypeRelationDeletesLogicalEdgeAndAllOrigins(t *testing.T) {
	first := SourceSpan{File: "first.m", Start: 1, End: 2}
	second := SourceSpan{File: "second.m", Start: 3, End: 4}
	set := NewGenericConstraintSet()
	if err := set.AddSubtypeRelationAt("T", "U", &first); err != nil { t.Fatal(err) }
	if err := set.AddSubtypeRelationAt("T", "U", &second); err != nil { t.Fatal(err) }
	_ = set.RelationComponents()
	if !set.RemoveSubtypeRelation("T", "U") { t.Fatal("RemoveSubtypeRelation() did not remove existing edge") }
	if len(set.relations) != 0 { t.Fatalf("logical edge remains after removal: %+v", set.relations) }
	if len(set.RelationComponents()) != 0 { t.Fatalf("removed edge remains in component graph: %+v", set.RelationComponents()) }
	if set.RemoveSubtypeRelation("T", "U") { t.Fatal("removing absent edge should return false") }
}

func TestReplaceSubtypeRelationOriginsIsAtomicAndCanonical(t *testing.T) {
	first := SourceSpan{File: "a.m", Start: 1, End: 2}
	second := SourceSpan{File: "b.m", Start: 3, End: 4}
	third := SourceSpan{File: "c.m", Start: 5, End: 6}
	set := NewGenericConstraintSet()
	if err := set.AddSubtypeRelation("T", "U"); err != nil { t.Fatal(err) }
	if err := set.ReplaceSubtypeRelationOrigins("T", "U", []SourceSpan{second, first, second}); err != nil { t.Fatal(err) }
	relation := set.relations[0]
	if relation.Location == nil || *relation.Location != first { t.Fatalf("primary location = %+v, want canonical first span", relation.Location) }
	if len(relation.Locations) != 2 || relation.Locations[0] != first || relation.Locations[1] != second { t.Fatalf("locations = %+v, want deduplicated canonical order", relation.Locations) }
	version := set.relationVersion
	if err := set.ReplaceSubtypeRelationOrigins("T", "U", []SourceSpan{first, second, first}); err != nil { t.Fatal(err) }
	if set.relationVersion != version { t.Fatal("no-op provenance replacement invalidated relation graph") }
	before := set.Fingerprint()
	if err := set.ReplaceSubtypeRelationOrigins("missing", "edge", []SourceSpan{third}); err == nil { t.Fatal("replacing origins for absent relation should fail") }
	if set.Fingerprint() != before { t.Fatal("failed replacement mutated constraint set") }
	if err := set.ReplaceSubtypeRelationOrigins("T", "U", nil); err != nil { t.Fatal(err) }
	if len(set.relations) != 1 || set.relations[0].Location != nil || len(set.relations[0].Locations) != 0 { t.Fatalf("clearing origins removed edge or retained metadata: %+v", set.relations) }
}

func TestUpdateSubtypeRelationsCommitsAtomically(t *testing.T) {
	first := SourceSpan{File: "old.m", Start: 1, End: 2}
	second := SourceSpan{File: "new.m", Start: 3, End: 4}
	set := NewGenericConstraintSet()
	if err := set.AddSubtypeRelationAt("T", "U", &first); err != nil { t.Fatal(err) }
	before := set.Fingerprint()
	err := set.UpdateSubtypeRelations(
		[]GenericSubtypeRelationKey{{Sub: "T", Super: "U"}},
		[]GenericTypeRelation{{Sub: "U", Super: "V"}, {Sub: "", Super: "invalid"}},
	)
	if err == nil { t.Fatal("invalid batch update should fail") }
	if set.Fingerprint() != before { t.Fatal("failed batch update partially mutated receiver") }
	if len(set.relations) != 1 || set.relations[0].Sub != "T" || set.relations[0].Super != "U" { t.Fatalf("failed update changed logical edges: %+v", set.relations) }

	if err := set.UpdateSubtypeRelations(
		[]GenericSubtypeRelationKey{{Sub: "T", Super: "U"}},
		[]GenericTypeRelation{{Sub: "U", Super: "V", Locations: []SourceSpan{second}}},
	); err != nil { t.Fatal(err) }
	if len(set.relations) != 1 || set.relations[0].Sub != "U" || set.relations[0].Super != "V" { t.Fatalf("committed edges = %+v", set.relations) }
	if len(set.relations[0].Locations) != 1 || set.relations[0].Locations[0] != second { t.Fatalf("committed provenance = %+v", set.relations[0].Locations) }

	third := SourceSpan{File: "additional.m", Start: 7, End: 8}
	if err := set.UpdateSubtypeRelations(nil, []GenericTypeRelation{{Sub: "U", Super: "V", Location: &third}}); err != nil { t.Fatal(err) }
	if len(set.relations[0].Locations) != 2 { t.Fatalf("additive update discarded existing origins: %+v", set.relations[0].Locations) }
}

// Structural dependent-bound propagation must not depend on the source order
// of generic binders. A nested U reference in T's record/list upper bound
// contributes evidence for U, which is then checked against U's own bound.
func TestGenericSignatureDependentStructuralBoundsIgnoreBinderOrder(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	uVar := Type{Kind: TypeVariable, Name: "U"}
	listU := Type{Kind: TypeList, Item: typePointer(uVar)}
	recordBound := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "items", Type: listU},
	}}
	number := primitive("number")
	signatures := []GenericSignature{
		{
			Parameters: []GenericParameter{
				{Name: "T", UpperBound: &recordBound},
				{Name: "U", UpperBound: &number},
			},
			Function: genericTestPairFunction(tVar, uVar, tVar),
		},
		{
			Parameters: []GenericParameter{
				{Name: "U", UpperBound: &number},
				{Name: "T", UpperBound: &recordBound},
			},
			Function: genericTestPairFunction(tVar, uVar, tVar),
		},
	}
	actualRecord := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "items", Type: Type{Kind: TypeList, Item: typePointer(number)}},
	}}
	actual := genericTestPairFunction(actualRecord, number, actualRecord)

	var expectedInstantiation Type
	for index, signature := range signatures {
		instantiated, substitution, err := signature.Instantiate(actual)
		if err != nil {
			t.Fatalf("binder order %d: Instantiate() error = %v", index, err)
		}
		for _, name := range []string{"T", "U"} {
			got, exists := substitution[name]
			if !exists || got.String() != map[string]string{"T": actualRecord.String(), "U": "number"}[name] {
				t.Fatalf("binder order %d: substitution[%s] = %v, want inferred concrete type", index, name, got)
			}
		}
		if index == 0 {
			expectedInstantiation = instantiated
		} else if instantiated.String() != expectedInstantiation.String() {
			t.Fatalf("instantiation differs by binder order: %v vs %v", instantiated, expectedInstantiation)
		}
	}
}

// A structural bound can reveal a second binder whose own structural bound
// reveals a third binder. The solver must run another propagation pass after
// the first newly discovered candidate is solved.
func TestGenericSignaturePropagatesMultiHopStructuralBounds(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	uVar := Type{Kind: TypeVariable, Name: "U"}
	vVar := Type{Kind: TypeVariable, Name: "V"}
	listU := Type{Kind: TypeList, Item: typePointer(uVar)}
	listV := Type{Kind: TypeList, Item: typePointer(vVar)}
	number := primitive("number")
	signature := GenericSignature{
		// Reverse dependency order deliberately: T -> U -> V.
		Parameters: []GenericParameter{
			{Name: "V", UpperBound: &number},
			{Name: "U", UpperBound: &listV},
			{Name: "T", UpperBound: &listU},
		},
		Function: genericTestFunction(tVar, tVar),
	}
	actualNested := Type{Kind: TypeList, Item: typePointer(Type{
		Kind: TypeList, Item: typePointer(number),
	})}
	actual := genericTestFunction(actualNested, actualNested)

	instantiated, substitution, err := signature.Instantiate(actual)
	if err != nil {
		t.Fatalf("Instantiate() error = %v", err)
	}
	want := map[string]Type{
		"T": actualNested,
		"U": {Kind: TypeList, Item: typePointer(number)},
		"V": number,
	}
	for name, expected := range want {
		got, exists := substitution[name]
		if !exists || got.String() != expected.String() {
			t.Fatalf("substitution[%s] = %v (exists=%v), want %v", name, got, exists, expected)
		}
	}
	if instantiated.Return == nil || instantiated.Return.String() != actualNested.String() {
		t.Fatalf("instantiated return = %v, want %v", instantiated.Return, actualNested)
	}
}

// Structural dependency solving is independent of binder declaration order,
// including permutations that place downstream binders before their sources.
func TestGenericSignatureMultiHopStructuralBoundsArePermutationInvariant(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	uVar := Type{Kind: TypeVariable, Name: "U"}
	vVar := Type{Kind: TypeVariable, Name: "V"}
	list := func(item Type) Type { return Type{Kind: TypeList, Item: typePointer(item)} }
	number := primitive("number")
	parameters := map[string]GenericParameter{
		"T": {Name: "T", UpperBound: typePointer(list(uVar))},
		"U": {Name: "U", UpperBound: typePointer(list(vVar))},
		"V": {Name: "V", UpperBound: &number},
	}
	orders := [][]string{
		{"T", "U", "V"}, {"T", "V", "U"},
		{"U", "T", "V"}, {"U", "V", "T"},
		{"V", "T", "U"}, {"V", "U", "T"},
	}
	actualNested := list(list(number))
	actual := genericTestFunction(actualNested, actualNested)
	var canonical string
	for index, order := range orders {
		binders := make([]GenericParameter, 0, len(order))
		for _, name := range order { binders = append(binders, parameters[name]) }
		signature := GenericSignature{Parameters: binders, Function: genericTestFunction(tVar, tVar)}
		instantiated, substitution, err := signature.Instantiate(actual)
		if err != nil { t.Fatalf("order %v: Instantiate() error = %v", order, err) }
		want := map[string]Type{"T": actualNested, "U": list(number), "V": number}
		for name, expected := range want {
			got, exists := substitution[name]
			if !exists || got.String() != expected.String() {
				t.Fatalf("order %v: substitution[%s] = %v (exists=%v), want %v", order, name, got, exists, expected)
			}
		}
		if index == 0 { canonical = instantiated.String() } else if instantiated.String() != canonical {
			t.Fatalf("order %v: instantiated type %s differs from %s", order, instantiated, canonical)
		}
	}
}

func TestGenericStructuralBoundPropagationOrderUsesDependencyGraph(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	uVar := Type{Kind: TypeVariable, Name: "U"}
	vVar := Type{Kind: TypeVariable, Name: "V"}
	list := func(item Type) Type { return Type{Kind: TypeList, Item: typePointer(item)} }
	parameters := []GenericParameter{
		{Name: "V"},
		{Name: "U", UpperBound: typePointer(list(vVar))},
		{Name: "T", UpperBound: typePointer(list(uVar))},
	}
	ordered := genericStructuralBoundPropagationOrder(parameters)
	got := make([]string, len(ordered))
	for index, parameter := range ordered { got[index] = parameter.Name }
	want := []string{"T", "U", "V"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("propagation order = %v, want dependency order %v", got, want)
	}
	// A cycle has no topological first member; its fallback order must remain
	// deterministic while the fixed-point solver handles subsequent passes.
	cycle := []GenericParameter{
		{Name: "U", UpperBound: typePointer(list(tVar))},
		{Name: "T", UpperBound: typePointer(list(uVar))},
		{Name: "V"},
	}
	first := genericStructuralBoundPropagationOrder(cycle)
	second := genericStructuralBoundPropagationOrder(cycle)
	firstNames, secondNames := make([]string, len(first)), make([]string, len(second))
	for index := range first { firstNames[index] = first[index].Name }
	for index := range second { secondNames[index] = second[index].Name }
	if strings.Join(firstNames, ",") != strings.Join(secondNames, ",") {
		t.Fatalf("cycle order is nondeterministic: %v vs %v", firstNames, secondNames)
	}
}

func TestGenericStructuralBoundPropagationGroupsStronglyConnectedDependencies(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	uVar := Type{Kind: TypeVariable, Name: "U"}
	list := func(item Type) Type { return Type{Kind: TypeList, Item: typePointer(item)} }
	parameters := []GenericParameter{
		{Name: "V", UpperBound: typePointer(list(tVar))},
		{Name: "U", UpperBound: typePointer(list(tVar))},
		{Name: "T", UpperBound: typePointer(list(uVar))},
		{Name: "W"},
	}
	components := genericStructuralBoundPropagationComponents(parameters)
	got := make([]string, len(components))
	for index, component := range components {
		names := make([]string, len(component))
		for memberIndex, parameter := range component { names[memberIndex] = parameter.Name }
		got[index] = strings.Join(names, ",")
	}
	want := []string{"T,U", "V", "W"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("dependency components = %v, want %v", got, want)
	}
	flattened := genericStructuralBoundPropagationOrder(parameters)
	flatNames := make([]string, len(flattened))
	for index, parameter := range flattened { flatNames[index] = parameter.Name }
	if strings.Join(flatNames, ",") != "T,U,V,W" {
		t.Fatalf("flattened propagation order = %v, want [T U V W]", flatNames)
	}
}
