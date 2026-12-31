package runtime

import (
 "os"
 "testing"
)

func TestWALSegmentReadWithLeaseV1ReleasesAfterVerifiedRead(t *testing.T) {
 dir:=t.TempDir()
 frame,err:=MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1,Payload:[]byte("payload")})
 if err!=nil{t.Fatal(err)}
 segment,err:=WriteSealedResourceRecoveryTaskConsumerWALSegmentV1(dir,"segment-1","segment-1.wal",frame)
 if err!=nil{t.Fatal(err)}
 got,err:=ReadVerifiedResourceRecoveryTaskConsumerWALSegmentWithLeaseV1(dir,segment)
 if err!=nil{t.Fatal(err)}
 if string(got)!=string(frame){t.Fatalf("read bytes differ: got %d bytes want %d",len(got),len(frame))}
 gate,err:=AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(dir)
 if err!=nil{t.Fatal(err)}
 count,err:=gate.ReaderCount()
 releaseErr:=gate.Release()
 if err!=nil{t.Fatal(err)}
 if releaseErr!=nil{t.Fatal(releaseErr)}
 if count!=0{t.Fatalf("reader lease leaked after completed read: %d",count)}
}

func TestWALSegmentReadWithLeaseV1FailsClosedDuringRetention(t *testing.T) {
 dir:=t.TempDir()
 frame,err:=MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1,Payload:[]byte("payload")})
 if err!=nil{t.Fatal(err)}
 segment,err:=WriteSealedResourceRecoveryTaskConsumerWALSegmentV1(dir,"segment-1","segment-1.wal",frame)
 if err!=nil{t.Fatal(err)}
 if err:=os.WriteFile(dir+"/"+resourceRecoveryTaskConsumerWALRetentionFenceNameV1,[]byte("held"),0600);err!=nil{t.Fatal(err)}
 if _,err:=ReadVerifiedResourceRecoveryTaskConsumerWALSegmentWithLeaseV1(dir,segment);err==nil{
  t.Fatal("read unexpectedly bypassed active retention fence")
 }
}
