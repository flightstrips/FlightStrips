package cdm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	euroscopeEvents "FlightStrips/pkg/events/euroscope"
	frontendEvents "FlightStrips/pkg/events/frontend"
	"FlightStrips/pkg/helpers"

	"github.com/jackc/pgx/v5"
)

type MasterViffSync struct {
	service     *Service
	pushRetries viffPushRetryTracker
	exportLocks sync.Map // map[session:callsign]chan struct{}
}

// Serialize READY and TOBT with asynchronous writes for this flight, including
// payload refresh. Older requests must finish before newer writes succeed.
func (c *MasterViffSync) lockFlightExport(ctx context.Context, session int32, callsign string) (func(), error) {
	key := viffPushKey(session, callsign)
	lock, _ := c.exportLocks.LoadOrStore(key, make(chan struct{}, 1))
	gate := lock.(chan struct{})
	select {
	case gate <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-gate
			return nil, err
		}
		return func() { <-gate }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type viffPushState struct {
	// Each selected proposal carries its own source, independently of its worker.
	source         shared.CommandBinding
	sourceSet      bool
	session        int32
	authorityToken string
	Suspend        bool
	Params         SetCdmDataParams
}

func (c *MasterViffSync) ensureMasterFlightExport(ctx context.Context, session int32, callsign string, local *models.CdmData, remote IFPSData) {
	s := c.service
	if !s.client.isValid || !s.usesViffSession(session) || local == nil || local.ReadySyncPending || local.NeedsLocalRecalculation() || !masterFlightNeedsExport(local, remote) || s.viffCtotOnlyFlight(session, nil) {
		return
	}

	strip, err := s.stripRepo.GetByCallsign(ctx, session, callsign)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		slog.WarnContext(ctx, "Failed to load strip for master CDM export",
			slog.Int("session", int(session)),
			slog.String("callsign", callsign),
			slog.Any("error", err),
		)
	}

	c.pushViffAfterRecalcAsync(ctx, session, callsign, strip, local)
}

func (c *MasterViffSync) mergeMasterViffFlight(ctx context.Context, session int32, callsign string, flight *models.CdmData, row IFPSData, nextCtot string, nextCtotSource string) (*models.CdmData, bool, error) {
	s := c.service
	if flight == nil {
		return nil, false, nil
	}

	effectiveCtot := nextCtot
	if effectiveCtot == "" && flight.HasManualCtot() {
		// An absent network CTOT does not cancel the retained manual slot.
		effectiveCtot = helpers.ValueOrDefault(flight.Ctot)
	}
	ctotChanged := helpers.ValueOrDefault(flight.Ctot) != effectiveCtot
	lastAtfcm := flight.LastViffAtfcmCtot
	if nextCtotSource == models.CtotSourceATFCM {
		lastAtfcm = nextCtot
	} else if lastAtfcm == "" && valueOrEmpty(flight.CtotSource) == models.CtotSourceATFCM {
		lastAtfcm = truncateCDMClockValue(valueOrEmpty(flight.Ctot))
	}
	requestedTobt := truncateCDMClockValue(strings.TrimSpace(row.CDMData.ReqTOBT))
	requestSource := strings.ToUpper(strings.TrimSpace(row.CDMData.ReqTOBTType))
	if requestSource == "" {
		requestSource = "VIFF"
	}
	requestChanged := requestedTobt != "" && isValidHHMM(requestedTobt) &&
		(helpers.ValueOrDefault(flight.Tobt) != requestedTobt ||
			helpers.ValueOrDefault(flight.TobtSetBy) != "vIFF" ||
			helpers.ValueOrDefault(flight.TobtConfirmedBy) != requestSource)
	changed := ctotChanged || requestChanged || lastAtfcm != flight.LastViffAtfcmCtot ||
		helpers.ValueOrDefault(flight.MostPenalizingAirspace) != row.MostPenalizingAirspace ||
		helpers.ValueOrDefault(flight.EcfmpID) != row.regulationReason()
	if !changed {
		return flight, false, nil
	}

	before := snapshotCdm(flight)
	updated := flight.Clone()
	updated.LastViffAtfcmCtot = lastAtfcm
	if nextCtot != "" {
		updated.Ctot = &nextCtot
		updated.CtotSource = &nextCtotSource
		updated.MostPenalizingAirspace = stringPointerIfPresent(row.MostPenalizingAirspace)
		updated.EcfmpID = stringPointerIfPresent(row.regulationReason())
	} else if !flight.HasManualCtot() {
		updated.Ctot = nil
		updated.CtotSource = nil
		updated.MostPenalizingAirspace = nil
		updated.EcfmpID = nil
	}
	needsRecalculate := ctotChanged
	if requestChanged {
		updated.Tobt = &requestedTobt
		setBy := "vIFF"
		updated.TobtSetBy = &setBy
		updated.TobtConfirmedBy = &requestSource
		updated.TobtAutoSynced = false
		updated.TobtManuallyConfirmed = true
		updated.ViffRequestSyncPending = true
		needsRecalculate = applyTobtRecalculationPolicy(updated, requestedTobt) || needsRecalculate
		// The TOBT policy can discard a previous network slot while seeking an
		// improvement. A CTOT in this same vIFF response is authoritative and
		// must remain a constraint on the replacement assignment.
		if nextCtot != "" {
			updated.Ctot = &nextCtot
			updated.CtotSource = &nextCtotSource
			updated.MostPenalizingAirspace = stringPointerIfPresent(row.MostPenalizingAirspace)
			updated.EcfmpID = stringPointerIfPresent(row.regulationReason())
		}
	}
	if ctotChanged {
		updated.MarkCtotRecalculationPending()
	}

	if err := s.persistCdmUpdate(ctx, session, callsign, before, updated); err != nil {
		return nil, false, err
	}
	s.reevaluateCtotValidationAsync(ctx, session, callsign, before, snapshotCdm(updated))
	return updated, needsRecalculate, nil
}

