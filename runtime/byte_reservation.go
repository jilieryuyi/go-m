package runtime

import (
    "fmt"
)

// evaluationByteReservation tracks retained memory charged to one evaluation
// context. It can transfer ownership when an iterator is resumed by a new
// context, and releases its charge exactly once.
type evaluationByteReservation struct {
    context *EvaluationContext
    bytes int64
}

func (r *evaluationByteReservation) Reserve(ctx *EvaluationContext, additional int64) error {
    if ctx == nil { return ErrEvaluationByteLimit }
    if additional < 0 || r.bytes > int64(^uint64(0)>>1)-additional {
        return fmt.Errorf("evaluation byte reservation size overflow")
    }
    if r.context != ctx {
        if r.context != nil && r.bytes > 0 { r.context.releaseBytes(r.bytes) }
        r.context = nil
        if r.bytes > 0 {
            if err := ctx.consumeBytes(r.bytes); err != nil { return err }
        }
        r.context = ctx
    }
    if additional > 0 {
        if err := ctx.consumeBytes(additional); err != nil { return err }
        r.bytes += additional
    }
    return nil
}

func (r *evaluationByteReservation) Release() {
    if r.context != nil && r.bytes > 0 { r.context.releaseBytes(r.bytes) }
    r.context = nil
    r.bytes = 0
}
