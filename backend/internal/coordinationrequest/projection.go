package coordinationrequest

import (
	"FlightStrips/internal/aman"
	"fmt"
	"sort"
)

// Audience contains server-derived viewer identity. Controller is the
// controller callsign, while Role identifies an authorized FMP position.
type Audience struct {
	Controller ControllerID
	Role       string
	// FMPAuthority marks a forced FMP holder whose role is not an FMP role.
	FMPAuthority bool
}

func matchesRecipient(recipient, controller ControllerID, role string) bool {
	return recipient != "" && (recipient == controller || recipient == ControllerID(role))
}

// Project returns the request read model visible to one audience. Controllers
// receive only pending requests assigned to them. The originating FMP position
// retains every state so supersession and later decisions remain observable.
func Project(requests []Request, audience Audience) ([]Request, error) {
	authorizedFMP := audience.FMPAuthority || aman.IsFMPRole(audience.Role)

	projected := make([]Request, 0, len(requests))
	for _, request := range requests {
		if err := request.Validate(); err != nil {
			return nil, fmt.Errorf("project invalid coordination request: %w", err)
		}
		request.RecipientStatus = request.effectiveRecipientStatus()
		forOriginatingFMP := authorizedFMP && request.SubmittedRole == audience.Role
		forRecipient := request.State == StatePending && request.RecipientStatus != RecipientUnassigned &&
			matchesRecipient(request.RecipientController, audience.Controller, audience.Role)
		if forOriginatingFMP || forRecipient {
			projected = append(projected, request)
		}
	}
	sort.Slice(projected, func(i, j int) bool {
		if projected[i].CreatedAt.Equal(projected[j].CreatedAt) {
			return projected[i].ID < projected[j].ID
		}
		return projected[i].CreatedAt.Before(projected[j].CreatedAt)
	})
	return projected, nil
}
