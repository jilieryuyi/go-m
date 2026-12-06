package runtime

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestVersionedWALCheckpointPersistsInFileAndMemoryStores(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	legacy := ResourceRecoveryTaskConsumerWALCheckpointV1{
		StreamID:"persisted-stream", ThroughSequence:5, WALPrefixHash:[32]byte{4},
		CoordinationRevision:1, CreatedAt:now,
	}
	versioned, err := NewResourceRecoveryTaskConsumerWALCheckpointChainLegacyV1(
		legacy.StreamID, legacy.ThroughSequence, legacy.WALPrefixHash, 1, now,
	)
	if err != nil { t.Fatal(err) }
	next := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision:1, Groups:map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases:map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners:[]ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects:[]ResourceRecoveryTaskConsumerFencedEffect{},
		WALCheckpoints:map[string]ResourceRecoveryTaskConsumerWALCheckpointV1{"persisted-stream":legacy},
		WALCheckpointChains:map[string]ResourceRecoveryTaskConsumerWALCheckpointChainV1{"persisted-stream":versioned},
	}
	file, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(filepath.Join(t.TempDir(),"coordination.json"))
	if err != nil { t.Fatal(err) }
	memory := NewMemoryResourceRecoveryTaskConsumerCoordinationStoreV2()
	for name, store := range map[string]ResourceRecoveryTaskConsumerCoordinationStoreV2{"file":file,"memory":memory} {
		t.Run(name,func(t *testing.T){
			if err:=store.CompareAndSwap(ctx,0,next);err!=nil{t.Fatal(err)}
			got,err:=store.Load(ctx);if err!=nil{t.Fatal(err)}
			chain,ok:=got.WALCheckpointChains["persisted-stream"]
			if !ok||chain.ChainDigest!=legacy.WALPrefixHash||chain.CoordinationRevision!=got.Revision{
				t.Fatalf("versioned checkpoint did not round-trip: %+v",chain)
			}
		})
	}
}
