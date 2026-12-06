package ast

import (
	"fmt"
	"reflect"
)

// CloneFunctionExpr returns a deep copy of a function expression. Runtime
// closures use this boundary to detach executable code and its signature from
// caller-owned mutable parser AST nodes.
func CloneFunctionExpr(function *FunctionExpr) *FunctionExpr {
	if function == nil {
		return nil
	}
	clone := *function
	clone.Parameters = cloneSliceShape(function.Parameters)
	for i, parameter := range function.Parameters {
		if parameter == nil {
			continue
		}
		copy := *parameter
		copy.Name = cloneIdentifier(parameter.Name)
		copy.Type = CloneTypeExpr(parameter.Type)
		clone.Parameters[i] = &copy
	}
	clone.ReturnType = CloneTypeExpr(function.ReturnType)
	clone.Body = CloneExpr(function.Body)
	return &clone
}

// cloneSliceShape allocates a destination slice only when the source is non-nil.
// This preserves the observable distinction between nil and empty AST slices.
func cloneSliceShape[T any](source []T) []T {
	if source == nil {
		return nil
	}
	return make([]T, len(source))
}

func cloneIdentifier(identifier *Identifier) *Identifier {
	if identifier == nil {
		return nil
	}
	copy := *identifier
	return &copy
}

// isNilNode recognizes nil interfaces and interfaces containing typed nil pointers.
// A typed nil is a valid representation of an absent optional AST child.
func isNilNode(node interface{}) bool {
	if node == nil {
		return true
	}
	value := reflect.ValueOf(node)
	return value.Kind() == reflect.Ptr && value.IsNil()
}

// CloneExpr deep-copies every expression node currently represented by the AST.
// It panics for an unrecognized node instead of returning the original pointer:
// silently sharing an unknown mutable node would violate the clone contract.
func CloneExpr(expression Expr) Expr {
	if isNilNode(expression) {
		return expression
	}
	switch node := expression.(type) {
	case nil:
		return nil
	case *Identifier:
		return cloneIdentifier(node)
	case *Literal:
		copy := *node
		return &copy
	case *ParenthesizedExpr:
		copy := *node
		copy.Expression = CloneExpr(node.Expression)
		return &copy
	case *LetExpr:
		copy := *node
		copy.Bindings = cloneSliceShape(node.Bindings)
		for i, binding := range node.Bindings {
			if binding == nil {
				continue
			}
			item := *binding
			item.Name = cloneIdentifier(binding.Name)
			item.Value = CloneExpr(binding.Value)
			copy.Bindings[i] = &item
		}
		copy.In = CloneExpr(node.In)
		return &copy
	case *IfExpr:
		copy := *node
		copy.Condition = CloneExpr(node.Condition)
		copy.Then = CloneExpr(node.Then)
		copy.Else = CloneExpr(node.Else)
		return &copy
	case *UnaryExpr:
		copy := *node
		copy.Operand = CloneExpr(node.Operand)
		return &copy
	case *BinaryExpr:
		copy := *node
		copy.Left = CloneExpr(node.Left)
		copy.Right = CloneExpr(node.Right)
		return &copy
	case *AsExpr:
		copy := *node
		copy.Expression = CloneExpr(node.Expression)
		copy.Type = CloneTypeExpr(node.Type)
		return &copy
	case *IsExpr:
		copy := *node
		copy.Expression = CloneExpr(node.Expression)
		copy.Type = CloneTypeExpr(node.Type)
		return &copy
	case *TypeValueExpr:
		copy := *node
		copy.Type = CloneTypeExpr(node.Type)
		return &copy
	case *MetadataExpr:
		copy := *node
		copy.Expression = CloneExpr(node.Expression)
		copy.Metadata = CloneExpr(node.Metadata)
		return &copy
	case *EachExpr:
		copy := *node
		copy.Expression = CloneExpr(node.Expression)
		return &copy
	case *FunctionExpr:
		return CloneFunctionExpr(node)
	case *InvokeExpr:
		copy := *node
		copy.Function = CloneExpr(node.Function)
		copy.Arguments = cloneSliceShape(node.Arguments)
		for i, argument := range node.Arguments {
			if argument == nil {
				continue
			}
			item := *argument
			item.Name = cloneIdentifier(argument.Name)
			item.Value = CloneExpr(argument.Value)
			copy.Arguments[i] = &item
		}
		return &copy
	case *FieldAccessExpr:
		copy := *node
		copy.Target = CloneExpr(node.Target)
		copy.Field = cloneIdentifier(node.Field)
		return &copy
	case *ProjectionExpr:
		copy := *node
		copy.Target = CloneExpr(node.Target)
		copy.Fields = cloneSliceShape(node.Fields)
		for i, field := range node.Fields {
			copy.Fields[i] = cloneIdentifier(field)
		}
		return &copy
	case *ItemAccessExpr:
		copy := *node
		copy.Target = CloneExpr(node.Target)
		copy.Item = CloneExpr(node.Item)
		return &copy
	case *ListExpr:
		copy := *node
		copy.Items = cloneSliceShape(node.Items)
		for i, item := range node.Items {
			copy.Items[i] = CloneExpr(item)
		}
		return &copy
	case *ListRangeExpr:
		copy := *node
		copy.Start = CloneExpr(node.Start)
		copy.End = CloneExpr(node.End)
		return &copy
	case *NotImplementedExpr:
		copy := *node
		return &copy
	case *SectionAccessExpr:
		copy := *node
		copy.Section = CloneExpr(node.Section)
		copy.Member = cloneIdentifier(node.Member)
		return &copy
	case *RecordExpr:
		copy := *node
		copy.Fields = cloneSliceShape(node.Fields)
		for i, field := range node.Fields {
			if field == nil {
				continue
			}
			item := *field
			item.Name = cloneIdentifier(field.Name)
			item.Value = CloneExpr(field.Value)
			copy.Fields[i] = &item
		}
		return &copy
	case *ErrorExpr:
		copy := *node
		copy.Reason = CloneExpr(node.Reason)
		return &copy
	case *TryExpr:
		copy := *node
		copy.Expression = CloneExpr(node.Expression)
		copy.Otherwise = CloneExpr(node.Otherwise)
		copy.Catch = CloneFunctionExpr(node.Catch)
		return &copy
	default:
		panic(fmt.Sprintf("ast: CloneExpr: unsupported node type %T", expression))
	}
}

