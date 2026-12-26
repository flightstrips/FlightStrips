package config

import (
	"FlightStrips/internal/vatsim"
	"errors"
	"slices"
	"strings"
)

type Position struct {
	Name      string `yaml:"name"`
	Frequency string `yaml:"frequency"`
	Section   string `yaml:"section"`
}

func GetPositionBasedOnFrequency(frequency string) (*Position, error) {
	normalizedFrequency := vatsim.NormalizeFrequency(frequency)
	if normalizedFrequency == "" {
		return nil, errors.New("unknown position")
	}

	for _, pos := range positions {
		if vatsim.NormalizeFrequency(pos.Frequency) == normalizedFrequency {
			return &pos, nil
		}
	}

	return nil, errors.New("unknown position")
}

// GetAirborneOwners returns the ordered list of airborne position names (priority = first).
func GetAirborneOwners() []string {
	return slices.Clone(airborneOwners)
}

func GetPositionByName(name string) (*Position, error) {
	for _, pos := range positions {
		if strings.EqualFold(pos.Name, name) {
			return &pos, nil
		}
	}

	// Older clients use F for Kastrup Final. Keep 120.205 unique in the catalog.
	if strings.EqualFold(name, "EKCH_F_APP") {
		return GetPositionByName("EKCH_P_APP")
	}

	return nil, errors.New("unknown position")
}

func CallsignHasOwnerPrefix(callsign string) bool {
	callsign = strings.ToUpper(strings.TrimSpace(callsign))
	if callsign == "" {
		return false
	}

	for _, prefix := range ownerCallsignPrefixes {
		if strings.HasPrefix(callsign, prefix) {
			return true
		}
	}

	return false
}

func identifierPrefix(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	if value == "" {
		return ""
	}

	prefix, _, _ := strings.Cut(value, "_")
	return prefix
}
