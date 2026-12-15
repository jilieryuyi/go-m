package semantic

// StandardLibraryRegistry returns a versioned, conservative set of generic
// signatures for higher-order List and row-preserving Table builtins modeled
// by the semantic layer. It is intentionally not a
// complete declaration of the Power Query M standard library.
func StandardLibraryRegistry() (*BuiltinRegistry, error) {
	variable := func(name string) Type { return Type{Kind: TypeVariable, Name: name} }
	list := func(item Type) Type { return Type{Kind: TypeList, Item: typePointer(item)} }
	table := func(row Type) Type { return Type{Kind: TypeTable, Row: typePointer(row)} }
	fn := func(parameters []FunctionTypeParameter, result Type) Type {
		return Type{Kind: TypeFunction, Parameters: parameters, Return: typePointer(result)}
	}
	param := func(name string, typ Type) FunctionTypeParameter {
		return FunctionTypeParameter{Name: name, Type: typ}
	}
	optionalParam := func(name string, typ Type) FunctionTypeParameter {
		return FunctionTypeParameter{Name: name, Type: typ, Optional: true}
	}

	t, u, s := variable("T"), variable("U"), variable("S")
	descriptors := []BuiltinDescriptor{
		{
			Name: "List.Transform", Category: "List",
			Description: "Maps each list element through a transformation function.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("list", list(t)),
				param("transform", fn([]FunctionTypeParameter{param("value", t)}, u)),
			}, list(u))),
		},
		{
			Name: "List.TransformMany", Category: "List",
			Description: "Projects each list element to a collection and combines each projected element.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("list", list(t)),
				param("collectionTransform", fn([]FunctionTypeParameter{param("value", t)}, list(u))),
				param("resultTransform", fn([]FunctionTypeParameter{param("outer", t), param("inner", u)}, s)),
			}, list(s))),
		},
		{
			Name: "List.Count", Category: "List",
			Description: "Returns the number of elements in a list.",
			Signature:   typePointer(fn([]FunctionTypeParameter{param("list", list(t))}, primitive("number"))),
		},
		{
			Name: "List.IsEmpty", Category: "List",
			Description: "Returns whether a list contains no elements.",
			Signature:   typePointer(fn([]FunctionTypeParameter{param("list", list(t))}, primitive("logical"))),
		},
		{
			Name: "List.NonNullCount", Category: "List",
			Description: "Returns the number of non-null elements in a list.",
			Signature:   typePointer(fn([]FunctionTypeParameter{param("list", list(t))}, primitive("number"))),
		},
		{
			Name: "List.Reverse", Category: "List",
			Description: "Returns the elements of a list in reverse order.",
			Signature:   typePointer(fn([]FunctionTypeParameter{param("list", list(t))}, list(t))),
		},
		{
			Name: "List.Buffer", Category: "List",
			Description: "Buffers a list so it is evaluated once when consumed.",
			Signature:   typePointer(fn([]FunctionTypeParameter{param("list", list(t))}, list(t))),
		},
		{
			Name: "List.Distinct", Category: "List",
			Description: "Returns a list with duplicate values removed.",
			Signature:   typePointer(fn([]FunctionTypeParameter{param("list", list(t))}, list(t))),
		},
		{
			Name: "List.Combine", Category: "List",
			Description: "Concatenates a list of lists into one list.",
			Signature:   typePointer(fn([]FunctionTypeParameter{param("lists", list(list(t)))}, list(t))),
		},
		{
			Name: "List.Zip", Category: "List",
			Description: "Combines corresponding elements from multiple lists into rows.",
			Signature:   typePointer(fn([]FunctionTypeParameter{param("lists", list(list(t)))}, list(list(t)))),
		},
		{
			Name: "List.FirstN", Category: "List",
			Description: "Returns the first elements of a list.",
			Signature:   typePointer(fn([]FunctionTypeParameter{param("list", list(t)), optionalParam("countOrCondition", AnyType())}, list(t))),
		},
		{
			Name: "List.LastN", Category: "List",
			Description: "Returns the last elements of a list.",
			Signature:   typePointer(fn([]FunctionTypeParameter{param("list", list(t)), optionalParam("countOrCondition", AnyType())}, list(t))),
		},
		{
			Name: "List.Skip", Category: "List",
			Description: "Skips the requested number of elements from the start of a list.",
			Signature:   typePointer(fn([]FunctionTypeParameter{param("list", list(t)), optionalParam("countOrCondition", AnyType())}, list(t))),
		},
		{
			Name: "List.RemoveItems", Category: "List",
			Description: "Removes values from a list using a second list of values.",
			Signature:   typePointer(fn([]FunctionTypeParameter{param("list", list(t)), param("values", list(t))}, list(t))),
		},
		{
			Name: "List.Select", Category: "List",
			Description: "Filters list elements using a logical predicate.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("list", list(t)),
				param("selection", fn([]FunctionTypeParameter{param("value", t)}, primitive("logical"))),
			}, list(t))),
		},
		{
			Name: "List.Accumulate", Category: "List",
			Description: "Folds a list from a seed value using an accumulator function.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("list", list(t)),
				param("seed", s),
				param("accumulator", fn([]FunctionTypeParameter{param("state", s), param("current", t)}, s)),
			}, s)),
		},
		{
			Name: "Table.View", Category: "Table",
			Description: "Creates a table view whose row access may be supplied by handlers.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("table", table(t)), param("handlers", AnyType()),
			}, table(t))),
		},
		{
			Name: "Table.StopFolding", Category: "Table",
			Description: "Marks a table boundary beyond which query folding must not be performed.",
			Signature:   typePointer(fn([]FunctionTypeParameter{param("table", table(t))}, table(t))),
		},
		{
			Name: "Table.SelectRows", Category: "Table",
			Description: "Filters table rows while preserving the input row type.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("table", table(t)),
				param("condition", fn([]FunctionTypeParameter{param("row", t)}, primitive("logical"))),
			}, table(t))),
		},
		{
			Name: "Table.TransformRows", Category: "Table",
			Description: "Transforms each table row into a list element.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("table", table(t)),
				param("transform", fn([]FunctionTypeParameter{param("row", t)}, u)),
			}, list(u))),
		},
		{
			Name: "Table.ToRecords", Category: "Table",
			Description: "Converts a table into a list of records with the same row type.",
			Signature:   typePointer(fn([]FunctionTypeParameter{param("table", table(t))}, list(t))),
		},
		{
			Name: "Table.FromRecords", Category: "Table",
			Description: "Constructs a table from records sharing a common row type.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("records", list(t)), optionalParam("columns", AnyType()), optionalParam("missingField", AnyType()),
			}, table(t))),
		},
		{
			Name: "Table.TransformColumns", Category: "Table",
			Description: "Transforms selected column values and updates their inferred result types.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("table", table(t)), param("transformOperations", list(AnyType())),
				optionalParam("defaultTransformation", AnyType()), optionalParam("missingField", AnyType()),
			}, table(t))),
		},
		{
			Name: "Table.SelectColumns", Category: "Table",
			Description: "Selects a set of columns while preserving their row field types.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("table", table(t)), param("columns", list(primitive("text"))),
				optionalParam("missingField", AnyType()),
			}, table(t))),
		},
		{
			Name: "Table.RemoveColumns", Category: "Table",
			Description: "Removes a set of columns while preserving the remaining row field types.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("table", table(t)), param("columns", list(primitive("text"))),
				optionalParam("missingField", AnyType()),
			}, table(t))),
		},
		{
			Name: "Table.RenameColumns", Category: "Table",
			Description: "Renames columns while preserving row field types and order.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("table", table(t)), param("renames", list(list(primitive("text")))),
				optionalParam("missingField", AnyType()),
			}, table(t))),
		},
		{
			Name: "Table.AddColumn", Category: "Table",
			Description: "Adds a column whose type is inferred from the column generator.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("table", table(t)), param("newColumnName", primitive("text")),
				param("columnGenerator", fn([]FunctionTypeParameter{param("row", t)}, u)),
				optionalParam("columnType", primitive("type")),
			}, table(t))),
		},
		{
			Name: "Table.TransformColumnTypes", Category: "Table",
			Description: "Changes the declared types of selected table columns using an optional culture.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("table", table(t)), param("transformOperations", list(AnyType())),
				optionalParam("culture", NullableType(primitive("text"))), optionalParam("missingField", AnyType()),
			}, table(t))),
		},
		{
			Name: "Table.ReorderColumns", Category: "Table",
			Description: "Moves selected columns to the requested order.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("table", table(t)), param("columnOrder", list(primitive("text"))),
				optionalParam("missingField", AnyType()),
			}, table(t))),
		},
		{
			Name: "Table.AddIndexColumn", Category: "Table",
			Description: "Adds a numeric index column using an optional initial value and increment.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("table", table(t)), param("newColumnName", primitive("text")),
				optionalParam("initialValue", primitive("number")), optionalParam("increment", primitive("number")), optionalParam("columnType", primitive("type")),
			}, table(t))),
		},
		{
			Name: "Table.ExpandRecordColumn", Category: "Table",
			Description: "Expands selected fields from a record-valued table column.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("table", table(t)), param("column", primitive("text")),
				param("fieldNames", list(primitive("text"))), optionalParam("newColumnNames", list(primitive("text"))),
			}, table(t))),
		},
		{
			Name: "Table.ExpandListColumn", Category: "Table",
			Description: "Expands list values in a table column.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("table", table(t)), param("column", primitive("text")),
			}, table(t))),
		},
		{
			Name: "Table.Group", Category: "Table",
			Description: "Groups table rows by key columns and appends aggregation outputs.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("table", table(t)), param("key", AnyType()), param("aggregatedColumns", list(AnyType())),
				optionalParam("groupKind", AnyType()), optionalParam("comparer", AnyType()),
			}, table(t))),
		},
		{
			Name: "Table.Combine", Category: "Table",
			Description: "Combines rows from a list of tables using a union row schema.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("tables", list(table(t))), optionalParam("columns", AnyType()),
			}, table(t))),
		},
		{
			Name: "Table.NestedJoin", Category: "Table",
			Description: "Joins two tables and appends a nested table column.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("table1", table(t)), param("key1", AnyType()),
				param("table2", table(u)), param("key2", AnyType()),
				param("newColumnName", primitive("text")), optionalParam("joinKind", AnyType()),
				optionalParam("keyEqualityComparers", AnyType()),
			}, table(t))),
		},
		{
			Name: "Table.Join", Category: "Table",
			Description: "Joins two tables into a combined row schema.",
			Signature: typePointer(fn([]FunctionTypeParameter{
				param("table1", table(t)), param("key1", AnyType()),
				param("table2", table(u)), param("key2", AnyType()),
				optionalParam("joinKind", AnyType()),
			}, table(t))),
		},
	}
	return NewBuiltinRegistry("go-m-standard-library-generic-v16", descriptors)
}
