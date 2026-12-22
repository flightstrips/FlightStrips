package operational

import (
	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/prediction"
	"FlightStrips/internal/aman/release"
	"fmt"
	"sort"
	"strings"
	"time"
)

func (s *Service) prepareApproachCommitments(state *aman.AirportState, at time.Time) {
	for i := range state.Flights {
		prediction.ReleaseTMAFreezeForHolding(&state.Flights[i])
		if !at.IsZero() {
			state.Flights[i] = s.captureLegacyApproachRelease(state.Flights[i], state.Airport, at)
		}
	}
}

// Preserve the last published imminent/overdue EAT before a prediction or
// command refresh can replace it. Manual protection does not remove capacity.
func (s *Service) captureLegacyApproachRelease(f aman.AMANFlight, airport string, at time.Time) aman.AMANFlight {
	policy := s.deps.Terminal.ApproachRelease
	if policy == nil || !policy.Enabled || f.Expedited || f.Slot == nil ||
		!f.OnHoldingList(airport) || f.Prediction == nil ||
		f.Prediction.HoldingPlan == nil || f.SelectedHolding == nil || f.SelectedFeederFix == nil ||
		f.STARFamilyIdentity() == "" {
		return f
	}
	p := f.Prediction.HoldingPlan
	prior := f.ApproachRelease
	if e := aman.ActiveHoldingEpisode(f); prior == nil && e != nil && e.PendingApproachAdmission {
		return f
	}
	if prior != nil && (prior.FeederTransit != nil || prior.HoldingID != *f.SelectedHolding ||
		prior.FeederFix != *f.SelectedFeederFix || !prior.ReleaseAt.Equal(p.ApproachReleaseTime)) {
		return f
	}
	var feederTransit *time.Duration
	if eat := aman.HoldingEAT(f); eat != nil {
		transit := eat.Sub(p.ApproachReleaseTime)
		feederTransit = &transit
	}
	if prior != nil {
		// Backfill an older reservation from its matching published plan.
		if feederTransit != nil {
			r := *prior
			r.FeederTransit = feederTransit
			f.ApproachRelease = &r
		}
		return f
	}
	if p.ApproachReleaseTime.After(at.Add(time.Duration(policy.LookaheadSeconds) * time.Second)) {
		return f
	}
	digest := f.Prediction.GeometryDigest
	if basis := activeHoldingReleaseBasis(f); basis != nil {
		digest = basis.RouteDigest
	}
	if digest == "" {
		return f
	}
	f.ApproachRelease = &aman.ApproachReleaseReservation{
		Episode:   fmt.Sprintf("%s/%s", *f.SelectedHolding, p.HoldingEntryTime.UTC().Format(time.RFC3339Nano)),
		HoldingID: *f.SelectedHolding, STARFamily: f.STARFamilyIdentity(), FeederFix: *f.SelectedFeederFix,
		RunwayGroupID: f.Slot.RunwayGroupID, HoldingEntryAt: p.HoldingEntryTime,
		ReleaseAt: p.ApproachReleaseTime, Transit: p.PostHoldingTransit, AdditionalApproachTime: p.AdditionalApproachTime,
		FeederTransit: feederTransit, RouteDigest: digest, PolicyVersion: release.PolicyVersion,
	}
	return f
}

// Only exchange the queue positions of aircraft linked by the command.
// Other holders keep their entry order even if their landing slots conflict.
func manualHoldingGroups(state aman.AirportState) map[aman.Callsign]aman.Callsign {
	flights := state.Flights
	links := make(map[aman.Callsign][]aman.Callsign)
	for _, f := range flights {
		if f.ManualPosition == nil || f.Slot == nil || !f.SequenceDisposition.Participates() || holdingQueueTime(f, state.Airport) == nil {
			continue
		}
		peers := []aman.Callsign{f.ManualPosition.AfterCallsign, f.ManualPosition.BeforeCallsign}
		for _, id := range append(peers, f.ManualPosition.HoldingPeers...) {
			if id == "" {
				continue
			}
			if i := flightIndex(flights, id); i >= 0 {
				other := flights[i]
				if other.Slot != nil && other.Slot.RunwayGroupID == f.Slot.RunwayGroupID &&
					other.SequenceDisposition.Participates() && holdingQueueID(other) == holdingQueueID(f) && holdingQueueTime(other, state.Airport) != nil {
					links[f.Callsign] = append(links[f.Callsign], id)
					links[id] = append(links[id], f.Callsign)
				}
			}
		}
	}
	// Separate instructions in the same hold only rank their own members.
	groups := make(map[aman.Callsign]aman.Callsign, len(links))
	var visit func(aman.Callsign, aman.Callsign)
	visit = func(id, root aman.Callsign) {
		if groups[id] != "" {
			return
		}
		groups[id] = root
		for _, peer := range links[id] {
			visit(peer, root)
		}
	}
	for _, f := range flights {
		if len(links[f.Callsign]) > 0 {
			visit(f.Callsign, f.Callsign)
		}
	}
	return groups
}