func (c *MasterViffSync) pushViffDataAfterRecalc(ctx context.Context, session int32, callsign string) {
	s := c.service
	if !s.client.isValid || !s.usesViffSession(session) || s.isSessionRemoved(session) {
		return
	}

	data, err := s.stripRepo.GetCdmDataForCallsign(ctx, session, callsign)
	if err != nil {
		slog.WarnContext(ctx, "Failed to load recalculated CDM data",
			slog.Int("session", int(session)),
			slog.String("callsign", callsign),
			slog.Any("error", err),
		)
		return
	}
	// READY-derived state is exported synchronously by completeReadyViffSync
	// only after this flight's own REA/1 has succeeded. An airport-wide
	// recalculation for another flight must not bypass that ordering.
	if data.ReadySyncPending {
		return
	}

	// Load strip for departure info (runway/SID) needed by setCdmData.
	strip, _ := s.stripRepo.GetByCallsign(ctx, session, callsign)
	c.pushViffAfterRecalcAsync(ctx, session, callsign, strip, data)
}

func (c *MasterViffSync) pushCdmDataAfterRecalc(ctx context.Context, session int32, callsign string) {
	s := c.service
	data, err := s.stripRepo.GetCdmDataForCallsign(ctx, session, callsign)
	if err != nil {
		slog.WarnContext(ctx, "Failed to load recalculated CDM data",
			slog.Int("session", int(session)),
			slog.String("callsign", callsign),
			slog.Any("error", err),
		)
		return
	}

	s.publisher.SendCdmUpdates(session, []frontendEvents.CdmDataEvent{shared.BuildFrontendCdmDataEvent(callsign, data)})
	s.euroscopeHub.BroadcastCdmUpdates(session, []euroscopeEvents.CdmUpdateEvent{shared.BuildEuroscopeCdmUpdateEvent(callsign, data)})

	if !s.client.isValid || !s.usesViffSession(session) {
		return
	}

	strip, _ := s.stripRepo.GetByCallsign(ctx, session, callsign)
	c.pushViffAfterRecalcAsync(ctx, session, callsign, strip, data)
}

