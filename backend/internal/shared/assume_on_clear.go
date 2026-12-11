package shared

import "context"

type assumeOnClearContextKey struct{}

// WithAssumeOnClear marks a clearance as kept by the clearing position: the strip
// is owned by that position instead of the clearance handover target.
func WithAssumeOnClear(ctx context.Context, assume bool) context.Context {
	if !assume {
		return ctx
	}
	return context.WithValue(ctx, assumeOnClearContextKey{}, true)
}

// AssumesOnClear reports whether the clearing position keeps the strip it clears.
func AssumesOnClear(ctx context.Context) bool {
	assume, _ := ctx.Value(assumeOnClearContextKey{}).(bool)
	return assume
}
