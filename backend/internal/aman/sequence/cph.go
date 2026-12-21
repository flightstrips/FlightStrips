package sequence

import "FlightStrips/internal/aman"

func CPHSeparationRules() []SeparationRule {
	return SeparationRules(aman.DefaultWakeSpacing())
}

func SeparationRules(spacing aman.WakeSpacing) []SeparationRule {
	rules := make([]SeparationRule, 0, 16)
	for _, l := range aman.WakeCategories {
		for _, f := range aman.WakeCategories {
			rules = append(rules, SeparationRule{Leading: WakeCategory(l), Trailing: WakeCategory(f), Minimum: spacing.Minimum(string(l), string(f))})
		}
	}
	return rules
}

// Check the published slots even if allocation was blocked. Ordinary
// reconciliation tolerates retained approach pairs, but a settings change
// must not increase their wake deficit.
func ValidateWakeSpacingChange(input Input, previous aman.WakeSpacing) error {
	policies, groups, err := prepareInput(input)
	if err != nil {
		return err
	}
	for group, flights := range groups {
		slots := committedHoldingSlotEntries(flights)
		for i := 1; i < len(slots); i++ {
			a, b := slots[i-1], slots[i]
			leader, follower := a.flight.category, b.flight.category
			prior := previous.Minimum(string(leader), string(follower))
			required := policies[group].wakeGap(leader, follower)
			if required > max(prior, b.time.Sub(a.time)) {
				return &aman.DomainError{Class: aman.ErrorInvalidTransition, Message: "wake spacing conflicts with committed arrival slots for " + string(a.flight.Callsign) + " and " + string(b.flight.Callsign)}
			}
		}
	}
	return nil
}