func (c *MasterViffSync) pushViffAfterRecalcAsync(ctx context.Context, session int32, callsign string, strip *models.Strip, data *models.CdmData) {
	s := c.service
	if !s.client.isValid || !s.usesViffSession(session) || s.isSessionRemoved(session) || s.viffCtotOnlyFlight(session, strip) {
		return
	}
	state, ok := buildViffPushState(callsign, strip, data)
	if !ok {
		return
	}
	state, authorityErr := c.prepareViffAuthority(ctx, session, strip, data, state)
	if authorityErr != nil {
		return
	}
	attempt := c.pushRetries.begin(session, callsign, state, time.Now())
	if attempt == nil {
		return
	}
	asyncCtx, cleanup := s.sessionContext(detachedContext(ctx), session)
	go func() {
		defer cleanup()
		defer func() { c.pushRetries.discard(attempt) }()
		for attempt != nil && asyncCtx.Err() == nil {
			if delay := time.Until(attempt.notBefore); delay > 0 {
				timer := time.NewTimer(delay)
				select {
				case <-asyncCtx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
			if asyncCtx.Err() != nil || !s.usesViffSession(session) {
				return
			}
			if !func() bool {
				unlock, err := c.lockFlightExport(asyncCtx, session, callsign)
				if err != nil {
					return false
				}
				defer unlock()
				attempt = c.pushRetries.prepare(attempt, time.Now())
				if attempt == nil {
					return false
				}
				state := attempt.state
				if attempt.refreshRequired && s.stripRepo != nil {
					var strip *models.Strip
					strip, err = s.stripRepo.GetByCallsign(asyncCtx, session, callsign)
					if errors.Is(err, pgx.ErrNoRows) || (err == nil && strip == nil) {
						return false
					}
					if err == nil {
						var current *models.CdmData
						current, err = s.stripRepo.GetCdmDataForCallsign(asyncCtx, session, callsign)
						if errors.Is(err, pgx.ErrNoRows) || (err == nil && (current == nil || current.ReadySyncPending)) {
							// READY owns its ordered REA/1 then CDM export. A worker
							// started before READY must not bypass that ordering.
							return false
						}
						if err == nil {
							var ok bool
							selectedSource := state.source
							state, ok = buildViffPushState(callsign, strip, current)
							if !ok {
								return false
							}
							refreshCtx := shared.WithoutCommandAuthority(asyncCtx)
							if current.ViffAuthority == "" && selectedSource != nil {
								refreshCtx, err = shared.WithHumanCommand(refreshCtx, selectedSource)
								if err != nil {
									return false
								}
							}
							state, err = c.prepareViffAuthority(refreshCtx, session, strip, current, state)
							if err != nil {
								return false
							}
							attempt = c.pushRetries.refresh(attempt, state)
							if attempt == nil {
								return false
							}
						}
					}
				}
				if err == nil {
					err = s.pushViffState(asyncCtx, callsign, state)
				}
				result := c.pushRetries.complete(attempt, err, time.Now())
				if err != nil && asyncCtx.Err() == nil {
					message := "Failed to push CDM data to CDM backend"
					if result.next == nil && result.failures > 0 {
						message = "Failed to push CDM data to vIFF within five minutes; giving up"
					}
					slog.Log(asyncCtx, result.level, message,
						slog.Int("session", int(session)),
						slog.String("callsign", callsign),
						slog.Bool("suspend", state.Suspend),
						slog.String("tobt", state.Params.Tobt),
						slog.String("tsat", state.Params.Tsat),
						slog.String("ttot", state.Params.Ttot),
						slog.String("ctot", state.Params.Ctot),
						slog.String("reason", state.Params.Reason),
						slog.String("asrt", state.Params.Asrt),
						slog.String("dep_info", state.Params.DepInfo),
						slog.Uint64("attempts", uint64(result.failures)),
						slog.Duration("failing_for", result.failingFor),
						slog.Any("error", err),
					)
				}
				attempt = result.next
				return true
			}() {
				return
			}
		}
	}()
}

func (c *MasterViffSync) pushViffAfterRecalc(ctx context.Context, callsign string, strip *models.Strip, data *models.CdmData) error {
	s := c.service
	if strip != nil && s.viffCtotOnlyFlight(strip.Session, strip) {
		return nil
	}
	state, ok := buildViffPushState(callsign, strip, data)
	if !ok {
		return nil
	}
	session := int32(0)
	if strip != nil {
		session = strip.Session
	}
	if binding, human := shared.HumanCommand(ctx); human && session == 0 {
		session = binding.Session()
	}
	state, err := c.prepareViffAuthority(ctx, session, strip, data, state)
	if err != nil {
		return err
	}
	return s.pushViffState(ctx, callsign, state)
}

func (c *MasterViffSync) pushAuthoritativeViffState(ctx context.Context, callsign string, strip *models.Strip, data *models.CdmData) error {
	if strip != nil && c.service.viffCtotOnlyFlight(strip.Session, strip) {
		return nil
	}
	if strip != nil {
		if err := shared.ValidateCommandAuthority(ctx, strip.Session); err != nil {
			return err
		}
	}
	if _, ok := buildViffPushState(callsign, strip, data); ok {
		return c.pushViffAfterRecalc(ctx, callsign, strip, data)
	}
	tobt := truncateCDMClockValue(helpers.ValueOrDefault(data.EffectiveTobt()))
	if !isValidHHMM(tobt) {
		return fmt.Errorf("cannot export authoritative CDM state for %s without a valid TOBT", callsign)
	}
	session := strip.Session
	if binding, human := shared.HumanCommand(ctx); human && session == 0 {
		session = binding.Session()
	}
	if data.ViffAuthority != "" {
		var err error
		ctx, err = c.service.actionService.restoreDeferredAuthority(shared.WithoutCommandAuthority(ctx), session, strip, "CDM", "", data.ViffAuthority)
		if err != nil {
			return err
		}
	}
	if err := shared.ValidateCommandAuthority(ctx, session); err != nil {
		return err
	}
	if err := c.service.client.IFPSSetTobt(ctx, callsign, tobt, c.service.resolveTaxiMinutes(strip)); err != nil {
		return err
	}
	return c.acknowledgeViffAuthority(ctx, session, callsign, data.ViffAuthority)
}

func (c *MasterViffSync) pushViffState(ctx context.Context, callsign string, state viffPushState) error {
	if state.sourceSet {
		ctx = shared.WithoutCommandAuthority(ctx)
		if state.source != nil {
			var err error
			ctx, err = shared.WithHumanCommand(ctx, state.source)
			if err != nil {
				return err
			}
		}
	}
	session := state.session
	if binding, human := shared.HumanCommand(ctx); human && session == 0 {
		session = binding.Session()
	}
	if err := shared.ValidateCommandAuthority(ctx, session); err != nil {
		return err
	}
	var err error
	if state.Suspend {
		err = c.service.client.IFPSDpi(ctx, callsign, "SUSP")
	} else {
		err = c.service.client.IFPSSetCdmData(ctx, state.Params)
	}
	if err != nil {
		return err
	}
	return c.acknowledgeViffAuthority(ctx, session, callsign, state.authorityToken)
}

func (c *MasterViffSync) clearViffPushSession(session int32) {
	c.pushRetries.removeSession(session)
	prefix := strconv.Itoa(int(session)) + ":"
	c.exportLocks.Range(func(key, _ any) bool {
		if strings.HasPrefix(key.(string), prefix) {
			c.exportLocks.Delete(key)
		}
		return true
	})
}

func (c *MasterViffSync) pushLatestMasterCdmDataToViff(ctx context.Context, session int32, callsign string, strip *models.Strip) error {
	s := c.service
	data, err := s.stripRepo.GetCdmDataForCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}
	return s.pushViffAfterRecalc(ctx, callsign, strip, data)
}

func (c *MasterViffSync) refreshMasterFlightFromViff(ctx context.Context, session int32, callsign string, airport string) error {
	s := c.service
	payload, err := s.client.IFPSByCallsign(ctx, callsign)
	if err != nil {
		return err
	}

	row, err := parseIFPSByCallsignResponse(payload)
	if err != nil || row == nil {
		return err
	}

	flight, err := s.stripRepo.GetCdmDataForCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}

	nextCtot, nextCtotSource := effectiveIfpsCtotAndSource(*row, flight)
	_, needsRecalculate, err := s.mergeMasterViffFlight(ctx, session, callsign, flight, *row, nextCtot, nextCtotSource)
	if err != nil {
		return err
	}
	if !needsRecalculate || s.sequenceService == nil || airport == "" || !s.canRunLocalRecalculation(session) {
		return nil
	}

	if err := s.sequenceService.RecalculateAirportSilently(ctx, session, airport); err != nil {
		return err
	}
	s.pushCdmDataAfterRecalc(ctx, session, callsign)
	return nil
}