func (s *Service) refreshApproachReleases(state *aman.AirportState, at time.Time) []release.WakeConflict {
	for i := range state.Flights {
		state.Flights[i].ApproachGuidance = nil
	}
	policy := s.deps.Terminal.ApproachRelease
	if policy == nil {
		return nil
	}
	input := release.Input{At: at, Policy: policy, WorkloadUnknown: s.tmaVolume == nil}
	horizon := at.Add(time.Duration(policy.LookaheadSeconds) * time.Second)
	manualGroups := manualHoldingGroups(*state)
	wakeSpacing := state.WakeSpacing()
	// A move by an aircraft cleared to hold before joining the stack
	// leaves the settled holders' ranks intact. Use the linked order for
	// admission in that group only, without overriding other stack orders.
	clearedGroups := make(map[aman.Callsign]bool)
	for _, f := range state.Flights {
		if group := manualGroups[f.Callsign]; group != "" && holdingStackID(f) == "" && operationalHoldingClearanceFix(f) != "" {
			clearedGroups[group] = true
		}
	}
	for _, f := range state.Flights {
		traffic := release.Traffic{WakeSpacing: &wakeSpacing, Callsign: f.Callsign, Active: f.State != aman.StateLanded && f.State != aman.StateRemoved && f.State != aman.StatePlanned,
			STARFamily: f.STARFamilyIdentity(), FeederFix: stringValue(f.SelectedFeederFix), HoldingID: stringValue(f.SelectedHolding),
			Reservation: f.ApproachRelease}
		held := f.OnHoldingList(state.Airport)
		traffic.Unlisted = !held
		group := manualGroups[f.Callsign]
		if order := aman.ActiveHoldingStackReleaseOrder(f); held && order != nil && !clearedGroups[group] {
			traffic.HoldingStackRank = order.Rank
		} else if group != "" {
			traffic.ManualHoldingGroup, traffic.HoldingStackRank = group, f.Slot.Sequence
		}
		if f.SelectedRunwayGroup != nil {
			traffic.RunwayGroupID = *f.SelectedRunwayGroup
		} else if f.ApproachRelease != nil {
			traffic.RunwayGroupID = f.ApproachRelease.RunwayGroupID
		}
		if f.Slot != nil {
			traffic.SlotAt = f.Slot.Time
		}
		// Rate policy survives loss of holding timing, prediction or assignment.
		// Due/observed admissions still require the schedule at their entry time.
		traffic.Spacing = s.releaseStreamSpacings(*state, traffic.RunwayGroupID, traffic.STARFamily)
		if held && holdingStackID(f) != "" {
			traffic.EntryAt = f.HoldingStack.FirstObservedAt
		} else if held {
			traffic.EntryAt = f.HoldingClearance.ObservedAt
		}
		observation := f.LatestObservation
		if observation != nil {
			traffic.WakeCategory = strings.ToUpper(strings.TrimSpace(stringValue(observation.WakeCategory)))
		}
		fresh := f.DataStatus == aman.DataFresh && observation != nil && observation.Surveillance != nil &&
			observation.Surveillance.ObservedAt != nil && !observation.Surveillance.ObservedAt.After(at) &&
			at.Sub(*observation.Surveillance.ObservedAt) <= tmaSurveillanceFresh
		if f.TMAEntry != nil && f.TMAEntry.LastContainment == aman.TMAInside && (!held || aman.ConfirmedActiveHoldingSince(f) == nil) {
			traffic.InApproach = true
		}
		if traffic.Active && !fresh {
			traffic.Unknown = true
		}
		if fresh && f.ApproachRelease != nil && f.RouteProgress != nil {
			// Evidence must be newer than the accepted EAT, and the retained holding
			// fix must no longer occur in the physical remaining route.
			traffic.Released = observedPastReservedHold(f, *f.ApproachRelease)
		}
		if traffic.Active && !held && !traffic.InApproach && fresh {
			entry := s.predictedTMAEntry(f)
			traffic.PredictedApproachEntry = entry
			traffic.Incoming = entry != nil && !entry.After(horizon)
			if entry == nil {
				traffic.Unknown = true
			}
		}
		if f.Prediction != nil && f.Prediction.Publishable && fresh {
			if f.Slot != nil && populateApproachReleaseTiming(f, &traffic, at) {
				traffic.FeederTransit = holdingToFeederTransit(f, *f.Prediction, s.deps.Terminal)
				traffic.NewHoldingEpisode = held && newApproachReleaseEpisode(f, &traffic)
				traffic.Episode = fmt.Sprintf("%s/%s", traffic.HoldingID, traffic.EntryAt.UTC().Format(time.RFC3339Nano))
				if r := f.ApproachRelease; r != nil && r.HoldingID == traffic.HoldingID && !traffic.NewHoldingEpisode {
					traffic.Episode = r.Episode
				}
				traffic.Eligible = f.Prediction.HoldingPlan != nil && f.Prediction.HoldingPlanBlockedBy == nil && traffic.Active && f.SequenceDisposition.Participates() && traffic.STARFamily != "" &&
					traffic.FeederFix != "" && traffic.RouteDigest != "" && !retainedTimingUnavailable(f) &&
					f.FreezeReason != aman.FreezeManual && f.ManualOrder == nil
				// A physical forecast just beyond the slot has no holding plan.
				// It still constrains following releases without becoming an
				// unready holder or acquiring an artificial admission.
				if !held && !traffic.InApproach && f.ApproachRelease == nil && f.Prediction.HoldingPlan == nil &&
					!f.Slot.Time.After(f.Prediction.RawTETA) && f.Prediction.HoldingPlanBlockedBy == nil &&
					traffic.Active && f.SequenceDisposition.Participates() && !f.Expedited && f.State != aman.StateGoAround &&
					f.FreezeReason != aman.FreezeManual && f.ManualOrder == nil && !retainedTimingUnavailable(f) {
					passage := maxTime(at, traffic.EntryAt.Add(time.Second))
					traffic.PredictedStreamPassage = &passage
					traffic.Incoming = traffic.Incoming || !passage.After(horizon)
				}
				if prior := f.ApproachRelease; prior != nil && prior.HoldingID == traffic.HoldingID && !traffic.NewHoldingEpisode {
					traffic.ReservationOrderAt = prior.ReleaseAt
					var reason string
					traffic.Reservation, reason = refreshAcceptedApproachRelease(f, traffic, *policy, at)
					// A nominal journey that no longer fits its landing target is
					// advisory: controllers can recover time with route shortcuts.
					// Retain the admission and keep unrelated intake available.
					if reason != "" && reason != release.TimingConflictReason {
						input.BlockedReason = reason
					}
				}
				episode := aman.ActiveHoldingEpisode(f)
				if p := f.Prediction.HoldingPlan; f.ApproachRelease == nil && p != nil && held && !p.ApproachReleaseTime.After(horizon) && traffic.Eligible && !traffic.Unknown &&
					(episode == nil || !episode.PendingApproachAdmission) {
					traffic.Reservation = &aman.ApproachReleaseReservation{Episode: traffic.Episode, HoldingID: traffic.HoldingID,
						STARFamily: traffic.STARFamily, FeederFix: traffic.FeederFix, RunwayGroupID: traffic.RunwayGroupID,
						HoldingEntryAt: traffic.EntryAt, ReleaseAt: p.ApproachReleaseTime, Transit: traffic.Transit, FeederTransit: traffic.FeederTransit,
						RouteDigest: traffic.RouteDigest, PolicyVersion: release.PolicyVersion}
				}
			} else if traffic.Reservation != nil && !traffic.InApproach && !traffic.Released {
				// An accepted admission cannot make missing physical timing safe.
				traffic.Unknown = true
			}
		}
		// Holding timing disappears after physical release, but an accepted
		// admission still owns its original journey and absorption budget.
		// Check the retained facts independently of fresh prediction availability.
		if traffic.Active && traffic.Reservation != nil && f.Slot != nil && !traffic.NewHoldingEpisode {
			r := *traffic.Reservation
			r.AdditionalApproachTime = max(time.Duration(0), f.Slot.Time.Sub(r.ReleaseAt)-r.Transit)
			traffic.Reservation = &r
			if r.AdditionalApproachTime > time.Duration(policy.MaxAdvanceSeconds)*time.Second && input.BlockedReason == "" {
				input.BlockedReason = "approach_absorption_budget_exceeded"
			}
		}
		// An explicit FMP expedite is an immediate intake commitment even if
		// surveillance still shows the hold. It consumes one buffer place until
		// landing/removal or a successful return to the managed sequence.
		if f.Expedited {
			traffic.Incoming = true
		}
		input.Traffic = append(input.Traffic, traffic)
	}
	result := release.Plan(input)
	state.ReleaseBuffer = &result.Buffer
	facts := make(map[aman.Callsign]release.Traffic, len(input.Traffic))
	for _, f := range input.Traffic {
		facts[f.Callsign] = f
	}
	decisions := make(map[aman.Callsign]*aman.ApproachReleaseReservation, len(result.Decisions))
	for _, d := range result.Decisions {
		decisions[d.Callsign] = d.Reservation
	}
	// Preview beyond the commitment window with the actual decisions already
	// counted. These plans change guidance only; they cannot publish an EAT,
	// consume a buffer place or change sequence/holding priority.
	for i := range input.Traffic {
		input.Traffic[i].Reservation = decisions[input.Traffic[i].Callsign]
	}
	guidance := release.GuidancePlans(input)
	for i := range state.Flights {
		f := &state.Flights[i]
		fact := facts[f.Callsign]
		f.ApproachRelease = decisions[f.Callsign]
		updateReentryAdmission(f, fact, horizon)
		if p, ok := guidance[f.Callsign]; ok && f.ApproachRelease == nil && f.Prediction != nil && !f.Prediction.GeneratedAt.IsZero() {
			f.ApproachGuidance = &aman.ApproachGuidancePlan{HoldingID: fact.HoldingID, RunwayGroupID: fact.RunwayGroupID,
				RouteDigest: fact.RouteDigest, SlotAt: f.Slot.Time, PredictionAt: f.Prediction.GeneratedAt, Plan: p}
		}
		r := f.ApproachRelease
		if f.Expedited || r == nil || r.HoldingID != stringValue(f.SelectedHolding) || f.Prediction == nil || f.Slot == nil ||
			retainedTimingUnavailable(*f) {
			continue
		}
		if f.Prediction.HoldingPlan == nil && (fact.Released || r.ReleasedAt != nil) {
			continue
		}
		p := aman.HoldingPlan{HoldingEntryTime: fact.EntryAt}
		if p.HoldingEntryTime.IsZero() {
			p.HoldingEntryTime = r.HoldingEntryAt
		}
		if !r.ReleaseAt.After(p.HoldingEntryTime) {
			if r.HoldingEntryAt.IsZero() || !r.ReleaseAt.After(r.HoldingEntryAt) {
				continue
			}
			p.HoldingEntryTime = r.HoldingEntryAt
		}
		p.ApproachReleaseTime = r.ReleaseAt
		p.ExpectedHoldingDuration = r.ReleaseAt.Sub(p.HoldingEntryTime)
		// The physical journey remains distinct from planned vectoring/absorption.
		p.PostHoldingTransit = r.Transit
		p.AdditionalApproachTime = max(time.Duration(0), f.Slot.Time.Sub(r.ReleaseAt)-p.PostHoldingTransit)
		r.AdditionalApproachTime = p.AdditionalApproachTime
		prediction := *f.Prediction
		prediction.HoldingPlan = &p
		f.Prediction = &prediction
		applyHoldingFeederTiming(state.Authoritative, f, &p, r.FeederTransit)
	}
	return result.WakeConflicts
}

