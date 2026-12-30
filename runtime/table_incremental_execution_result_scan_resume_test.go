package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestResumeScanTableIncrementalTaskResultsContinuesAtSavedPage(t *testing.T) {
	now:=time.Unix(2000,0).UTC()
	store:=NewMemoryTableIncrementalTaskResultStore()
	for _,key:=range []string{"a","b","c","d","e"} {
		lease:=TableIncrementalTaskLease{RunID:"resume-run",PlanNodeID:"node-"+key,WorkerID:"worker",Token:1,ExpiresAt:now.Add(time.Hour)}
		if _,_,err:=store.Begin(lease,key,now);err!=nil{t.Fatal(err)}
		if _,err:=store.Commit(lease,key,[]byte(key),now);err!=nil{t.Fatal(err)}
	}
	stop:=errors.New("pause after first page")
	// Persist the first page boundary, then resume from the following page.
	page,err:=store.ListByRunPage("resume-run","",2)
	if err!=nil{t.Fatal(err)}
	if len(page.Records)!=2||page.NextCursor==""||page.SnapshotID==""{
		t.Fatalf("expected first-page continuation state: %#v",page)
	}
	// An interrupted visitor leaves the cursor at the last fully consumed
	// page boundary, so resuming replays that page at least once.
	visited:=0
	partial,err:=ResumeScanTableIncrementalTaskResults(context.Background(),store,"resume-run",2,page.SnapshotID,page.NextCursor,func(TableIncrementalTaskExecutionResult)error{
		visited++
		if visited==2{return stop}
		return nil
	})
	if !errors.Is(err,stop)||partial.RecordsVisited!=1||partial.NextCursor!=page.NextCursor{
		t.Fatalf("unexpected interrupted scan: %#v visited=%d err=%v",partial,visited,err)
	}
	rest,err:=ResumeScanTableIncrementalTaskResults(context.Background(),store,"resume-run",2,page.SnapshotID,page.NextCursor,func(TableIncrementalTaskExecutionResult)error{return nil})
	if err!=nil{t.Fatal(err)}
	if rest.RecordsVisited!=3||rest.SnapshotID!=page.SnapshotID||rest.NextCursor!=""{
		t.Fatalf("unexpected resumed scan: %#v",rest)
	}
}

func TestResumeScanTableIncrementalTaskResultsRejectsIncompleteResumeIdentity(t *testing.T) {
	store:=NewMemoryTableIncrementalTaskResultStore()
	_,err:=ResumeScanTableIncrementalTaskResults(context.Background(),store,"run",1,"snapshot","",func(TableIncrementalTaskExecutionResult)error{return nil})
	if err==nil{t.Fatal("expected incomplete resume identity rejection")}
	_,err=ResumeScanTableIncrementalTaskResults(context.Background(),store,"run",1,"","cursor",func(TableIncrementalTaskExecutionResult)error{return nil})
	if err==nil{t.Fatal("expected incomplete resume identity rejection")}
}
