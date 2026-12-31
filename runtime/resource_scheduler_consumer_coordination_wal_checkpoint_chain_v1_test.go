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


func TestWALCheckpointChainV1BuildAndVerifyAnchoredSuffix(t *testing.T) {
	now := time.Now().UTC()
	anchor := ResourceRecoveryTaskConsumerWALRetentionAnchorV1{
		Version: resourceRecoveryTaskConsumerWALRetentionAnchorVersionV1,
		StreamID: "stream", ThroughSequence: 10, WALPrefixHash: [32]byte{1},
		CheckpointRevision: 4, SnapshotRevision: 5, ManifestGeneration: 7,
		CreatedAt: now,
	}
	anchor.AnchorHash = canonicalWALRetentionAnchorHashV1(anchor)
	var data []byte
	frames := []ResourceRecoveryTaskConsumerWALFrameV1{
		{Sequence: 11, Payload: []byte("eleven")},
		{Sequence: 12, Payload: []byte("twelve")},
		{Sequence: 13, Payload: []byte("thirteen")},
	}
	for _, frame := range frames {
		encoded, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(frame)
		if err != nil { t.Fatal(err) }
		data = append(data, encoded...)
	}
	through, count, digest, err := BuildResourceRecoveryTaskConsumerWALCheckpointChainDigestV1(
		anchor.ThroughSequence, anchor.AnchorHash, data,
	)
	if err != nil { t.Fatal(err) }
	if through != 13 || count != 3 { t.Fatalf("through/count = %d/%d, want 13/3", through, count) }
	checkpoint, err := NewResourceRecoveryTaskConsumerWALCheckpointAnchoredV1(
		"stream", through, anchor.ThroughSequence, anchor.AnchorHash, digest, 8, now.Add(time.Second),
	)
	if err != nil { t.Fatal(err) }
	verified, err := VerifyResourceRecoveryTaskConsumerWALCheckpointChainV1(checkpoint, anchor, data)
	if err != nil { t.Fatal(err) }
	if verified != 3 { t.Fatalf("verified %d frames, want 3", verified) }

	tampered := append([]byte(nil), data...)
	tampered[len(tampered)-1] ^= 0x01
	if _, err := VerifyResourceRecoveryTaskConsumerWALCheckpointChainV1(checkpoint, anchor, tampered); err == nil {
		t.Fatal("tampered suffix accepted")
	}
}

func TestWALCheckpointChainV1RejectsGapAndWrongAnchor(t *testing.T) {
	now := time.Now().UTC()
	anchor := ResourceRecoveryTaskConsumerWALRetentionAnchorV1{
		Version: resourceRecoveryTaskConsumerWALRetentionAnchorVersionV1,
		StreamID: "stream", ThroughSequence: 20, WALPrefixHash: [32]byte{1},
		CheckpointRevision: 2, SnapshotRevision: 2, ManifestGeneration: 3,
		CreatedAt: now,
	}
	anchor.AnchorHash = canonicalWALRetentionAnchorHashV1(anchor)
	first, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 22, Payload: []byte("gap")})
	if err != nil { t.Fatal(err) }
	if _, _, _, err := BuildResourceRecoveryTaskConsumerWALCheckpointChainDigestV1(anchor.ThroughSequence, anchor.AnchorHash, first); err == nil {
		t.Fatal("suffix with first-frame sequence gap accepted")
	}
	data, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 21, Payload: []byte("next")})
	if err != nil { t.Fatal(err) }
	through, _, digest, err := BuildResourceRecoveryTaskConsumerWALCheckpointChainDigestV1(anchor.ThroughSequence, anchor.AnchorHash, data)
	if err != nil { t.Fatal(err) }
	checkpoint, err := NewResourceRecoveryTaskConsumerWALCheckpointAnchoredV1("stream", through, 20, anchor.AnchorHash, digest, 3, now.Add(time.Second))
	if err != nil { t.Fatal(err) }
	wrongAnchor := anchor
	wrongAnchor.WALPrefixHash = [32]byte{0xfe}
	wrongAnchor.AnchorHash = canonicalWALRetentionAnchorHashV1(wrongAnchor)
	if _, err := VerifyResourceRecoveryTaskConsumerWALCheckpointChainV1(checkpoint, wrongAnchor, data); err == nil {
		t.Fatal("checkpoint accepted a different anchor base")
	}
}
