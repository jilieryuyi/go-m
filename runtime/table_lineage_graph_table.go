package runtime

import (
 "fmt"
 "sort"
 "strings"
)

type TableLineageRoot struct { OutputName string `json:"outputName"`; NodeID string `json:"nodeId"` }
type TableLineageGraph struct { Roots []TableLineageRoot `json:"roots"`; Nodes []ColumnLineageGraphNode `json:"nodes"`; Edges []ColumnLineageGraphEdge `json:"edges"` }
type TableColumnDependency struct { OutputName string `json:"outputName"`; SourceColumns []string `json:"sourceColumns,omitempty"`; Unresolved bool `json:"unresolved,omitempty"` }

// TraceTableLineageGraph merges per-output graphs into a shared, de-duplicated table graph.
func (t *Table) TraceTableLineageGraph() (TableLineageGraph,error) {
 if t==nil { return TableLineageGraph{},fmt.Errorf("cannot trace lineage on a nil table") }
 result:=TableLineageGraph{}; nodeIndexes:=map[string]int{}; edgeIndexes:=map[string]bool{}
 for _,column:=range t.columns {
  graph,err:=t.TraceColumnLineageGraph(column.Name); if err!=nil{return TableLineageGraph{},fmt.Errorf("trace column %q: %w",column.Name,err)}
  if len(graph.Nodes)==0{return TableLineageGraph{},fmt.Errorf("trace column %q produced an empty graph",column.Name)}
  result.Roots=append(result.Roots,TableLineageRoot{OutputName:column.Name,NodeID:graph.Nodes[0].ID})
  for _,node:=range graph.Nodes {
   if index,ok:=nodeIndexes[node.ID];ok { existing:=&result.Nodes[index]; existing.Terminal=existing.Terminal||node.Terminal; existing.Unresolved=existing.Unresolved||node.Unresolved; if len(existing.SourcePath)==0&&len(node.SourcePath)>0{existing.SourcePath=append([]string(nil),node.SourcePath...)}; continue }
   nodeIndexes[node.ID]=len(result.Nodes); node.SourcePath=append([]string(nil),node.SourcePath...); result.Nodes=append(result.Nodes,node)
  }
  for _,edge:=range graph.Edges { key:=edge.From+"\x00"+edge.To; if edgeIndexes[key]{continue}; edgeIndexes[key]=true; result.Edges=append(result.Edges,edge) }
 }
 return result,nil
}

func (g TableLineageGraph) Validate() error {
 nodes:=make(map[string]bool,len(g.Nodes)); for _,node:=range g.Nodes{nodes[node.ID]=true}
 roots:=make(map[string]bool,len(g.Roots)); for _,root:=range g.Roots { if root.OutputName==""||root.NodeID==""{return fmt.Errorf("table lineage graph contains an empty root")}; if roots[root.OutputName]{return fmt.Errorf("table lineage graph contains duplicate output %q",root.OutputName)}; if !nodes[root.NodeID]{return fmt.Errorf("table lineage root %q references unknown node %q",root.OutputName,root.NodeID)}; roots[root.OutputName]=true }
 return (ColumnLineageGraph{Nodes:g.Nodes,Edges:g.Edges}).Validate()
}

// DependencyMatrix returns output-to-terminal-source dependencies in schema order.
func (g TableLineageGraph) DependencyMatrix() []TableColumnDependency {
 byID:=make(map[string]ColumnLineageGraphNode,len(g.Nodes)); adj:=make(map[string][]string,len(g.Nodes)); for _,n:=range g.Nodes{byID[n.ID]=n}; for _,e:=range g.Edges{adj[e.From]=append(adj[e.From],e.To)}
 result:=make([]TableColumnDependency,0,len(g.Roots)); for _,root:=range g.Roots { row:=TableColumnDependency{OutputName:root.OutputName}; sources:=map[string]bool{}; visited:=map[string]bool{}; queue:=[]string{root.NodeID}; for len(queue)>0{id:=queue[0];queue=queue[1:];if visited[id]{continue};visited[id]=true;n,ok:=byID[id];if !ok{continue};if n.Unresolved{row.Unresolved=true};if n.Terminal{sources[n.Column]=true};queue=append(queue,adj[id]...)};for name:=range sources{row.SourceColumns=append(row.SourceColumns,name)};sort.Strings(row.SourceColumns);result=append(result,row) }
 return result
}

// ExplainWithLineage appends a field dependency summary to the ordinary plan explanation.
func (t *Table) ExplainWithLineage() (string,error) {
 if t==nil{return "",fmt.Errorf("cannot explain lineage for a nil table")}; graph,err:=t.TraceTableLineageGraph();if err!=nil{return "",err}; var b strings.Builder;b.WriteString(t.Explain());b.WriteString("\nField lineage:");for _,row:=range graph.DependencyMatrix(){b.WriteString("\n  ");b.WriteString(row.OutputName);b.WriteString(" <- ");if len(row.SourceColumns)==0{b.WriteString("(no resolved source)")}else{b.WriteString(strings.Join(row.SourceColumns,", "))};if row.Unresolved{b.WriteString(" [unresolved dependencies]")}};return b.String(),nil
}
