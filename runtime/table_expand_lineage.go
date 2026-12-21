package runtime

// buildExpandColumnLineage emits lineage in output column order: every other
// column keeps its own entry, and the expanded outputs replace the source
// column in place. Appending the expanded entries at the end would misalign
// lineage with output columns because the source is not necessarily last.
func buildExpandColumnLineage(columns []TableColumn, sourceColumn string, outputNames, sourceFields []string, operation string) []ColumnLineage {
	lineage := make([]ColumnLineage, 0, len(columns)-1+len(outputNames))
	for _, column := range columns {
		if column.Name != sourceColumn {
			lineage = append(lineage, ColumnLineage{
				OutputName:column.Name,
				SourceName:column.Name,
				SourceOperation:operation,
			})
			continue
		}
		for i, outputName := range outputNames {
			// Each output owns a one-element path slice so callers can mutate
			// one lineage entry without aliasing the others or the input fields.
			var path []string
			if i < len(sourceFields) {
				path = []string{sourceFields[i]}
			}
			lineage = append(lineage, ColumnLineage{
				OutputName:outputName,
				SourceName:sourceColumn,
				SourceOperation:operation,
				SourcePath:path,
			})
		}
	}
	return lineage
}
