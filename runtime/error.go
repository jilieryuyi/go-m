package runtime

import "fmt"

// MError transports an explicit M error through the Go evaluator error path.
// Record is the structured M error record (typically Reason/Message/Detail).
// It remains separate from ordinary host errors until a try expression
// converts either form into an M error record.
type MError struct {
	Record Value
}

func (e *MError) Error() string {
	if e == nil {
		return "M error"
	}
	return fmt.Sprintf("M error: %s", e.Record.String())
}
