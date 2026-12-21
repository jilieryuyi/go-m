package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
)

// TableLineageNodeReuseCandidate pairs nodes with identical semantic
// fingerprints across two snapshots. Concrete node IDs may differ.
type TableLineageNodeReuseCandidate struct {
	Fingerprint string `json:"fingerprint"`
	BeforeNodeID string `json:"beforeNodeId"`
	AfterNodeID string `json:"afterNodeId"`
}

// TableLineageGraphReuseIndex is a detached semantic index for one graph
// snapshot. Fingerprints include each node's metadata and its complete
// downstream dependency structure, but exclude concrete graph node IDs.
type TableLineageGraphReuseIndex struct {
	Fingerprints map[string][]string `json:"fingerprints"`
	NodeFingerprints map[string]string `json:"nodeFingerprints"`
}

// BuildTableLineageGraphReuseIndex validates a graph and builds stable
// downstream fingerprints. The fingerprint changes if any dependency below
// the node changes, and remains stable when only concrete graph IDs change.
func BuildTableLineageGraphReuseIndex(graph TableLineageGraph) (TableLineageGraphReuseIndex, error) {
	if err:=graph.Validate(); err!=nil { return TableLineageGraphReuseIndex{},fmt.Errorf("validate lineage graph: %w",err) }
	nodes:=make(map[string]ColumnLineageGraphNode,len(graph.Nodes))
	children:=make(map[string][]ColumnLineageGraphEdge,len(graph.Nodes))
	for _,node:=range graph.Nodes { nodes[node.ID]=node }
	for _,edge:=range graph.Edges { children[edge.From]=append(children[edge.From],edge) }
	memo:=make(map[string]string,len(nodes))
	active:=make(map[string]bool,len(nodes))
	var fingerprint func(string)(string,error)
	fingerprint=func(id string)(string,error) {
		if value,ok:=memo[id];ok { return value,nil }
		if active[id] { return "",fmt.Errorf("cycle detected while fingerprinting node %q",id) }
		node,ok:=nodes[id]; if !ok { return "",fmt.Errorf("missing node %q",id) }
		active[id]=true
		type edgeFingerprint struct {
			SourceInputIndex int
			SourcePath []string
			References []ColumnDependencyReference
			Target string
		}
		edges:=make([]edgeFingerprint,0,len(children[id]))
		for _,edge:=range children[id] {
			child,err:=fingerprint(edge.To); if err!=nil { return "",err }
			edges=append(edges,edgeFingerprint{edge.SourceInputIndex,append([]string(nil),edge.SourcePath...),append([]ColumnDependencyReference(nil),edge.References...),child})
		}
		sort.Slice(edges,func(i,j int)bool {
			a,_:=json.Marshal(edges[i]); b,_:=json.Marshal(edges[j]); return string(a)<string(b)
		})
		payload:=struct {
			PlanNodeID string
			Operation string
			Column string
			SourcePath []string
			Terminal bool
			Unresolved bool
			Edges []edgeFingerprint
		}{node.PlanNodeID,node.Operation,node.Column,append([]string(nil),node.SourcePath...),node.Terminal,node.Unresolved,edges}
		data,err:=json.Marshal(payload); if err!=nil { return "",fmt.Errorf("encode node %q fingerprint: %w",id,err) }
		sum:=sha256.Sum256(data)
		value:=hex.EncodeToString(sum[:])
		delete(active,id)
		memo[id]=value
		return value,nil
	}
	result:=TableLineageGraphReuseIndex{Fingerprints:make(map[string][]string),NodeFingerprints:make(map[string]string,len(nodes))}
	for _,node:=range graph.Nodes {
		value,err:=fingerprint(node.ID); if err!=nil { return TableLineageGraphReuseIndex{},fmt.Errorf("fingerprint node %q: %w",node.ID,err) }
		result.NodeFingerprints[node.ID]=value
		result.Fingerprints[value]=append(result.Fingerprints[value],node.ID)
	}
	return result,nil
}

// TableLineageGraphRevisionReuseCandidates matches semantically identical
// nodes in two snapshots. Matching is deterministic for duplicate fingerprints;
// it does not assert that cached values are valid for impure or externally
// stateful operators.
func TableLineageGraphRevisionReuseCandidates(before,after TableLineageGraph) ([]TableLineageNodeReuseCandidate,error) {
	left,err:=BuildTableLineageGraphReuseIndex(before); if err!=nil { return nil,fmt.Errorf("index before graph: %w",err) }
	right,err:=BuildTableLineageGraphReuseIndex(after); if err!=nil { return nil,fmt.Errorf("index after graph: %w",err) }
	keys:=make([]string,0)
	for key:=range left.Fingerprints { if len(right.Fingerprints[key])>0 { keys=append(keys,key) } }
	sort.Strings(keys)
	result:=make([]TableLineageNodeReuseCandidate,0)
	for _,key:=range keys {
		beforeIDs,afterIDs:=left.Fingerprints[key],right.Fingerprints[key]
		count:=len(beforeIDs); if len(afterIDs)<count { count=len(afterIDs) }
		for i:=0;i<count;i++ { result=append(result,TableLineageNodeReuseCandidate{key,beforeIDs[i],afterIDs[i]}) }
	}
	return result,nil
}
