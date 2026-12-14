package pdc

import (
	"FlightStrips/internal/shared"
	"context"
)

// backgroundContext outlives the message or HTTP request that started the work.
// It ends with the service when the service has been started. The work is
// automatic, so it does not carry the initiating controller's authority.
func (s *Service) backgroundContext(ctx context.Context) context.Context {
	if running := s.runContext.Load(); running != nil {
		return *running
	}
	return shared.WithoutCommandAuthority(context.WithoutCancel(ctx))
}
