package runtime

func buildExpandColumnLineage(columns []TableColumn, sourceColumn string, outputNames, sourceFields []string, operation string) []ColumnLineage {
	lineage := make([]ColumnLineage, 0, len(columns)-1+len(outputNames))
	for _, column := range columns {
		if column.Name == sourceColumn {
			continue
		}
		lineage = append(lineage, ColumnLineage{
			OutputName:column.Name,
			SourceName:column.Name,
			SourceOperation:operation,
		})
	}
	if len(outputNames) == 0 {
		return lineage
	}
	paths := make([]string, len(outputNames))
	for i, outputName := range outputNames {
		lineage = append(lineage, ColumnLineage{
			OutputName:outputName,
			SourceName:sourceColumn,
			SourceOperation:operation,
			SourcePath:paths[i:i+1:i+1],
		})
		lineage[len(lineage)-1].SourcePath[0] = sourceFields[i]
	}
	return lineage
}