// CloneTypeExpr deep-copies every type-expression node currently represented by the AST.
// It panics for an unrecognized type node rather than returning a potentially
// mutable caller-owned pointer.
func CloneTypeExpr(expression TypeExpr) TypeExpr {
	if isNilNode(expression) {
		return expression
	}
	switch node := expression.(type) {
	case nil:
		return nil
	case *TypeVariable:
		copy := *node
		return &copy
	case *PrimitiveType:
		copy := *node
		return &copy
	case *TypeFromExpression:
		copy := *node
		copy.Expression = CloneExpr(node.Expression)
		return &copy
	case *NullableType:
		copy := *node
		copy.Inner = CloneTypeExpr(node.Inner)
		return &copy
	case *ListType:
		copy := *node
		copy.Item = CloneTypeExpr(node.Item)
		return &copy
	case *RecordType:
		copy := *node
		copy.Fields = cloneSliceShape(node.Fields)
		for i, field := range node.Fields {
			if field == nil {
				continue
			}
			item := *field
			item.Name = cloneIdentifier(field.Name)
			item.Type = CloneTypeExpr(field.Type)
			copy.Fields[i] = &item
		}
		return &copy
	case *FunctionType:
		copy := *node
		copy.Parameters = cloneSliceShape(node.Parameters)
		for i, parameter := range node.Parameters {
			if parameter == nil {
				continue
			}
			item := *parameter
			item.Name = cloneIdentifier(parameter.Name)
			item.Type = CloneTypeExpr(parameter.Type)
			copy.Parameters[i] = &item
		}
		copy.Return = CloneTypeExpr(node.Return)
		return &copy
	case *TableType:
		copy := *node
		if node.Row != nil {
			copy.Row = CloneTypeExpr(node.Row).(*RecordType)
		}
		return &copy
	default:
		panic(fmt.Sprintf("ast: CloneTypeExpr: unsupported node type %T", expression))
	}
}

 
// CloneProgram returns a detached copy of a complete source document,
// including expression and section declarations.
func CloneProgram(program *Program) *Program {
	if program == nil {
		return nil
	}
	clone := *program
	clone.Expression = CloneExpr(program.Expression)
	clone.Sections = cloneSliceShape(program.Sections)
	for i, section := range program.Sections {
		clone.Sections[i] = CloneSection(section)
	}
	return &clone
}

// CloneSection returns a detached copy of a section and all its members.
func CloneSection(section *Section) *Section {
	if section == nil {
		return nil
	}
	clone := *section
	clone.Attributes = cloneRecordExpr(section.Attributes)
	clone.Name = cloneIdentifier(section.Name)
	clone.Members = cloneSliceShape(section.Members)
	for i, member := range section.Members {
		clone.Members[i] = CloneSectionMember(member)
	}
	return &clone
}

// CloneSectionMember returns a detached copy of a section member.
func CloneSectionMember(member *SectionMember) *SectionMember {
	if member == nil {
		return nil
	}
	clone := *member
	clone.Attributes = cloneRecordExpr(member.Attributes)
	clone.Name = cloneIdentifier(member.Name)
	clone.Value = CloneExpr(member.Value)
	return &clone
}

func cloneRecordExpr(record *RecordExpr) *RecordExpr {
	if record == nil {
		return nil
	}
	return CloneExpr(record).(*RecordExpr)
}
