package runtime

import "fmt"

// resolveLazyTableFieldLineage follows only schema-preserving Project and
// Rename nodes. Filter, Window, Distinct, and other operators are barriers:
// callers must retain those nodes so predicate and row-order semantics do not
// change when a projection is pushed down.
func resolveLazyTableFieldLineage(table *Table, fieldName string) (*Table, string, error) {
	current := table
	name := fieldName
	for current != nil {
		if current.projectionSource != nil {
			index := tableColumnIndex(current.columns, name)
			if index < 0 || index >= len(current.projectionNames) {
				return nil, "", fmt.Errorf("unknown projected column %q", name)
			}
			name = current.projectionNames[index]
			current = current.projectionSource
			continue
		}
		if current.renameSource != nil {
			if original, found := current.renameNames[name]; found {
				name = original
			}
			current = current.renameSource
			continue
		}
		break
	}
	if current == nil {
		return nil, "", fmt.Errorf("cannot resolve field %q through nil table", fieldName)
	}
	return current, name, nil
}

// SelectColumnsLazy projects columns in the requested order without
// materializing the source. Projection preserves the selected column metadata.
func (t *Table) SelectColumnsLazy(names []string) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("nil table") }
	if len(names) == 0 && len(t.columns) > 0 {
		return nil, fmt.Errorf("cannot select zero columns from a non-empty table")
	}
	// Build one schema index for the whole projection. Repeated linear
	// scans made wide, sparse projections O(schema × selected-columns).
	// A single index keeps validation and metadata lookup linear in the
	// input schema plus the requested output width.
	schemaIndexes := make(map[string]int, len(t.columns))
	for index, column := range t.columns {
		schemaIndexes[column.Name] = index
	}
	columns := make([]TableColumn, len(names))
	seen := make(map[string]struct{}, len(names))
	for i, name := range names {
		index, found := schemaIndexes[name]
		if !found { return nil, fmt.Errorf("unknown column %q", name) }
		if _, exists := seen[name]; exists { return nil, fmt.Errorf("duplicate selected column %q", name) }
		seen[name] = struct{}{}
		columns[i] = t.columns[index]
	}

	// Resolve each selected output field through the composable Project /
	// Rename lineage. Non-schema operators remain barriers.
	source := t
	sourceNames := make([]string, len(names))
	for i, name := range names {
		resolvedSource, physicalName, resolveErr := resolveLazyTableFieldLineage(t, name)
		if resolveErr != nil { return nil, resolveErr }
		if i == 0 { source = resolvedSource } else if source != resolvedSource {
			return nil, fmt.Errorf("projection fields resolve to different source tables")
		}
		sourceNames[i] = physicalName
	}
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		if source.filterSource != nil {
			inner, err := source.filterSource.Iterate()
			if err != nil { return nil, err }
			return &filterProjectTableIterator{
				inner: inner,
				predicates: append([]Value(nil), source.filterPredicates...),
				indexes: make([]int, len(source.filterPredicates)),
				names: append([]string(nil), sourceNames...),
				outputNames: append([]string(nil), names...),
			}, nil
		}
		inner, err := source.Iterate()
		if err != nil { return nil, err }
		return &transformTableIterator{inner: inner, label: "Table.SelectColumns", transform: func(row Value, ctx *EvaluationContext) (Value, error) {
			fields := make([]RecordField, 0, len(sourceNames))
			for i, name := range sourceNames {
				value, found, err := row.FieldWithContext(name, ctx)
				if err != nil { return Value{}, err }
				if !found { return Value{}, fmt.Errorf("projected row is missing column %q", name) }
				fields = append(fields, RecordField{Name:names[i], Value:value})
			}
			return RecordValue(fields...)
		}}, nil
	})
	if err != nil { return nil, err }
	result.projectionSource = source
	result.projectionNames = append([]string(nil), sourceNames...)
	sourceOperation := source.planNode().Operation
	result.columnLineage = make([]ColumnLineage, len(names))
	for i, name := range names {
		result.columnLineage[i] = ColumnLineage{OutputName: name, SourceName: sourceNames[i], SourceOperation: sourceOperation}
	}
	return result, nil
}