// If stream constraints prevent an imminent replacement, retry through
// the planner. The next refresh must not treat a declined forecast as
// a legacy commitment, even after a restart.
func updateReentryAdmission(f *aman.AMANFlight, fact release.Traffic, horizon time.Time) {
	e := aman.ActiveHoldingEpisode(*f)
	orderConflict := f.Prediction != nil && f.Prediction.HoldingPlanBlockedBy != nil
	replacing := fact.NewHoldingEpisode && (fact.Eligible || orderConflict) && fact.Reservation != nil && fact.Reservation.HoldingReentryAfter != nil
	if e == nil || !e.PendingApproachAdmission && !replacing {
		return
	}
	episode := *e
	episode.PendingApproachAdmission = f.ApproachRelease == nil && !fact.BaselineReleaseAt.After(horizon)
	f.HoldingEpisode = &episode
	// Ordering conflicts retain the calculated EAT alongside the warning.
	if episode.PendingApproachAdmission && !orderConflict && f.Prediction != nil && f.Prediction.HoldingPlan != nil {
		p := *f.Prediction
		p.HoldingPlan = nil
		f.Prediction = &p
		clearInactiveHoldingFeederETA(f)
	}
}

func newApproachReleaseEpisode(f aman.AMANFlight, t *release.Traffic) bool {
	r := f.ApproachRelease
	e := aman.ActiveHoldingEpisode(f)
	if r == nil && e != nil && e.PendingApproachAdmission {
		t.EntryAt = maxTime(t.EntryAt, *e.StartedAt)
		return true
	}
	// A nearby stack can survive cancellation or be reacquired on a later
	// lap. Only a new observed entry after withdrawal of an established hold
	// can supersede an overdue release without downstream route evidence.
	if r != nil && r.HoldingID == t.HoldingID && r.HoldingReentryAfter != nil && !retainedTimingUnavailable(f) {
		if e != nil && e.Fix == f.HoldingClearance.Hold && (e.Source == "near_fix" || e.Source == "fix_crossing") &&
			e.StartedAt.After(*r.HoldingReentryAfter) &&
			e.StartedAt.After(r.ReleaseAt) && (r.ReleasedAt == nil || e.StartedAt.After(*r.ReleasedAt)) {
			t.EntryAt = maxTime(t.EntryAt, *e.StartedAt)
			return true
		}
	}
	stack := f.HoldingStack
	return stack != nil && stack.Confirmed && stack.HoldingID == t.HoldingID &&
		(r == nil || r.HoldingID != t.HoldingID || r.ReleasedAt != nil && stack.FirstObservedAt.After(*r.ReleasedAt))
}

