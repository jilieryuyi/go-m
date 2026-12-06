package runtime

import (
	"testing"
	"time"
)

func TestWALCheckpointChainV1LegacyCompatibility(t *testing.T){
	now:=time.Now().UTC()
	legacy,err:=NewResourceRecoveryTaskConsumerWALCheckpointChainLegacyV1("stream",12,[32]byte{1},9,now)
	if err!=nil{t.Fatal(err)}
	if legacy.DigestAlgorithm!=resourceRecoveryTaskConsumerWALCheckpointDigestLegacyV1||legacy.BaseSequence!=0||legacy.BaseAnchorHash!=([32]byte{}){t.Fatalf("legacy metadata changed: %+v",legacy)}
	if err:=ValidateResourceRecoveryTaskConsumerWALCheckpointChainForSnapshotV1(legacy,9);err!=nil{t.Fatal(err)}
	if err:=ValidateResourceRecoveryTaskConsumerWALCheckpointChainForSnapshotV1(legacy,8);err==nil{t.Fatal("future checkpoint revision accepted")}
}

func TestWALCheckpointChainV1AnchoredIdentity(t *testing.T){
	now:=time.Now().UTC()
	anchored,err:=NewResourceRecoveryTaskConsumerWALCheckpointAnchoredV1("stream",30,20,[32]byte{1},[32]byte{2},11,now)
	if err!=nil{t.Fatal(err)}
	if anchored.DigestAlgorithm!=resourceRecoveryTaskConsumerWALCheckpointDigestChainV1||anchored.BaseSequence!=20{t.Fatalf("anchored identity lost: %+v",anchored)}
	anchored.BaseAnchorHash=[32]byte{}
	if err:=ValidateResourceRecoveryTaskConsumerWALCheckpointChainV1(anchored);err==nil{t.Fatal("anchored checkpoint without anchor hash accepted")}
	anchored.BaseAnchorHash=[32]byte{1}
	anchored.BaseSequence=anchored.ThroughSequence
	if err:=ValidateResourceRecoveryTaskConsumerWALCheckpointChainV1(anchored);err==nil{t.Fatal("non-advancing checkpoint base accepted")}
}

func TestWALCheckpointChainV1RejectsUnknownAlgorithm(t *testing.T){
	checkpoint:=ResourceRecoveryTaskConsumerWALCheckpointChainV1{Version:1,StreamID:"stream",DigestAlgorithm:"unknown",ThroughSequence:2,ChainDigest:[32]byte{1},CoordinationRevision:1,CreatedAt:time.Now()}
	if err:=ValidateResourceRecoveryTaskConsumerWALCheckpointChainV1(checkpoint);err==nil{t.Fatal("unknown digest algorithm accepted")}
}
