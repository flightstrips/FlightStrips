package shared

// ActionRejection marks an expected policy or validation rejection. Transports
// still return the reason to the client, but should not report a server failure.
type ActionRejection struct {
	Reason string
}

func (e *ActionRejection) Error() string { return e.Reason }

// StripChangedReason answers an edit made from an outdated view of a strip.
const StripChangedReason = "the strip changed while you were editing it; check it and try again"

func RejectAction(reason string) error { return &ActionRejection{Reason: reason} }