func observedPastReservedHold(f aman.AMANFlight, r aman.ApproachReleaseReservation) bool {
	if f.LatestObservation == nil || f.LatestObservation.Surveillance == nil || f.LatestObservation.Surveillance.ObservedAt == nil ||
		!f.LatestObservation.Surveillance.ObservedAt.After(r.ReleaseAt) || f.Prediction == nil || !f.Prediction.Publishable || f.Prediction.InputObservedAt.Before(f.LatestObservation.Surveillance.ObservedAt.UTC().Truncate(time.Second)) || f.Prediction.HoldingFixETA != nil {
		return false
	}
	// Remaining leg identities are accepted physical route progress, not an
	// assigned clearance or proximity to a racetrack.
	fix := holdingFixFromID(f, r.HoldingID)
	if len(f.Prediction.RemainingRouteFixes) > 0 {
		for _, to := range f.Prediction.RemainingRouteFixes {
			if to == fix {
				return false
			}
		}
		return true
	}
	// Legacy performance predictions retain the same evidence in Calculation.
	// Missing/empty geometry never proves release, including older RETA rows.
	if f.Prediction.Calculation == nil || len(f.Prediction.Calculation.Legs) == 0 {
		return false
	}
	for _, leg := range f.Prediction.Calculation.Legs {
		if leg.To == fix {
			return false
		}
	}
	return true
}

