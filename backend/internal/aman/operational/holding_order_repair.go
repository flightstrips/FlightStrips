package operational

import (
	"slices"
	"strings"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/navdata"
	"FlightStrips/internal/aman/sequence"
)

type holdingLeaderWindow struct{ earliest, deadline time.Time }
type holdingLeaderTrial map[int]holdingLeaderWindow

// Try the occupied hold's leader at physical readiness before imposing its
// current release time on every cleared inbound. Only relax the automatic
// reservation for this allocation. All runway and manual rules still apply.
func holdingLeaderTrials(input sequence.Input, conflicts []holdingOrderConflict, now time.Time) map[string]holdingLeaderTrial {
	if input.Revision == 0 || len(conflicts) == 0 {
		return nil
	}
	trials := make(map[string]holdingLeaderTrial)
	for _, conflict := range conflicts {
		leader, follower := input.Flights[conflict.leader], input.Flights[conflict.follower]
		if leader.HoldingQueueID != follower.HoldingQueueID || leader.RunwayGroupID != follower.RunwayGroupID ||
			leader.ActiveHoldingSince == nil || follower.ActiveHoldingSince != nil || follower.CurrentSlot == nil ||
			!leader.HoldingPriorityExchange || !leader.UsePhysicalTimeForGaps || leader.PromotionNotBefore == nil ||
			leader.State == aman.StateGoAround || leader.ManualPosition != nil || leader.ReleaseRank != nil || leader.PreserveTMASlot || !leader.ProtectCurrentSlot {
			continue
		}
		earliest := now.Add(leader.HoldingTransit + time.Second)
		if leader.PromotionNotBefore.After(earliest) {
			earliest = *leader.PromotionNotBefore
		}
		if leader.SlotNotBefore != nil && leader.SlotNotBefore.After(earliest) {
			earliest = *leader.SlotNotBefore
		}
		deadline := conflict.releaseMinute.Add(leader.HoldingTransit)
		trial := trials[leader.HoldingQueueID]
		if trial == nil {
			trial = make(holdingLeaderTrial)
			trials[leader.HoldingQueueID] = trial
		}
		if previous, ok := trial[conflict.leader]; !ok || deadline.Before(previous.deadline) {
			trial[conflict.leader] = holdingLeaderWindow{earliest, deadline}
		}
	}
	return trials
}

func (trial holdingLeaderTrial) input(input sequence.Input) sequence.Input {
	input.Flights = slices.Clone(input.Flights)
	for i, window := range trial {
		f := &input.Flights[i]
		f.OperationalTETA, f.SlotNotBefore = window.earliest, &window.earliest
		f.ProtectCurrentSlot, f.RepairHoldingOrder = false, true
	}
	return input
}

func (leaders holdingLeaderTrial) valid(input sequence.Input, baseline, trial sequence.Result) bool {
	after := make(map[aman.Callsign]time.Time, len(trial.Entries))
	for _, entry := range trial.Entries {
		after[entry.Callsign] = entry.Time
	}
	before := make(map[aman.Callsign]time.Time, len(baseline.Entries))
	for _, entry := range baseline.Entries {
		before[entry.Callsign] = entry.Time
	}
	for i, f := range input.Flights {
		if window, ok := leaders[i]; ok {
			at := after[f.Callsign]
			if at.Before(window.earliest) || !at.Before(window.deadline) {
				return false
			}
			continue
		}
		if before[f.Callsign].Equal(after[f.Callsign]) {
			continue
		}
		if f.ManualOrder != nil || f.ManualPosition != nil || f.FreezeReason != aman.FreezeNone || f.PreserveTMASlot ||
			f.ProtectCurrentSlot || f.HoldingQueueTime != nil || !f.UsePhysicalTimeForGaps {
			return false
		}
	}
	return true
}

func holdingLevelSettling(f aman.AMANFlight, now time.Time) bool {
	return f.PendingHoldingLevel != nil && now.Before(f.PendingHoldingLevel.ChangedAt.Add(holdingLevelSettleDelay))
}

// An unranked pair can already have a feasible bottom-up schedule. Keep
// its distinct release minutes while the level edit settles and let the
// settled stack pass validate and assign ranks before changing those slots.
func pendingLowerHoldingLevel(input sequence.Input, older, later sequence.Flight, first, second aman.AMANFlight, now time.Time) bool {
	if !holdingLevelSettling(first, now) && !holdingLevelSettling(second, now) ||
		first.ManualPosition != nil || second.ManualPosition != nil || first.ManualOrder != nil || first.FreezeReason == aman.FreezeManual ||
		older.CurrentSlot == nil || later.CurrentSlot == nil ||
		older.HoldingStackID == "" || older.HoldingStackID != later.HoldingStackID ||
		older.HoldingStackRank != nil && later.HoldingStackRank != nil || older.ReleaseRank != nil || later.ReleaseRank != nil ||
		first.ApproachRelease != nil || second.ApproachRelease != nil ||
		older.HoldingAltitudeFeet == nil || later.HoldingAltitudeFeet == nil ||
		*later.HoldingAltitudeFeet <= 0 || *later.HoldingAltitudeFeet >= *older.HoldingAltitudeFeet ||
		aman.ActiveHoldingEpisode(first) == nil || aman.ActiveHoldingEpisode(second) == nil {
		return false
	}
	family := strings.ToUpper(strings.TrimSpace(older.SelectedSTARFamily))
	return family != "" && family == strings.ToUpper(strings.TrimSpace(later.SelectedSTARFamily)) &&
		slices.ContainsFunc(input.STARFamilyPolicies, func(p sequence.STARFamilyPolicy) bool {
			return p.STARFamily == family && p.HoldingSequencePolicy == navdata.HoldingSequenceLowestAltitudeFirst
		})
}