func (c *MasterViffSync) masterPosition() string {
	return DefaultMasterPosition
}

func (c *MasterViffSync) registerMasterAsync(ctx context.Context, session int32, airport string) {
	s := c.service
	if !s.client.isValid || airport == "" || !s.airportEnabled(airport) || !s.usesViffSession(session) || s.isSessionRemoved(session) || s.viffCtotOnly(airport) {
		return
	}
	position := s.masterPosition()
	asyncCtx, cancel := s.sessionContext(detachedContext(ctx), session)
	go func() {
		defer cancel()
		if asyncCtx.Err() != nil {
			return
		}
		if err := s.client.SetMasterAirport(asyncCtx, airport, position); err != nil {
			if s.sessionDisappeared(ctx, session, err) {
				return
			}
			slog.Warn("Failed to register CDM master airport",
				slog.Int("session", int(session)),
				slog.String("airport", airport),
				slog.String("position", position),
				slog.Any("error", err),
			)
		}
	}()
}

func (c *MasterViffSync) deregisterMaster(ctx context.Context, airport string) error {
	s := c.service
	airport = strings.TrimSpace(airport)
	if !s.client.isValid || airport == "" || !s.airportEnabled(airport) || s.viffCtotOnly(airport) {
		return nil
	}
	return s.client.ClearMasterAirport(ctx, airport, s.masterPosition())
}