func holdingFixFromID(f aman.AMANFlight, id string) string {
	if f.HoldingReleaseBasis != nil && f.HoldingReleaseBasis.HoldingID == id {
		return f.HoldingReleaseBasis.Fix
	}
	if f.HoldingClearance != nil && f.HoldingClearance.Hold != "" {
		return strings.ToUpper(f.HoldingClearance.Hold)
	}
	return id
}

// Physical timing is available independently of a positive-duration holding
// plan. In particular, an infeasible slot must not hide an accepted EAT.
func populateApproachReleaseTiming(f aman.AMANFlight, t *release.Traffic, at time.Time) bool {
	t.RouteDigest = f.Prediction.GeometryDigest
	if p := f.Prediction.HoldingPlan; p != nil {
		t.EntryAt, t.ReadyAt, t.Transit = p.HoldingEntryTime, p.HoldingEntryTime, p.PostHoldingTransit
	} else if entry := f.Prediction.HoldingFixETA; entry != nil {
		t.EntryAt, t.ReadyAt = *entry, *entry
		t.Transit = f.Prediction.RawTETA.Sub(*entry)
	}
	if basis := activeHoldingReleaseBasis(f); basis != nil {
		t.EntryAt, t.ReadyAt = basis.HoldingEntryTime, at
		t.Transit, t.RouteDigest = basis.PostHoldingTransit, basis.RouteDigest
	} else if !t.Unlisted && f.HoldingStack != nil && f.HoldingStack.Confirmed && t.Transit > 0 {
		t.EntryAt, t.ReadyAt = f.HoldingStack.FirstObservedAt, at
	}
	t.SlotAt = f.Slot.Time
	t.BaselineReleaseAt = f.Slot.Time.Add(-t.Transit)
	return t.Transit > 0 && !t.EntryAt.IsZero() && t.RouteDigest != ""
}

