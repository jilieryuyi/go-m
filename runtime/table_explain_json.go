package runtime

import "encoding/json"

// TableExplainAnalyzeReport is a machine-readable execution diagnostic.
// Operator totals remain aggregated by operator kind; they are not attributed
// to individual plan nodes until per-node instrumentation is available.
type TableExplainAnalyzeReport struct {
	SchemaVersion int `json:"schemaVersion"`
	Plan  TablePlanNode              `json:"plan"`
	Stats TableExecutionStatsSnapshot `json:"stats"`
}

// ExplainAnalyzeJSON returns a detached JSON representation of the static
// plan and the statistics snapshot captured at the time of this call.
func (t *Table) ExplainAnalyzeJSON(stats *TableExecutionStats) ([]byte, error) {
	report := TableExplainAnalyzeReport{SchemaVersion: 1, Plan: t.Plan()}
	if stats != nil {
		report.Stats = stats.Snapshot()
	}
	return json.MarshalIndent(report, "", "  ")
}
