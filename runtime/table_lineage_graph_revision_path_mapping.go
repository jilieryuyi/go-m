package runtime

import (
	"encoding/json"
	"fmt"
)

// TableLineageRevisionPath is one root-to-terminal dependency route. NodeIDs
// preserve concrete snapshot identities; SemanticNodes and EdgeSelectors form
// the cross-revision matching key and therefore tolerate regenerated node IDs.
type TableLineageRevisionPath struct {
	OutputName string `json:"outputName"`
	NodeIDs []string `json:"nodeIds"`
	SemanticNodes []string `json:"semanticNodes"`
	SourceKey string `json:"sourceKey"`
	EdgeSelectors []string `json:"edgeSelectors,omitempty"`
}

// TableLineageRevisionPathMatch pairs semantically equivalent routes across
// snapshots. Before/After are nil when a route was added or removed.
type TableLineageRevisionPathMatch struct {
	OutputName string `json:"outputName"`
	Kind string `json:"kind"`
	Before *TableLineageRevisionPath `json:"before,omitempty"`
	After *TableLineageRevisionPath `json:"after,omitempty"`
}

// TableLineageGraphRevisionPathMapping maps dependency routes between the
// first and last snapshots for every output in the net impact set.
type TableLineageGraphRevisionPathMapping struct {
	Paths []TableLineageRevisionPathMatch `json:"paths"`
}

// TableLineageGraphRevisionPathMappings enumerates root-to-terminal routes in
// the endpoint snapshots and matches them by semantic node identity and edge
// selectors. Concrete node IDs are retained for diagnostics but are excluded
// from matching, allowing equivalent plans to survive regenerated IDs.
// Output and route order follows the first-seen output order and graph edge order.
func TableLineageGraphRevisionPathMappings(impact TableLineageGraphRevisionImpact) (TableLineageGraphRevisionPathMapping, error) {
	names := make([]string, 0, len(impact.FinalStateAffectedOutputs))
	for _, name := range impact.FinalStateAffectedOutputs {
		names = appendUniqueLineageName(names, name)
	}
	if len(names)==0 {
		for _, change := range impact.FinalStateDiff.OutputChanges {
			names = appendUniqueLineageName(names, change.OutputName)
		}
	}
	result:=TableLineageGraphRevisionPathMapping{Paths:make([]TableLineageRevisionPathMatch,0)}
	for _, name := range names {
		beforeRoot,beforeOK:=lineageRootForOutput(impact.Before,name)
		afterRoot,afterOK:=lineageRootForOutput(impact.After,name)
		if !beforeOK && !afterOK { continue }
		var before,after []TableLineageRevisionPath
		if beforeOK {
			var err error
			before,err=lineageRevisionPaths(impact.Before,name,beforeRoot.NodeID)
			if err!=nil { return TableLineageGraphRevisionPathMapping{},fmt.Errorf("enumerate before paths for output %q: %w",name,err) }
		}
		if afterOK {
			var err error
			after,err=lineageRevisionPaths(impact.After,name,afterRoot.NodeID)
			if err!=nil { return TableLineageGraphRevisionPathMapping{},fmt.Errorf("enumerate after paths for output %q: %w",name,err) }
		}
		// A newly added or fully removed output has no opposite-side route to
		// match. Preserve every concrete route as an added/removed path so the
		// incremental impact layer can schedule or retire its node identities.
		if !beforeOK || !afterOK {
			kind:="added"
			paths:=after
			if !afterOK { kind="removed"; paths=before }
			for i:=range paths {
				path:=paths[i]
				match:=TableLineageRevisionPathMatch{OutputName:name,Kind:kind}
				if kind=="added" { match.After=&path } else { match.Before=&path }
				result.Paths=append(result.Paths,match)
			}
			continue
		}
		beforeByKey:=make(map[string][]TableLineageRevisionPath,len(before))
		afterByKey:=make(map[string][]TableLineageRevisionPath,len(after))
		for _,p:=range before { key:=lineageRevisionPathKey(p); beforeByKey[key]=append(beforeByKey[key],p) }
		for _,p:=range after { key:=lineageRevisionPathKey(p); afterByKey[key]=append(afterByKey[key],p) }
		keys:=make([]string,0,len(beforeByKey)+len(afterByKey))
		seen:=make(map[string]struct{})
		for _,p:=range before { key:=lineageRevisionPathKey(p); if _,ok:=seen[key];!ok { seen[key]=struct{}{};keys=append(keys,key) } }
		for _,p:=range after { key:=lineageRevisionPathKey(p); if _,ok:=seen[key];!ok { seen[key]=struct{}{};keys=append(keys,key) } }
		for _,key:=range keys {
			left,right:=beforeByKey[key],afterByKey[key]
			count:=len(left); if len(right)>count { count=len(right) }
			for i:=0;i<count;i++ {
				match:=TableLineageRevisionPathMatch{OutputName:name,Kind:"matched"}
				if i<len(left) { p:=left[i]; match.Before=&p }
				if i<len(right) { p:=right[i]; match.After=&p }
				switch { case match.Before==nil: match.Kind="added"; case match.After==nil: match.Kind="removed" }
				result.Paths=append(result.Paths,match)
			}
		}
	}
	return result,nil
}