func refreshAcceptedApproachRelease(f aman.AMANFlight, t release.Traffic, policy aman.ApproachReleasePolicy, at time.Time) (*aman.ApproachReleaseReservation, string) {
	prior := f.ApproachRelease
	r := *prior
	r.RunwayGroupID = t.RunwayGroupID
	if t.STARFamily != "" {
		r.STARFamily = t.STARFamily
	}
	if t.FeederFix != "" {
		r.FeederFix = t.FeederFix
	}
	r.Transit, r.RouteDigest, r.FeederTransit = t.Transit, t.RouteDigest, t.FeederTransit
	due := r.ReleasedAt != nil || !r.ReleaseAt.After(at)
	if !due {
		earliest := t.BaselineReleaseAt.Add(-time.Duration(policy.MaxAdvanceSeconds) * time.Second)
		earliest = maxTime(earliest, t.ReadyAt, t.EntryAt.Add(time.Second))
		if earliest.After(r.ReleaseAt) {
			r.ReleaseAt = earliest
		}
		r.HoldingEntryAt = t.EntryAt
	}
	conflict := due && (f.Slot.Time.Sub(r.ReleaseAt) < t.Transit ||
		!t.Released && !t.InApproach && !r.ReleaseAt.After(t.EntryAt))
	if !due {
		// A future offer may still advance into its newly earlier slot. Only
		// infeasible readiness, or an offer that cannot be advanced, blocks it.
		conflict = maxTime(t.ReadyAt, t.EntryAt.Add(time.Second)).After(t.BaselineReleaseAt) ||
			!t.Eligible && f.Slot.Time.Sub(r.ReleaseAt) < t.Transit
	}
	if conflict && due {
		// Preserve the accepted journey and target, while the new physical
		// timing remains visible in the trajectory and requires review.
		r.Transit, r.RouteDigest = prior.Transit, prior.RouteDigest
		if r.FeederFix == prior.FeederFix {
			r.FeederTransit = prior.FeederTransit
		}
	}
	r.AdditionalApproachTime = max(time.Duration(0), f.Slot.Time.Sub(r.ReleaseAt)-r.Transit)
	if conflict {
		return &r, release.TimingConflictReason
	}
	if r.AdditionalApproachTime > time.Duration(policy.MaxAdvanceSeconds)*time.Second {
		return &r, "approach_absorption_budget_exceeded"
	}
	return &r, ""
}

