package runtime

import "github.com/jilieryuyi/go-m/semantic"

// mergeSemanticTypes remains as an internal compatibility wrapper while
// runtime call sites migrate to the semantic package's public merge API.
func mergeSemanticTypes(left, right semantic.Type) semantic.Type {
	return semantic.MergeTypes(left, right)
}

// aggregationResultColumn keeps the legacy TypeName and structural Type
// metadata synchronized for all Group execution strategies.
func aggregationResultColumn(name, typeName string, typeInfo *semantic.Type) TableColumn {
	var copied *semantic.Type
	if typeInfo != nil {
		value := cloneType(*typeInfo)
		copied = &value
		if typeName == "" { typeName = value.String() }
	}
	if typeName == "" { typeName = "any" }
	return TableColumn{Name:name, TypeName:typeName, Type:copied}
}