func lineageRevisionPathKey(path TableLineageRevisionPath) string {
	key:=struct { Nodes []string; Edges []string; Source string }{path.SemanticNodes,path.EdgeSelectors,path.SourceKey}
	data,_:=json.Marshal(key)
	return string(data)
}

const maxLineageRevisionPathsPerOutput = 100000

func lineageRevisionPaths(graph TableLineageGraph, outputName, rootID string) ([]TableLineageRevisionPath,error) {
	if err:=graph.Validate();err!=nil { return nil,err }
	nodeByID:=make(map[string]ColumnLineageGraphNode,len(graph.Nodes))
	forward:=make(map[string][]ColumnLineageGraphEdge,len(graph.Nodes))
	for _,node:=range graph.Nodes { nodeByID[node.ID]=node }
	for _,edge:=range graph.Edges { forward[edge.From]=append(forward[edge.From],edge) }
	root,ok:=nodeByID[rootID]; if !ok { return nil,fmt.Errorf("unknown root node %q",rootID) }
	type frame struct { id string; nodes []string; semantic []string; selectors []string; active map[string]bool }
	stack:=[]frame{{id:rootID,nodes:[]string{rootID},semantic:[]string{lineageRevisionNodeKey(root)},active:map[string]bool{rootID:true}}}
	result:=make([]TableLineageRevisionPath,0)
	for len(stack)>0 {
		current:=stack[len(stack)-1]; stack=stack[:len(stack)-1]
		outgoing:=forward[current.id]
		if len(outgoing)==0 {
			node:=nodeByID[current.id]
			if !node.Terminal { continue }
			path:=TableLineageRevisionPath{OutputName:outputName,NodeIDs:append([]string(nil),current.nodes...),SemanticNodes:append([]string(nil),current.semantic...),SourceKey:lineageRevisionNodeKey(node),EdgeSelectors:append([]string(nil),current.selectors...)}
			result=append(result,path); if len(result)>maxLineageRevisionPathsPerOutput { return nil,fmt.Errorf("path count exceeds safety limit %d",maxLineageRevisionPathsPerOutput) }; continue
		}
		for i:=len(outgoing)-1;i>=0;i-- {
			edge:=outgoing[i]
			if current.active[edge.To] { return nil,fmt.Errorf("cycle detected at edge %q -> %q",edge.From,edge.To) }
			node,exists:=nodeByID[edge.To]; if !exists { return nil,fmt.Errorf("edge references missing node %q",edge.To) }
			next:=frame{id:edge.To,nodes:append(append([]string(nil),current.nodes...),edge.To),semantic:append(append([]string(nil),current.semantic...),lineageRevisionNodeKey(node)),selectors:append(append([]string(nil),current.selectors...),lineageRevisionEdgeKey(edge)),active:make(map[string]bool,len(current.active)+1)}
			for id:=range current.active { next.active[id]=true }; next.active[edge.To]=true
			stack=append(stack,next)
		}
	}
	return result,nil
}

func lineageRevisionNodeKey(node ColumnLineageGraphNode) string {
	data,_:=json.Marshal([]string{node.PlanNodeID,node.Operation,node.Column})
	return string(data)
}

func lineageRevisionEdgeKey(edge ColumnLineageGraphEdge) string {
	data,_:=json.Marshal(struct { Input int; Path []string; References []ColumnDependencyReference }{edge.SourceInputIndex,edge.SourcePath,edge.References})
	return string(data)
}
