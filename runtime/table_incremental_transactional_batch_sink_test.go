package runtime

import (
	"errors"
	"os"
	"sync"
	"testing"
	"time"
)

func batchWrites()[]TableIncrementalSinkWrite{return []TableIncrementalSinkWrite{
	{IdempotencyKey:"row-2",Payload:[]byte("two")},
	{IdempotencyKey:"row-1",Payload:[]byte("one")},
}}

func TestMemoryTransactionalBatchSinkAtomicReplayAndFencing(t *testing.T){
	sink:=NewMemoryTableIncrementalTransactionalBatchSink()
	first,err:=sink.ApplyBatch("batch-1",4,batchWrites())
	if err!=nil||!first.Applied||first.Items!=2{t.Fatalf("first=%#v err=%v",first,err)}
	replay,err:=sink.ApplyBatch("batch-1",4,[]TableIncrementalSinkWrite{{IdempotencyKey:"row-1",Payload:[]byte("one")},{IdempotencyKey:"row-2",Payload:[]byte("two")}})
	if err!=nil||!replay.Duplicate{t.Fatalf("replay=%#v err=%v",replay,err)}
	higher,err:=sink.ApplyBatch("batch-1",5,batchWrites())
	if err!=nil||!higher.Duplicate||higher.FencingToken!=5{t.Fatalf("higher=%#v err=%v",higher,err)}
	if _,err:=sink.ApplyBatch("batch-1",3,batchWrites());!errors.Is(err,ErrTableIncrementalBatchFenced){t.Fatalf("stale token=%v",err)}
	if _,err:=sink.ApplyBatch("batch-1",6,[]TableIncrementalSinkWrite{{IdempotencyKey:"row-1",Payload:[]byte("changed")}});!errors.Is(err,ErrTableIncrementalBatchConflict){t.Fatalf("payload conflict=%v",err)}
	receipt,writes,err:=sink.LoadBatch("batch-1")
	if err!=nil||receipt.FencingToken!=5||len(writes)!=2||writes[0].IdempotencyKey!="row-1"{t.Fatalf("receipt=%#v writes=%#v err=%v",receipt,writes,err)}
}

func TestFileTransactionalBatchSinkPersistsAcrossInstances(t *testing.T){
	dir:=t.TempDir()
	a,err:=NewFileTableIncrementalTransactionalBatchSink(dir);if err!=nil{t.Fatal(err)}
	b,err:=NewFileTableIncrementalTransactionalBatchSink(dir);if err!=nil{t.Fatal(err)}
	if _,err:=a.ApplyBatch("durable-batch",8,batchWrites());err!=nil{t.Fatal(err)}
	receipt,writes,err:=b.LoadBatch("durable-batch")
	if err!=nil||receipt.Items!=2||len(writes)!=2{t.Fatalf("receipt=%#v writes=%#v err=%v",receipt,writes,err)}
}

func TestFileTransactionalBatchSinkConcurrentApply(t *testing.T){
	dir:=t.TempDir();sinks:=make([]*FileTableIncrementalTransactionalBatchSink,3)
	for i:=range sinks{s,err:=NewFileTableIncrementalTransactionalBatchSink(dir);if err!=nil{t.Fatal(err)};sinks[i]=s}
	var wg sync.WaitGroup;errs:=make(chan error,30)
	for i:=0;i<30;i++{wg.Add(1);go func(i int){defer wg.Done();_,err:=sinks[i%len(sinks)].ApplyBatch("same-batch",1,batchWrites());errs<-err}(i)}
	wg.Wait();close(errs);for err:=range errs{if err!=nil{t.Fatal(err)}}
}

func TestFileTransactionalBatchSinkCorruptionAndBounds(t *testing.T){
	dir:=t.TempDir();sink,err:=NewFileTableIncrementalTransactionalBatchSink(dir);if err!=nil{t.Fatal(err)}
	if _,err:=sink.ApplyBatch("corrupt",1,batchWrites());err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(sink.recordPath("corrupt"),[]byte("broken"),0600);err!=nil{t.Fatal(err)}
	if _,err:=sink.ApplyBatch("corrupt",2,batchWrites());err==nil{t.Fatal("corrupt record accepted")}
	if _,err:=sink.ApplyBatch("empty",1,nil);err==nil{t.Fatal("empty batch accepted")}
	if _,err:=sink.ApplyBatch("duplicate",1,[]TableIncrementalSinkWrite{{IdempotencyKey:"x"},{IdempotencyKey:"x"}});err==nil{t.Fatal("duplicate item key accepted")}
	if _,err:=sink.ApplyBatch("too-large",1,[]TableIncrementalSinkWrite{{IdempotencyKey:"x",Payload:make([]byte,16*1024*1024+1)}});err==nil{t.Fatal("oversized batch accepted")}
	if _,err:=sink.ApplyBatch("long-key",1,[]TableIncrementalSinkWrite{{IdempotencyKey:string(make([]byte,4097))}});err==nil{t.Fatal("oversized item key accepted")}
}


func TestCommittedTaskResultsApplyAsAtomicBatch(t *testing.T){
	now:=time.Now().UTC()
	lease:=resultTestLease("worker",21,now)
	results:=NewMemoryTableIncrementalTaskResultStore()
	for _,key:=range []string{"result-a","result-b"}{
		if _,_,err:=results.Begin(lease,key,now);err!=nil{t.Fatal(err)}
		if _,err:=results.Commit(lease,key,[]byte(key+"-payload"),now.Add(time.Second));err!=nil{t.Fatal(err)}
	}
	sink:=NewMemoryTableIncrementalTransactionalBatchSink()
	first,err:=ApplyCommittedTableIncrementalTaskResultsAsBatch(results,sink,"publish-batch",21,[]string{"result-a","result-b"})
	if err!=nil||!first.Applied||first.Items!=2{t.Fatalf("first=%#v err=%v",first,err)}
	replay,err:=ApplyCommittedTableIncrementalTaskResultsAsBatch(results,sink,"publish-batch",21,[]string{"result-b","result-a"})
	if err!=nil||!replay.Duplicate{t.Fatalf("replay=%#v err=%v",replay,err)}
	if _,err:=ApplyCommittedTableIncrementalTaskResultsAsBatch(results,sink,"stale-batch",20,[]string{"result-a"});!errors.Is(err,ErrTableIncrementalBatchFenced){t.Fatalf("stale token=%v",err)}
}

func TestCommittedTaskResultsBatchRejectsPartialOrMixedAttempt(t *testing.T){
	now:=time.Now().UTC();lease:=resultTestLease("worker",22,now)
	results:=NewMemoryTableIncrementalTaskResultStore()
	if _,_,err:=results.Begin(lease,"committed",now);err!=nil{t.Fatal(err)}
	if _,err:=results.Commit(lease,"committed",[]byte("ok"),now.Add(time.Second));err!=nil{t.Fatal(err)}
	if _,_,err:=results.Begin(lease,"unfinished",now);err!=nil{t.Fatal(err)}
	sink:=NewMemoryTableIncrementalTransactionalBatchSink()
	if _,err:=ApplyCommittedTableIncrementalTaskResultsAsBatch(results,sink,"partial",22,[]string{"committed","unfinished"});err==nil{t.Fatal("partial batch accepted")}
	if _,err:=ApplyCommittedTableIncrementalTaskResultsAsBatch(results,sink,"mixed",23,[]string{"committed"});!errors.Is(err,ErrTableIncrementalBatchFenced){t.Fatalf("mixed token error=%v",err)}
}
