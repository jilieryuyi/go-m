package runtime

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
)

const resourceRecoveryTaskConsumerWALChainDomainV1 = "go-m/wal-retention-chain/v1\x00"

// ResourceRecoveryTaskConsumerWALChainStateV1 is a composable digest state.
// Unlike SHA-256(data), this construction can resume from a trusted digest
// without retaining the bytes that produced the earlier state.
type ResourceRecoveryTaskConsumerWALChainStateV1 struct {
	StreamID string
	ThroughSequence uint64
	Digest [32]byte
}

// New...State creates a stream-specific genesis state. It is not a checkpoint
// and grants no retention authority.
func NewResourceRecoveryTaskConsumerWALChainStateV1(streamID string) (ResourceRecoveryTaskConsumerWALChainStateV1, error) {
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(streamID, false); err != nil {
		return ResourceRecoveryTaskConsumerWALChainStateV1{}, fmt.Errorf("invalid WAL chain stream ID: %w", err)
	}
	var canonical bytes.Buffer
	canonical.WriteString(resourceRecoveryTaskConsumerWALChainDomainV1)
	_ = binary.Write(&canonical, binary.BigEndian, uint64(len(streamID)))
	canonical.WriteString(streamID)
	return ResourceRecoveryTaskConsumerWALChainStateV1{StreamID:streamID,Digest:sha256.Sum256(canonical.Bytes())},nil
}

// Advance...State hashes one canonical encoded WAL frame onto the prior
// digest. Sequence continuity is enforced, so omitted/reordered frames cannot
// silently produce a valid continuation.
func AdvanceResourceRecoveryTaskConsumerWALChainStateV1(
	state ResourceRecoveryTaskConsumerWALChainStateV1,
	frame ResourceRecoveryTaskConsumerWALFrameV1,
) (ResourceRecoveryTaskConsumerWALChainStateV1,error) {
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(state.StreamID, false); err != nil {
		return state, fmt.Errorf("invalid WAL chain state stream ID: %w", err)
	}
	if state.Digest == ([32]byte{}) { return state,fmt.Errorf("invalid WAL chain state digest") }
	if state.ThroughSequence == ^uint64(0) || frame.Sequence != state.ThroughSequence+1 {
		return state,fmt.Errorf("WAL chain sequence discontinuity: expected %d, got %d",state.ThroughSequence+1,frame.Sequence)
	}
	encoded,err:=MarshalResourceRecoveryTaskConsumerWALFrameV1(frame)
	if err!=nil{return state,err}
	var canonical bytes.Buffer
	canonical.WriteString(resourceRecoveryTaskConsumerWALChainDomainV1)
	canonical.Write(state.Digest[:])
	_ = binary.Write(&canonical,binary.BigEndian,frame.Sequence)
	_ = binary.Write(&canonical,binary.BigEndian,uint64(len(encoded)))
	canonical.Write(encoded)
	state.ThroughSequence=frame.Sequence
	state.Digest=sha256.Sum256(canonical.Bytes())
	return state,nil
}

// Extend...State validates and appends an entire suffix. The suffix may be
// supplied in batches: extending A then B yields the same state as A||B.
func ExtendResourceRecoveryTaskConsumerWALChainStateV1(
	state ResourceRecoveryTaskConsumerWALChainStateV1,
	data []byte,
) (ResourceRecoveryTaskConsumerWALChainStateV1,error) {
	frames,consumed,err:=DecodeResourceRecoveryTaskConsumerWALFramesV1(data)
	if err!=nil{return state,fmt.Errorf("decode WAL chain suffix: %w",err)}
	if consumed!=len(data){return state,fmt.Errorf("WAL chain suffix consumed %d of %d bytes",consumed,len(data))}
	for _,frame:=range frames{
		state,err=AdvanceResourceRecoveryTaskConsumerWALChainStateV1(state,frame)
		if err!=nil{return state,err}
	}
	return state,nil
}
