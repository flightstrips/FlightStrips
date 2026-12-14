package shared

import (
	"FlightStrips/internal/database"
	"regexp"
	"strconv"
	"strings"
)

var runwayDesignator = regexp.MustCompile(`^(0?[1-9]|[12][0-9]|3[0-6])([LRC]?)$`)

// Use the 01-18 end of the runway in either direction. Left and right swap
// when viewed from the opposite end, while a centre runway stays centre.
func physicalRunwayKey(designator *string) string {
	if designator == nil {
		return ""
	}
	value := strings.ToUpper(strings.TrimSpace(*designator))
	match := runwayDesignator.FindStringSubmatch(value)
	if match == nil {
		return value
	}
	number, _ := strconv.Atoi(match[1])
	side := match[2]
	if number > 18 {
		number -= 18
		switch side {
		case "L":
			side = "R"
		case "R":
			side = "L"
		}
	}
	if number < 10 {
		return "0" + strconv.Itoa(number) + side
	}
	return strconv.Itoa(number) + side
}

func RunwayClearanceTargetBay(bay string) string {
	switch bay {
	case BAY_TAXI_LWR:
		return BAY_DEPART
	case BAY_FINAL:
		return BAY_RWY_ARR
	default:
		return bay
	}
}

type RunwayAction int

const (
	GrantRunwayClearance RunwayAction = iota
	EnterArrivalRunway
	ConfirmArrival
	ConfirmDeparture
)

func (action RunwayAction) IsArrivalEntry(bay string) bool {
	return action == EnterArrivalRunway || (action == GrantRunwayClearance && bay == BAY_FINAL)
}

func IsRunwayBay(bay string) bool {
	return bay == BAY_RWY_ARR || bay == BAY_DEPART
}

// Apply updates a locked strip snapshot. False means that the action is
// stale or blocked and the caller must leave the persisted strip untouched.
func (action RunwayAction) Apply(strip *database.Strip, traffic []database.ListRunwayTrafficRow, hasTactical bool) bool {
	onEntry := action.IsArrivalEntry(strip.Bay)
	switch action {
	case ConfirmDeparture:
		if strip.Bay != BAY_DEPART {
			return false
		}
	case EnterArrivalRunway, ConfirmArrival:
		if strip.Bay != BAY_RWY_ARR {
			return false
		}
	case GrantRunwayClearance:
		// A repeated grant is not the controller's explicit acknowledgement.
		if strip.Bay == BAY_RWY_ARR && strip.RunwayCleared {
			return true
		}
		strip.Bay = RunwayClearanceTargetBay(strip.Bay)
	default:
		return false
	}

	confirmed := !(onEntry && hasTactical) && CanConfirmRunway(strip.Bay, strip.Runway, traffic, onEntry)
	if (action == ConfirmArrival || action == ConfirmDeparture) && !confirmed {
		return false
	}
	strip.RunwayConfirmed = confirmed
	if action != ConfirmDeparture {
		strip.RunwayCleared = true
	}
	return true
}

// CanConfirmRunway checks both runway bays regardless of clearance order.
// On arrival entry, even an unconfirmed arrival requires acknowledgement.
func CanConfirmRunway(bay string, runway *string, traffic []database.ListRunwayTrafficRow, onArrivalEntry bool) bool {
	key := physicalRunwayKey(runway)
	for _, other := range traffic {
		switch other.Bay {
		case BAY_RWY_ARR:
			if !onArrivalEntry && !(other.RunwayCleared && other.RunwayConfirmed) {
				continue
			}
		case BAY_DEPART:
			if !other.RunwayConfirmed {
				continue
			}
		default:
			continue
		}
		otherKey := physicalRunwayKey(other.Runway)
		// Unknown assignments cannot establish separation for an arrival.
		// Two unassigned departures also match through their empty keys.
		involvesArrival := bay == BAY_RWY_ARR || other.Bay == BAY_RWY_ARR
		if key == otherKey || (involvesArrival && (key == "" || otherKey == "")) {
			return false
		}
	}
	return true
}
