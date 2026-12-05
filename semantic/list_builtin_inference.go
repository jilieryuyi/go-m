package semantic

import (
	"fmt"

	"github.com/jilieryuyi/go-m/ast"
)

// specializeListBuiltinInvocation re-infers higher-order List callbacks after
// the input element and accumulator types are known. This mirrors the
// row-oriented Table callback specialization without changing runtime values.
func (in *typeInferencer) specializeListBuiltinInvocation(
	invocation *ast.InvokeExpr,
	parameters []FunctionTypeParameter,
	actualTypes map[*ast.Argument]Type,
	fallback Type,
) Type {
	name, identifier := builtinInvocationName(invocation)
	if name != "List.Transform" && name != "List.Select" && name != "List.Accumulate" && name != "List.TransformMany" && name != "List.Combine" && name != "List.Zip" && name != "List.FirstN" && name != "List.LastN" && name != "List.Skip" && name != "List.RemoveItems" && name != "List.Reverse" && name != "List.Buffer" && name != "List.Distinct" {
		return fallback
	}
	if in.resolution == nil {
		return fallback
	}
	binding := in.resolution.NodeBindings[identifier]
	if binding == nil || binding.Symbol == nil || binding.Symbol.Kind != SymbolBuiltin || binding.Symbol.Builtin == nil {
		return fallback
	}
	arguments, _, _ := bindInvocationArguments(invocation.Arguments, parameters)
	byName := make(map[string]*ast.Argument, len(arguments))
	for _, argument := range arguments {
		if argument.argument != nil && argument.parameter >= 0 && argument.parameter < len(parameters) {
			byName[parameters[argument.parameter].Name] = argument.argument
		}
	}
	if name == "List.Combine" {
		listsArgument := byName["lists"]
		if listsArgument == nil { return fallback }
		items, static := staticListItems(listsArgument.Value)
		if !static { return fallback }
		itemType := NeverType()
		for _, item := range items {
			list := in.infer(item)
			if list.Kind != TypeList || list.Item == nil { return fallback }
			itemType = in.commonType(itemType, *list.Item, item.GetSpan())
		}
		if len(items) == 0 { itemType = UnknownType() }
		return Type{Kind: TypeList, Item: typePointer(itemType)}
	}
	if name == "List.Zip" {
		listsArgument := byName["lists"]
		if listsArgument == nil { return fallback }
		listsType, ok := actualTypes[listsArgument]
		if !ok { listsType = in.infer(listsArgument.Value) }
		if listsType.Kind == TypeList && listsType.Item != nil && listsType.Item.Kind == TypeList && listsType.Item.Item != nil {
			return cloneType(listsType)
		}
		items, static := staticListItems(listsArgument.Value)
		if !static { return fallback }
		for _, item := range items {
			candidate := in.infer(item)
			if candidate.Kind != TypeList { return fallback }
		}
		return cloneType(listsType)
	}
	if name == "List.FirstN" || name == "List.LastN" || name == "List.Skip" || name == "List.RemoveItems" {
		listArgument := byName["list"]
		if listArgument == nil { return fallback }
		listType, ok := actualTypes[listArgument]
		if !ok { listType = in.infer(listArgument.Value) }
		if listType.Kind == TypeList { return cloneType(listType) }
		return fallback
	}

	listArgument := byName["list"]
	if listArgument == nil {
		return fallback
	}
	listType, ok := actualTypes[listArgument]
	if !ok {
		listType = in.infer(listArgument.Value)
	}
	if listType.Kind != TypeList || listType.Item == nil {
		return fallback
	}
	elementType := cloneType(*listType.Item)

	switch name {
	case "List.TransformMany":
		collectionArgument := byName["collectionTransform"]
		resultArgument := byName["resultTransform"]
		if collectionArgument == nil || resultArgument == nil { return fallback }
		collectionContext := callbackContextType(elementType)
		clearInferredExpressionTypes(in.result, collectionArgument.Value)
		collectionCallback := in.inferArgument(collectionArgument.Value, collectionContext)
		if collectionCallback.Kind != TypeFunction || collectionCallback.Return == nil || collectionCallback.Return.Kind != TypeList || collectionCallback.Return.Item == nil {
			return fallback
		}
		innerType := cloneType(*collectionCallback.Return.Item)
		resultContext := Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{
				{Name: "outer", Type: cloneType(elementType)},
				{Name: "inner", Type: innerType},
			},
			Return: typePointer(UnknownType()),
		}
		clearInferredExpressionTypes(in.result, resultArgument.Value)
		resultCallback := in.inferArgument(resultArgument.Value, resultContext)
		if resultCallback.Kind != TypeFunction || resultCallback.Return == nil { return fallback }
		return Type{Kind: TypeList, Item: typePointer(cloneType(*resultCallback.Return))}

	case "List.Transform", "List.Select":
		callbackName := "transform"
		resultType := UnknownType()
		if name == "List.Select" {
			callbackName = "selection"
			resultType = primitive("logical")
		}
		callbackArgument := byName[callbackName]
		if callbackArgument == nil {
			return fallback
		}
		clearInferredExpressionTypes(in.result, callbackArgument.Value)
		callback := in.inferArgument(callbackArgument.Value, callbackContextTypeWithReturn(elementType, resultType))
		if callback.Kind != TypeFunction || callback.Return == nil {
			return fallback
		}
		if name == "List.Select" {
			return cloneType(listType)
		}
		return Type{Kind: TypeList, Item: typePointer(cloneType(*callback.Return))}

	case "List.Accumulate":
		seedArgument, callbackArgument := byName["seed"], byName["accumulator"]
		if seedArgument == nil || callbackArgument == nil {
			return fallback
		}
		stateType, exists := actualTypes[seedArgument]
		if !exists {
			stateType = in.infer(seedArgument.Value)
		}
		context := Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{
				{Name: "state", Type: cloneType(stateType)},
				{Name: "current", Type: elementType},
			},
			Return: typePointer(cloneType(stateType)),
		}
		clearInferredExpressionTypes(in.result, callbackArgument.Value)
		callback := in.inferArgument(callbackArgument.Value, context)
		if callback.Kind != TypeFunction || callback.Return == nil {
			return fallback
		}
		if !IsAssignable(*callback.Return, stateType) && callback.Return.Kind != TypeUnknown && stateType.Kind != TypeUnknown {
			in.addDiagnostic(fmt.Sprintf("List.Accumulate accumulator result %s is not assignable to seed type %s", callback.Return.String(), stateType.String()), callbackArgument.GetSpan())
			return UnknownType()
		}
		return cloneType(*callback.Return)
	}
	return fallback
}