func maxTime(values ...time.Time) time.Time {
	var latest time.Time
	for _, at := range values {
		if at.After(latest) {
			latest = at
		}
	}
	return latest
}

func (s *Service) releaseStreamSpacings(state aman.AirportState, groupID aman.RunwayGroupID, starFamily string) []release.StreamSpacing {
	multiplier := 1
	for _, policy := range s.deps.Terminal.STARFamilyPolicies {
		if string(policy.STARFamily) == starFamily && policy.SameSTARSpacing.Enabled {
			multiplier = int(policy.SameSTARSpacing.MinimumEmptySlots) + 1
		}
	}
	var result []release.StreamSpacing
	for _, group := range state.RunwayGroups {
		if group.ID != groupID {
			continue
		}
		for _, rate := range sequenceRates(group) {
			if rate.ArrivalsPerHour == 0 {
				continue
			}
			base := time.Hour / time.Duration(rate.ArrivalsPerHour)
			result = append(result, release.StreamSpacing{EffectiveAt: rate.EffectiveAt, Minimum: base, Busy: base * time.Duration(multiplier)})
		}
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].EffectiveAt.Before(result[j].EffectiveAt) })
	return result
}

func (s *Service) predictedTMAEntry(f aman.AMANFlight) *time.Time {
	if f.LatestObservation == nil || f.LatestObservation.Surveillance == nil {
		return nil
	}
	fact := f.LatestObservation.Surveillance
	if e := f.ApproachEntry; e != nil && fact.ObservedAt != nil &&
		e.ObservedAt.Equal(fact.ObservedAt.UTC().Truncate(time.Second)) &&
		f.SelectedRunwayGroup != nil && e.RunwayGroupID == *f.SelectedRunwayGroup && e.Validate() == nil {
		entry := e.EntryAt
		return &entry
	}
	// Legacy aggregates can still supply an unfiltered current calculation.
	if f.RunwayChangePending {
		return nil
	}
	return s.predictedTMAEntryFromCalculation(f.Prediction, fact)
}

func (s *Service) captureApproachEntry(f *aman.AMANFlight, raw aman.Prediction) {
	f.ApproachEntry = nil
	if f.LatestObservation == nil || f.SelectedRunwayGroup == nil {
		return
	}
	entry := s.predictedTMAEntryFromCalculation(&raw, f.LatestObservation.Surveillance)
	if entry != nil {
		f.ApproachEntry = &aman.ApproachEntryEstimate{ObservedAt: raw.InputObservedAt, EntryAt: *entry,
			GeometryDigest: raw.GeometryDigest, RunwayGroupID: *f.SelectedRunwayGroup}
	}
}

func (s *Service) predictedTMAEntryFromCalculation(p *aman.Prediction, fact *aman.SurveillanceFact) *time.Time {
	// InputObservedAt uses whole seconds even when the source report retains
	// subsecond receipt precision. Compare both at the accepted precision.
	if s.tmaVolume == nil || p == nil || !p.Publishable || isPreliminaryPrediction(p) || p.Calculation == nil ||
		fact == nil || fact.AltitudeFeet == nil || fact.ObservedAt == nil ||
		p.InputObservedAt.Before(fact.ObservedAt.UTC().Truncate(time.Second)) {
		return nil
	}
	at := p.InputObservedAt
	altitude := float64(*fact.AltitudeFeet)
	for i, leg := range p.Calculation.Legs {
		endAltitude := altitude
		for _, segment := range p.Calculation.Segments {
			if segment.RouteLegIndex == i {
				endAltitude = segment.EndAltitudeFeet
			}
		}
		if fraction, ok := s.tmaVolume.EntryFraction(leg.StartLatitude, leg.StartLongitude, altitude, leg.EndLatitude, leg.EndLongitude, endAltitude); ok {
			entry := at.Add(time.Duration(float64(leg.Duration) * fraction))
			return &entry
		}
		at = at.Add(leg.Duration)
		altitude = endAltitude
	}
	return nil
}
