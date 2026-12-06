package runtime

import (
 "errors"
 "os"
 "path/filepath"
 "testing"
)

func TestWALReaderLeaseV1LifecycleAndRetentionGate(t *testing.T) {
 dir:=t.TempDir()
 first,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir);if err!=nil{t.Fatal(err)}
 second,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir);if err!=nil{t.Fatal(err)}
 gate,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir);if err!=nil{t.Fatal(err)}
 count,err:=gate.ReaderCount();if err!=nil{t.Fatal(err)};if count!=2{t.Fatalf("reader count=%d, want 2",count)}
 if err:=gate.Release();err!=nil{t.Fatal(err)}
 if err:=first.Release();err!=nil{t.Fatal(err)}
 gate,err=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir);if err!=nil{t.Fatal(err)}
 count,err=gate.ReaderCount();if err!=nil{t.Fatal(err)};if count!=1{t.Fatalf("reader count=%d, want 1",count)}
 if err:=gate.Release();err!=nil{t.Fatal(err)}
 if err:=second.Release();err!=nil{t.Fatal(err)}
 gate,err=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir);if err!=nil{t.Fatal(err)}
 count,err=gate.ReaderCount();if err!=nil{t.Fatal(err)};if count!=0{t.Fatalf("reader count=%d, want 0",count)}
 if err:=gate.Release();err!=nil{t.Fatal(err)}
}

func TestWALReaderLeaseV1RejectsRetentionInProgress(t *testing.T) {
 dir:=t.TempDir()
 if err:=os.WriteFile(filepath.Join(dir,resourceRecoveryTaskConsumerWALRetentionFenceNameV1),[]byte("retention"),0600);err!=nil{t.Fatal(err)}
 if _,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir);!errors.Is(err,ErrResourceRecoveryTaskConsumerWALRetentionInProgressV1){
  t.Fatalf("lease acquisition during retention returned %v",err)
 }
}

func TestWALReaderLeaseV1ReleaseDoesNotRemoveReplacement(t *testing.T) {
 dir:=t.TempDir()
 lease,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(dir);if err!=nil{t.Fatal(err)}
 if err:=os.Remove(lease.path);err!=nil{t.Fatal(err)}
 if err:=os.WriteFile(lease.path,[]byte("replacement"),0600);err!=nil{t.Fatal(err)}
 if err:=lease.Release();!errors.Is(err,ErrResourceRecoveryTaskConsumerWALReaderLeaseLostV1){
  t.Fatalf("replacement ownership loss returned %v",err)
 }
 data,err:=os.ReadFile(lease.path);if err!=nil{t.Fatal(err)}
 if string(data)!="replacement"{t.Fatalf("replacement lease was changed: %q",data)}
}

func TestWALReaderGateV1IsExclusive(t *testing.T) {
 dir:=t.TempDir()
 gate,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir);if err!=nil{t.Fatal(err)}
 if _,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir);!errors.Is(err,os.ErrExist){
  t.Fatalf("second reader gate acquisition returned %v",err)
 }
 if err:=gate.Release();err!=nil{t.Fatal(err)}
 if _,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir);err!=nil{t.Fatalf("gate could not be reacquired: %v",err)}
}
