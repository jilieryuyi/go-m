package runtime

import (
	"bytes"
	"errors"
	"os"
	"sync"
	"testing"
	"time"
)

func TestMemoryTransactionalSinkAppliesOnceAndReplays(t *testing.T){
	sink:=NewMemoryTableIncrementalTransactionalSink()
	first,err:=sink.Apply("logical-op",3,[]byte("output"));if err!=nil{t.Fatal(err)}
	if !first.Applied||first.Duplicate||first.FencingToken!=3{t.Fatalf("first receipt=%#v",first)}
	replay,err:=sink.Apply("logical-op",3,[]byte("output"));if err!=nil{t.Fatal(err)}
	if replay.Applied||!replay.Duplicate{t.Fatalf("replay receipt=%#v",replay)}
	higher,err:=sink.Apply("logical-op",4,[]byte("output"));if err!=nil{t.Fatal(err)}
	if higher.Applied||!higher.Duplicate||higher.FencingToken!=4{t.Fatalf("higher-token replay=%#v",higher)}
	if _,err:=sink.Apply("logical-op",2,[]byte("output"));!errors.Is(err,ErrTableIncrementalSinkFenced){t.Fatalf("stale token error=%v",err)}
	if _,err:=sink.Apply("logical-op",5,[]byte("different"));!errors.Is(err,ErrTableIncrementalSinkConflict){t.Fatalf("payload conflict error=%v",err)}
	receipt,payload,err:=sink.Load("logical-op")
	if err!=nil||receipt.FencingToken!=4||!bytes.Equal(payload,[]byte("output")){t.Fatalf("load receipt=%#v payload=%q err=%v",receipt,payload,err)}
}

func TestFileTransactionalSinkPersistsAcrossInstances(t *testing.T){
	dir:=t.TempDir()
	first,err:=NewFileTableIncrementalTransactionalSink(dir);if err!=nil{t.Fatal(err)}
	second,err:=NewFileTableIncrementalTransactionalSink(dir);if err!=nil{t.Fatal(err)}
	receipt,err:=first.Apply("durable-op",9,[]byte("persisted"));if err!=nil{t.Fatal(err)}
	if !receipt.Applied{t.Fatalf("first write receipt=%#v",receipt)}
	receipt,payload,err:=second.Load("durable-op")
	if err!=nil||receipt.FencingToken!=9||!bytes.Equal(payload,[]byte("persisted")){t.Fatalf("load receipt=%#v payload=%q err=%v",receipt,payload,err)}
	replay,err:=second.Apply("durable-op",10,[]byte("persisted"))
	if err!=nil||!replay.Duplicate||replay.FencingToken!=10{t.Fatalf("replay receipt=%#v err=%v",replay,err)}
	if _,err:=first.Apply("durable-op",8,[]byte("persisted"));!errors.Is(err,ErrTableIncrementalSinkFenced){t.Fatalf("stale write error=%v",err)}
}

func TestFileTransactionalSinkConcurrentApplyHasOnePhysicalWrite(t *testing.T){
	dir:=t.TempDir()
	sinks:=make([]*FileTableIncrementalTransactionalSink,4)
	for i:=range sinks{s,err:=NewFileTableIncrementalTransactionalSink(dir);if err!=nil{t.Fatal(err)};sinks[i]=s}
	var wg sync.WaitGroup
	errs:=make(chan error,32)
	for i:=0;i<32;i++{
		wg.Add(1)
		go func(i int){defer wg.Done();_,err:=sinks[i%len(sinks)].Apply("one-op",1,[]byte("same-payload"));errs<-err}(i)
	}
	wg.Wait();close(errs)
	for err:=range errs{if err!=nil{t.Fatalf("concurrent apply: %v",err)}}
	sink,err:=NewFileTableIncrementalTransactionalSink(dir);if err!=nil{t.Fatal(err)}
	receipt,payload,err:=sink.Load("one-op")
	if err!=nil||!bytes.Equal(payload,[]byte("same-payload"))||receipt.FencingToken!=1{t.Fatalf("receipt=%#v payload=%q err=%v",receipt,payload,err)}
}

func TestFileTransactionalSinkFailsClosedOnCorruption(t *testing.T){
	dir:=t.TempDir()
	sink,err:=NewFileTableIncrementalTransactionalSink(dir);if err!=nil{t.Fatal(err)}
	if _,err:=sink.Apply("broken",1,[]byte("payload"));err!=nil{t.Fatal(err)}
	path:=sink.recordPath("broken")
	if err:=os.WriteFile(path,[]byte("not-json"),0600);err!=nil{t.Fatal(err)}
	if _,err:=sink.Apply("broken",2,[]byte("payload"));err==nil{t.Fatal("corrupt sink record must fail closed")}
}

func TestTransactionalSinkRejectsInvalidAndOversizedWrites(t *testing.T){
	sink:=NewMemoryTableIncrementalTransactionalSink()
	if _,err:=sink.Apply("",1,[]byte("x"));err==nil{t.Fatal("empty key accepted")}
	if _,err:=sink.Apply("x",0,[]byte("x"));err==nil{t.Fatal("zero token accepted")}
	if _,err:=sink.Apply("x",1,make([]byte,16*1024*1024+1));err==nil{t.Fatal("oversized payload accepted")}
}


func TestCommittedTaskResultFlowsToTransactionalSinkIdempotently(t *testing.T){
	now:=time.Now().UTC()
	lease:=resultTestLease("worker",11,now)
	results:=NewMemoryTableIncrementalTaskResultStore()
	if _,_,err:=results.Begin(lease,"result-to-sink",now);err!=nil{t.Fatal(err)}
	if _,err:=results.Commit(lease,"result-to-sink",[]byte("materialized-output"),now.Add(time.Second));err!=nil{t.Fatal(err)}
	sink:=NewMemoryTableIncrementalTransactionalSink()
	first,err:=ApplyCommittedTableIncrementalTaskResultToSink(results,sink,"result-to-sink")
	if err!=nil||!first.Applied||first.FencingToken!=11{t.Fatalf("first receipt=%#v err=%v",first,err)}
	replay,err:=ApplyCommittedTableIncrementalTaskResultToSink(results,sink,"result-to-sink")
	if err!=nil||!replay.Duplicate{t.Fatalf("replay receipt=%#v err=%v",replay,err)}
}

func TestCommittedTaskResultBridgeRejectsUncommittedRecord(t *testing.T){
	now:=time.Now().UTC()
	lease:=resultTestLease("worker",12,now)
	results:=NewMemoryTableIncrementalTaskResultStore()
	if _,_,err:=results.Begin(lease,"not-ready",now);err!=nil{t.Fatal(err)}
	sink:=NewMemoryTableIncrementalTransactionalSink()
	if _,err:=ApplyCommittedTableIncrementalTaskResultToSink(results,sink,"not-ready");err==nil{t.Fatal("uncommitted result must not reach sink")}
}