func masterFlightNeedsExport(local *models.CdmData, remote IFPSData) bool {
	if local == nil {
		return false
	}

	if helpers.ValueOrDefault(local.EffectivePhase()) == "I" {
		return !statusImpliesInvalidation(remote.CDMStatus)
	}

	localTsat := truncateCDMClockValue(helpers.ValueOrDefault(local.ViffProposalTsat))
	if localTsat == "" && helpers.ValueOrDefault(local.CtotSource) == "" {
		localTsat = truncateCDMClockValue(helpers.ValueOrDefault(local.EffectiveTsat()))
	}
	if localTsat == "" {
		return false
	}

	localTobt := truncateCDMClockValue(helpers.ValueOrDefault(local.EffectiveTobt()))
	localTtot := truncateCDMClockValue(helpers.ValueOrDefault(local.ViffProposalTtot))
	if localTtot == "" && helpers.ValueOrDefault(local.CtotSource) == "" {
		localTtot = truncateCDMClockValue(helpers.ValueOrDefault(local.EffectiveTtot()))
	}
	localAsrt := truncateCDMClockValue(helpers.ValueOrDefault(local.Asrt))
	localReason := helpers.ValueOrDefault(local.EcfmpID)
	compareReason := helpers.ValueOrDefault(local.CtotSource) == ""

	remoteTobt := truncateCDMClockValue(remote.TOBT)
	remoteTsat := truncateCDMClockValue(remote.CDMData.TSAT)
	remoteTtot := truncateCDMClockValue(remote.CDMData.TTOT)
	remoteAsrt := truncateCDMClockValue(remote.CDMData.ReqASRT)
	remoteReason := remote.CDMData.Reason

	return localTobt != remoteTobt ||
		localTsat != remoteTsat ||
		localTtot != remoteTtot ||
		localAsrt != remoteAsrt ||
		(compareReason && localReason != remoteReason)
}

func buildViffPushState(callsign string, strip *models.Strip, data *models.CdmData) (viffPushState, bool) {
	if data == nil {
		return viffPushState{}, false
	}
	if helpers.ValueOrDefault(data.EffectivePhase()) == "I" {
		return viffPushState{Suspend: true}, true
	}

	tsat := normalizeViffCdmTime(helpers.ValueOrDefault(data.ViffProposalTsat))
	ttot := normalizeViffCdmTime(helpers.ValueOrDefault(data.ViffProposalTtot))
	if tsat == "" && helpers.ValueOrDefault(data.CtotSource) == "" {
		tsat = normalizeViffCdmTime(helpers.ValueOrDefault(data.EffectiveTsat()))
		ttot = normalizeViffCdmTime(helpers.ValueOrDefault(data.EffectiveTtot()))
	}
	if tsat == "" {
		return viffPushState{}, false
	}

	depInfo := ""
	asrt := ""
	if strip != nil {
		depInfo = helpers.ValueOrDefault(strip.Runway) + "/" + helpers.ValueOrDefault(strip.Sid)
		asrt = truncateCDMClockValue(helpers.ValueOrDefault(data.Asrt))
	}

	// Return the received CTOT and regulation alongside the local proposal.
	// Explicit manual assignments use the same fields and remain authoritative.
	ctot := truncateCDMClockValue(helpers.ValueOrDefault(data.Ctot))
	reason := helpers.ValueOrDefault(data.EcfmpID)
	return viffPushState{
		Params: SetCdmDataParams{
			Callsign: callsign,
			Tobt:     normalizeViffCdmTime(helpers.ValueOrDefault(data.EffectiveTobt())),
			Tsat:     tsat,
			Ttot:     ttot,
			Ctot:     ctot,
			Reason:   reason,
			Asrt:     asrt,
			DepInfo:  depInfo,
		},
	}, true
}

func viffPushKey(session int32, callsign string) string {
	return strconv.Itoa(int(session)) + ":" + callsign
}

func parseIFPSByCallsignResponse(payload []byte) (*IFPSData, error) {
	trimmed := strings.TrimSpace(string(payload))
	if trimmed == "" || trimmed == "null" || trimmed == "true" || trimmed == "false" {
		return nil, nil
	}

	var single IFPSData
	if err := json.Unmarshal(payload, &single); err == nil {
		if strings.TrimSpace(single.Callsign) == "" {
			return nil, nil
		}
		return &single, nil
	}

	var many []IFPSData
	if err := json.Unmarshal(payload, &many); err != nil {
		return nil, err
	}
	for _, row := range many {
		if strings.TrimSpace(row.Callsign) != "" {
			result := row
			return &result, nil
		}
	}
	return nil, nil
}

func normalizeViffCdmTime(value string) string {
	value = normalizeCalculationClock(value)
	if value == "" {
		return ""
	}
	return toHHMMSS(value)
}
