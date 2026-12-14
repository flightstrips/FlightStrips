package cdm

import "strings"

// deiceTypeToMinutes uses the airport's configured de-icing time, where 0 means
// de-icing adds nothing (EKYT de-ices on stand). The built-in times apply only
// when the airport has no CDM configuration.
func deiceTypeToMinutes(config *CdmAirportConfig, deiceType string) int {
	if config != nil {
		return config.DeiceMinutesForWtc(deiceType)
	}

	switch strings.ToUpper(strings.TrimSpace(deiceType)) {
	case "L":
		return 7
	case "M":
		return 10
	case "H":
		return 13
	case "J":
		return 18
	default:
		return 0
	}
}
