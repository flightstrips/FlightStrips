package app

import (
	"fmt"
	"strings"
)

func (p *amanTransport) RemoveSession(session int32) {
	prefix := fmt.Sprintf("%d/", session)
	p.mu.Lock()
	for key := range p.lastGainLossAuthority {
		if strings.HasPrefix(key, prefix) {
			delete(p.lastGainLossAuthority, key)
		}
	}
	for key := range p.lastHoldingEAT {
		if strings.HasPrefix(key, prefix) {
			delete(p.lastHoldingEAT, key)
		}
	}
	p.mu.Unlock()
	if p.arrivalETA != nil {
		p.arrivalETA.forgetSession(session)
	}
}
