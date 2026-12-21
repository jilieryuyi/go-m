package runtime

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestWALChainStateV1IsComposableAcrossBatches(t *testing.T) {
	genesis,err:=NewResourceRecoveryTaskConsumerWALChainStateV1("stream-a")
	if err!=nil{t.Fatal(err)}
	frames:=[]ResourceRecoveryTaskConsumerWALFrameV1{
		{Sequence:1,Payload:[]byte("one")},
		{Sequence:2,Payload:[]byte("two")},
		{Sequence:3,Payload:[]byte("three")},
	}
	var all,first,second []byte
	for i,frame:=range frames{
		encoded,err:=MarshalResourceRecoveryTaskConsumerWALFrameV1(frame)
		if err!=nil{t.Fatal(err)}
		all=append(all,encoded...)
		if i<2{first=append(first,encoded...)}else{second=append(second,encoded...)}
	}
	whole,err:=ExtendResourceRecoveryTaskConsumerWALChainStateV1(genesis,all)
	if err!=nil{t.Fatal(err)}
	batched,err:=ExtendResourceRecoveryTaskConsumerWALChainStateV1(genesis,first)
	if err!=nil{t.Fatal(err)}
	batched,err=ExtendResourceRecoveryTaskConsumerWALChainStateV1(batched,second)
	if err!=nil{t.Fatal(err)}
	if whole!=batched{t.Fatalf("batch extension differs: whole=%+v batched=%+v",whole,batched)}
	if whole.ThroughSequence!=3{t.Fatalf("through sequence=%d",whole.ThroughSequence)}
}



func TestWALChainStateV1RejectsNonCanonicalStreamIDs(t *testing.T) {
	for _, streamID := range []string{
		" leading", "trailing ", "control\x00byte", string([]byte{0xff}),
		strings.Repeat("x", resourceRecoveryTaskConsumerWALStreamIDMaxBytesV1+1),
	} {
		t.Run(fmt.Sprintf("%q", streamID), func(t *testing.T) {
			if _, err := NewResourceRecoveryTaskConsumerWALChainStateV1(streamID); err == nil {
				t.Fatalf("non-canonical stream ID %q accepted", streamID)
			}
		})
	}
}

func TestWALChainStateV1RejectsMalformedStateStreamID(t *testing.T) {
	state := ResourceRecoveryTaskConsumerWALChainStateV1{
		StreamID: " invalid", Digest: [32]byte{1},
	}
	if _, err := AdvanceResourceRecoveryTaskConsumerWALChainStateV1(
		state, ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 1, Payload: []byte("frame")},
	); err == nil {
		t.Fatal("chain extension accepted a non-canonical state stream ID")
	}
}

func TestWALChainStateV1RejectsGapAndTampering(t *testing.T) {
	genesis,err:=NewResourceRecoveryTaskConsumerWALChainStateV1("stream-a")
	if err!=nil{t.Fatal(err)}
	if _,err:=AdvanceResourceRecoveryTaskConsumerWALChainStateV1(genesis,ResourceRecoveryTaskConsumerWALFrameV1{Sequence:2,Payload:[]byte("gap")});err==nil{
		t.Fatal("sequence gap accepted")
	}
	encoded,err:=MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{Sequence:1,Payload:[]byte("payload")})
	if err!=nil{t.Fatal(err)}
	tampered:=bytes.Clone(encoded)
	tampered[len(tampered)-1]^=0xff
	if _,err:=ExtendResourceRecoveryTaskConsumerWALChainStateV1(genesis,tampered);err==nil{
		t.Fatal("tampered frame accepted")
	}
}