// RemoveColumnsLazy drops columns while preserving source row order.
func (t *Table) RemoveColumnsLazy(names []string)(*Table,error){
	if t==nil{return nil,fmt.Errorf("nil table")}
	remove:=make(map[string]struct{},len(names))
	for _,name:=range names {
		if name==""{return nil,fmt.Errorf("column name must not be empty")}
		if _,exists:=remove[name];exists{return nil,fmt.Errorf("duplicate column %q",name)}
		if tableColumnIndex(t.columns,name)<0{return nil,fmt.Errorf("unknown column %q",name)}
		remove[name]=struct{}{}
	}
	remaining:=make([]string,0,len(t.columns)-len(remove))
	for _,column:=range t.columns {if _,drop:=remove[column.Name];!drop{remaining=append(remaining,column.Name)}}
	if len(remaining)==0&&len(t.columns)>0{return nil,fmt.Errorf("cannot remove every column from a non-empty table")}
	return t.SelectColumnsLazy(remaining)
}

// RenameColumnsLazy renames schema fields as rows are consumed.
func (t *Table) RenameColumnsLazy(renames [][2]string)(*Table,error){
	if t==nil{return nil,fmt.Errorf("nil table")}
	columns:=t.Columns()
	renameMap:=make(map[string]string,len(renames))
	seenSources:=make(map[string]struct{},len(renames))
	targets:=make(map[string]struct{},len(columns))
	for _,column:=range columns{targets[column.Name]=struct{}{}}
	for _,pair:=range renames {
		oldName,newName:=pair[0],pair[1]
		if oldName==""||newName==""{return nil,fmt.Errorf("column names must not be empty")}
		if _,exists:=seenSources[oldName];exists{return nil,fmt.Errorf("duplicate rename source %q",oldName)}
		seenSources[oldName]=struct{}{}
		if _,exists:=targets[oldName];!exists{return nil,fmt.Errorf("unknown rename source %q",oldName)}
	}
	for _,pair:=range renames{delete(targets,pair[0]);renameMap[pair[0]]=pair[1]}
	for _,pair:=range renames {
		if _,exists:=targets[pair[1]];exists{return nil,fmt.Errorf("rename target %q already exists",pair[1])}
		targets[pair[1]]=struct{}{}
	}
	for i:=range columns{if replacement,ok:=renameMap[columns[i].Name];ok{columns[i].Name=replacement}}
	result, err := NewLazyTable(columns,func()(TableRowIterator,error){
		source,err:=t.Iterate();if err!=nil{return nil,err}
		return &transformTableIterator{inner:source,label:"Table.RenameColumns",transform:func(row Value,ctx *EvaluationContext)(Value,error){
			// Renaming changes only field labels. Preserve lazy field thunks
			// rather than forcing every field merely to rebuild the record.
			if row.lazyFields != nil {
				fields := make([]LazyRecordField, len(row.lazyFields))
				for i, field := range row.lazyFields {
					name := field.Name
					if replacement, ok := renameMap[name]; ok { name = replacement }
					fields[i] = LazyRecordField{Name: name, Thunk: field.Thunk}
				}
				return lazyRecordValue(fields), nil
			}
			fields,err:=row.FieldsWithContext(ctx);if err!=nil{return Value{},err}
			for i:=range fields{if replacement,ok:=renameMap[fields[i].Name];ok{fields[i].Name=replacement}}
			return RecordValue(fields...)
		}},nil
	})
	if err != nil { return nil, err }
	// Resolve and store each renamed output's physical field lineage. The
	// source node remains the nearest semantic barrier (for example Filter).
	renameSource := t
	result.renameNames = make(map[string]string, len(columns))
	for _, column := range t.columns {
		outputName := column.Name
		if renamed, ok := renameMap[column.Name]; ok { outputName = renamed }
		resolvedSource, physicalName, resolveErr := resolveLazyTableFieldLineage(t, column.Name)
		if resolveErr != nil { return nil, resolveErr }
		if renameSource == t { renameSource = resolvedSource } else if renameSource != resolvedSource {
			return nil, fmt.Errorf("rename fields resolve to different source tables")
		}
		result.renameNames[outputName] = physicalName
	}
	result.renameSource = renameSource
	sourceOperation := renameSource.planNode().Operation
	result.columnLineage = make([]ColumnLineage, len(columns))
	for i, column := range columns {
		result.columnLineage[i] = ColumnLineage{
			OutputName: column.Name,
			SourceName: result.renameNames[column.Name],
			SourceOperation: sourceOperation,
		}
	}
	return result, nil
}
