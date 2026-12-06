package runtime

// Process status is diagnostic only. It must never be used by itself to
// authorize unlinking a durable reader lease.
const (
 resourceRecoveryTaskConsumerWALProcessStatusUnknownV1 = "unknown"
 resourceRecoveryTaskConsumerWALProcessStatusRunningV1 = "running"
 resourceRecoveryTaskConsumerWALProcessStatusExitedV1 = "exited"
 resourceRecoveryTaskConsumerWALProcessStatusPIDReusedV1 = "pid-reused"
)

func classifyResourceRecoveryTaskConsumerWALProcessIdentityV1(pid int, startTicks uint64) string {
 if pid <= 0 || startTicks == 0 { return resourceRecoveryTaskConsumerWALProcessStatusUnknownV1 }
 observed, err := readResourceRecoveryTaskConsumerWALProcessIdentityV1(pid)
 return classifyObservedResourceRecoveryTaskConsumerWALProcessIdentityV1(pid, startTicks, observed, err)
}

func classifyObservedResourceRecoveryTaskConsumerWALProcessIdentityV1(pid int, startTicks uint64, observed resourceRecoveryTaskConsumerWALProcessIdentityV1, err error) string {
 if pid <= 0 || startTicks == 0 || err != nil || observed.PID != pid || observed.StartTicks == 0 {
  return resourceRecoveryTaskConsumerWALProcessStatusUnknownV1
 }
 if observed.StartTicks != startTicks { return resourceRecoveryTaskConsumerWALProcessStatusPIDReusedV1 }
 if observed.State == 'Z' || observed.State == 'X' { return resourceRecoveryTaskConsumerWALProcessStatusExitedV1 }
 return resourceRecoveryTaskConsumerWALProcessStatusRunningV1
}
