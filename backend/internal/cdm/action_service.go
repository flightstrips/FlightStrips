package cdm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	euroscopeEvents "FlightStrips/pkg/events/euroscope"
	"FlightStrips/pkg/helpers"

	"github.com/jackc/pgx/v5"
)

type ActionService struct {
	service *Service
}

// ErrPushbackVerification distinguishes remote verification failures from
// failures preparing or persisting the local timing proposal.
var ErrPushbackVerification = errors.New("pushback vIFF verification failed")

type preparedEobtUpdate struct {
	updated                  *models.CdmData
	normalizedEobt           string
	previousEobt             string
	previousTobt             string
	clamped                  bool
	markerChanged            bool
	shouldForceRecalculate   bool
	shouldTriggerRecalculate bool
	shouldSyncTobt           bool
}

func (c *ActionService) HandleTobtUpdate(ctx context.Context, session int32, callsign string, tobt string, sourcePosition string, sourceRole string) error {
	s := c.service
	callsign = strings.TrimSpace(callsign)
	tobt = strings.TrimSpace(tobt)
	if callsign == "" || !isValidHHMM(tobt) {
		return nil
	}

	strip, before, updated, previousTobt, changed, shouldTriggerRecalculate, err := c.prepareTobtUpdate(ctx, session, callsign, tobt, sourcePosition, sourceRole, time.Now().UTC())
	if err != nil {
		return err
	}
	if strip == nil || updated == nil || !changed {
		return nil
	}

	if err := s.persistCdmUpdate(ctx, session, callsign, before, updated); err != nil {
		return err
	}

	if shouldTriggerRecalculate {
		s.TriggerRecalculate(ctx, session, strip.Origin)
	}
	c.pushTobtAsync(ctx, session, callsign, previousTobt, tobt)
	return nil
}

func (c *ActionService) HandleEobtUpdate(ctx context.Context, session int32, callsign string, eobt string, sourcePosition string, sourceRole string) error {
	s := c.service
	callsign = strings.TrimSpace(callsign)
	eobt = strings.TrimSpace(eobt)
	if callsign == "" {
		return nil
	}
	if eobt != "" && !isValidHHMM(eobt) {
		return nil
	}

	strip, cdmData, err := s.loadCdmActionTarget(ctx, session, callsign)
	if err != nil {
		return err
	}
	if strip == nil || cdmData == nil {
		return nil
	}

	now := time.Now().UTC()
	before := snapshotCdm(cdmData)
	prepared := c.prepareEobtUpdate(session, cdmData, eobt, now, true)
	if prepared.previousEobt == prepared.normalizedEobt && !prepared.shouldForceRecalculate && !prepared.markerChanged {
		if prepared.clamped && eobt != prepared.normalizedEobt {
			c.pushCorrectedEobtToEuroscope(ctx, session, callsign, prepared.normalizedEobt)
		}
		return nil
	}

	if err := s.persistCdmUpdate(ctx, session, callsign, before, prepared.updated); err != nil {
		return err
	}
	if prepared.clamped && eobt != prepared.normalizedEobt {
		c.pushCorrectedEobtToEuroscope(ctx, session, callsign, prepared.normalizedEobt)
	}

	if prepared.shouldTriggerRecalculate {
		s.TriggerRecalculate(ctx, session, strip.Origin)
		if prepared.shouldSyncTobt {
			c.pushTobtAsync(ctx, session, callsign, prepared.previousTobt, prepared.normalizedEobt)
		}
	}
	return nil
}

func (c *ActionService) prepareEobtUpdate(session int32, data *models.CdmData, eobt string, now time.Time, replaceCapMarker bool) preparedEobtUpdate {
	updated := data.Clone()
	normalizedEobt, clamped := c.normalizeMasterEobtValue(session, eobt, now)
	markerChanged := setEobtCapReasonMarker(updated, clamped, replaceCapMarker)
	shouldForceRecalculate := shouldForceRecalculateForStaleSequence(updated, now)
	previousEobt := helpers.ValueOrDefault(updated.EffectiveEobt())
	previousTobt := helpers.ValueOrDefault(updated.EffectiveTobt())
	updated.Eobt = &normalizedEobt
	shouldAlignTobtWithEobt := shouldSyncEobtToTobt(normalizedEobt, now)
	shouldSyncTobt := shouldAlignTobtWithEobt && !hasProtectedConfirmedTobt(updated, previousEobt)
	shouldTriggerRecalculate := clamped || shouldAlignTobtWithEobt || shouldForceRecalculate
	if shouldSyncTobt {
		applyAutoSyncedTobtUpdate(updated, normalizedEobt)
	}
	if shouldTriggerRecalculate {
		updated.MarkLocalRecalculationPending()
	}

	return preparedEobtUpdate{
		updated:                  updated,
		normalizedEobt:           normalizedEobt,
		previousEobt:             previousEobt,
		previousTobt:             previousTobt,
		clamped:                  clamped,
		markerChanged:            markerChanged,
		shouldForceRecalculate:   shouldForceRecalculate,
		shouldTriggerRecalculate: shouldTriggerRecalculate,
		shouldSyncTobt:           shouldSyncTobt,
	}
}

// PrepareEuroscopeEobtSync applies the same EOBT/TOBT rules used by controller
// EOBT actions before an incoming EuroScope strip is persisted. This keeps the
// initial session sync from bypassing master-session clamping and confirmation
// metadata cleanup.
func (c *ActionService) PrepareEuroscopeEobtSync(session int32, data *models.CdmData, eobt string, now time.Time) (*models.CdmData, string, bool) {
	if data != nil && data.TobtAutoAdjusted && strings.TrimSpace(eobt) == helpers.ValueOrDefault(data.EffectiveEobt()) {
		return data.Clone(), strings.TrimSpace(eobt), false
	}
	prepared := c.prepareEobtUpdate(session, data, strings.TrimSpace(eobt), now.UTC(), true)
	return prepared.updated, prepared.normalizedEobt, prepared.clamped
}

// PrepareEuroscopeLogonSync applies the initial logon threshold to the filed
// estimate, including a pilot- or controller-confirmed TOBT.
func (c *ActionService) PrepareEuroscopeLogonSync(data *models.CdmData, eobt string, now time.Time) *models.CdmData {
	updated := data.Clone()
	eobt = truncateCDMClockValue(normalizeCalculationClock(eobt))
	updated.Eobt = &eobt
	tobt := eobt
	if isExplicitlyConfirmedTobt(updated) {
		tobt = normalizeCalculationClock(helpers.ValueOrDefault(updated.EffectiveTobt()))
		if _, valid := parseClock(tobt); !valid || minutesBetween(timeToClock(now), tobt) <= 40 {
			return updated
		}
	}
	adjusted := false
	if _, valid := parseClock(tobt); valid && minutesBetween(timeToClock(now), toHHMMSS(tobt)) > 40 {
		tobt = truncateCDMClockValue(addMinutes(timeToClock(now), 30))
		adjusted = true
	}
	if tobt != helpers.ValueOrDefault(updated.EffectiveTobt()) || tobt != eobt {
		applyAutoSyncedTobtUpdate(updated, tobt)
		updated.TobtAutoAdjusted = adjusted
		updated.MarkLocalRecalculationPending()
	}
	return updated
}

func (c *ActionService) HandleClearanceTobt(ctx context.Context, session int32, callsign string) error {
	strip, data, err := c.loadCdmActionTarget(ctx, session, callsign)
	if err != nil || strip == nil || data == nil {
		return err
	}
	now := time.Now().UTC()
	current := normalizeCalculationClock(helpers.ValueOrDefault(data.EffectiveTobt()))
	tobt, adjust := clearanceTobt(data, now)
	if !adjust {
		return nil
	}
	updated := data.Clone()
	applyAutoSyncedTobtUpdate(updated, tobt)
	if applyTobtRecalculationPolicy(updated, tobt) {
		updated.MarkLocalRecalculationPending()
	}
	if err := c.service.persistCdmUpdate(ctx, session, callsign, snapshotCdm(data), updated); err != nil {
		return err
	}
	if helpers.ValueOrDefault(data.EffectiveEobt()) != tobt {
		c.pushCorrectedEobtToEuroscope(ctx, session, callsign, tobt)
	}
	c.service.TriggerRecalculate(ctx, session, strip.Origin)
	c.pushTobtAsync(ctx, session, callsign, current, tobt)
	return nil
}

func clearanceTobt(data *models.CdmData, now time.Time) (string, bool) {
	if data == nil {
		return "", false
	}
	current := normalizeCalculationClock(helpers.ValueOrDefault(data.EffectiveTobt()))
	if _, valid := parseClock(current); !valid || minutesBetween(timeToClock(now), current) <= 30 {
		return "", false
	}
	return truncateCDMClockValue(addMinutes(timeToClock(now), 15)), true
}

func isExplicitlyConfirmedTobt(data *models.CdmData) bool {
	return data != nil && !data.TobtAutoSynced && (data.TobtManuallyConfirmed || strings.TrimSpace(helpers.ValueOrDefault(data.TobtConfirmedBy)) != "")
}

func (c *ActionService) normalizeMasterEobtValue(session int32, eobt string, now time.Time) (string, bool) {
	normalized := truncateCDMClockValue(normalizeCalculationClock(eobt))
	if _, ok := parseClock(normalized); !ok {
		return truncateCDMClockValue(addMinutes(timeToClock(now), masterEobtClampTarget)), true
	}
	if minutesBetween(timeToClock(now), toHHMMSS(normalized)) <= masterEobtClampThreshold {
		return normalized, false
	}
	return truncateCDMClockValue(addMinutes(timeToClock(now), masterEobtClampTarget)), true
}

func (c *ActionService) normalizeExistingMasterSessionEobts(ctx context.Context, session int32, airport string, now time.Time) (bool, error) {
	s := c.service
	if strings.TrimSpace(airport) == "" {
		return false, nil
	}

	strips, err := s.stripRepo.ListByOrigin(ctx, session, airport)
	if err != nil {
		return false, err
	}

	normalizedAny := false
	for _, strip := range strips {
		if strip == nil || strip.CdmData == nil {
			continue
		}
		normalized, err := s.normalizeMasterFlightEobt(ctx, session, strip.Callsign, strip.CdmData, now)
		if err != nil {
			return normalizedAny, err
		}
		normalizedAny = normalizedAny || normalized
	}

	return normalizedAny, nil
}

func (c *ActionService) normalizeMasterLookupEobts(ctx context.Context, session int32, lookup map[string]*models.CdmData, now time.Time) (bool, error) {
	s := c.service
	if len(lookup) == 0 {
		return false, nil
	}

	normalizedAny := false
	for callsign, data := range lookup {
		if strings.TrimSpace(callsign) == "" || data == nil {
			continue
		}
		normalized, err := s.normalizeMasterFlightEobt(ctx, session, callsign, data, now)
		if err != nil {
			return normalizedAny, err
		}
		normalizedAny = normalizedAny || normalized
	}

	return normalizedAny, nil
}

func (c *ActionService) normalizeMasterFlightEobt(ctx context.Context, session int32, callsign string, data *models.CdmData, now time.Time) (bool, error) {
	s := c.service
	if data == nil {
		return false, nil
	}
	if data.TobtAutoAdjusted {
		return false, nil
	}

	currentEobt := helpers.ValueOrDefault(data.EffectiveEobt())
	normalizedEobt, clamped := s.normalizeMasterEobtValue(session, currentEobt, now)
	if !clamped {
		return false, nil
	}

	before := snapshotCdm(data)
	updated := data.Clone()
	markerChanged := setEobtCapReasonMarker(updated, true, false)
	previousEobt := helpers.ValueOrDefault(updated.EffectiveEobt())
	if previousEobt == normalizedEobt && !markerChanged {
		return false, nil
	}

	updated.Eobt = &normalizedEobt
	previousTobt := helpers.ValueOrDefault(updated.EffectiveTobt())
	shouldAlignTobtWithEobt := shouldSyncEobtToTobt(normalizedEobt, now)
	shouldSyncTobt := shouldAlignTobtWithEobt && !hasProtectedConfirmedTobt(updated, previousEobt)
	if shouldSyncTobt {
		applyAutoSyncedTobtUpdate(updated, normalizedEobt)
	}
	updated.MarkLocalRecalculationPending()

	if err := s.persistCdmUpdate(ctx, session, callsign, before, updated); err != nil {
		return false, err
	}
	c.pushCorrectedEobtToEuroscope(ctx, session, callsign, normalizedEobt)
	if shouldSyncTobt {
		c.pushTobtAsync(ctx, session, callsign, previousTobt, normalizedEobt)
	}

	return true, nil
}

func (c *ActionService) HandleClxTobtUpdate(ctx context.Context, session int32, callsign string, tobt string, sourcePosition string, sourceRole string) error {
	s := c.service
	callsign = strings.TrimSpace(callsign)
	tobt = strings.TrimSpace(tobt)
	if callsign == "" || !isValidHHMM(tobt) {
		return nil
	}

	strip, _, updated, previousTobt, changed, shouldTriggerRecalculate, err := c.prepareTobtUpdate(ctx, session, callsign, tobt, sourcePosition, sourceRole, time.Now().UTC())
	if err != nil {
		return err
	}
	if strip == nil || updated == nil {
		return nil
	}

	if changed {
		if err := s.captureViffAuthority(ctx, session, strip, updated); err != nil {
			return err
		}
		if err := s.persistCdmUpdateSilently(ctx, session, callsign, updated); err != nil {
			return err
		}
	}

	if err := s.finalizeClxTobtUpdate(ctx, session, callsign, strip.Origin, shouldTriggerRecalculate); err != nil {
		return err
	}

	c.pushTobtAsync(ctx, session, callsign, previousTobt, tobt)
	return nil
}

func (c *ActionService) HandleDeiceUpdate(ctx context.Context, session int32, callsign string, deiceType string) error {
	s := c.service
	callsign = strings.TrimSpace(callsign)
	deiceType = strings.ToUpper(strings.TrimSpace(deiceType))
	if callsign == "" || !isValidDeiceType(deiceType) {
		return nil
	}

	strip, cdmData, err := s.loadCdmActionTarget(ctx, session, callsign)
	if err != nil {
		return err
	}
	if strip == nil || cdmData == nil {
		return nil
	}

	before := snapshotCdm(cdmData)
	updated := cdmData.Clone()

	current := helpers.ValueOrDefault(updated.DeIce)
	if current == deiceType {
		return nil
	}
	if deiceType == "" {
		updated.DeIce = nil
	} else {
		updated.DeIce = &deiceType
	}
	updated.MarkLocalRecalculationPending()

	if err := s.persistCdmUpdate(ctx, session, callsign, before, updated); err != nil {
		return err
	}
	s.TriggerRecalculate(ctx, session, strip.Origin)
	return nil
}

func (c *ActionService) HandleDeicePlatformUpdate(ctx context.Context, session int32, callsign string, platform string) error {
	s := c.service
	callsign = strings.TrimSpace(callsign)
	platform = strings.ToUpper(strings.TrimSpace(platform))
	if callsign == "" {
		return errors.New("callsign is required")
	}
	if !isValidDeicePlatform(platform) {
		return fmt.Errorf("invalid de-icing platform %q", platform)
	}

	strip, cdmData, err := s.loadCdmActionTarget(ctx, session, callsign)
	if err != nil {
		return err
	}
	if strip == nil || cdmData == nil {
		return nil
	}

	before := snapshotCdm(cdmData)
	updated := cdmData.Clone()
	if helpers.ValueOrDefault(updated.DeicePlatform) == platform && !updated.DeicePlatformAcknowledged {
		return nil
	}
	if platform == "" {
		updated.DeicePlatform = nil
	} else {
		updated.DeicePlatform = &platform
	}
	updated.DeicePlatformAcknowledged = false
	updated.MarkLocalRecalculationPending()

	if err := s.persistCdmUpdate(ctx, session, callsign, before, updated); err != nil {
		return err
	}
	s.TriggerRecalculate(ctx, session, strip.Origin)
	return nil
}

func (c *ActionService) AcknowledgeDeicePlatform(ctx context.Context, session int32, callsign string) error {
	s := c.service
	callsign = strings.TrimSpace(callsign)
	if callsign == "" {
		return errors.New("callsign is required")
	}

	_, cdmData, err := s.loadCdmActionTarget(ctx, session, callsign)
	if err != nil {
		return err
	}
	if cdmData == nil || cdmData.DeicePlatform == nil || cdmData.DeicePlatformAcknowledged {
		return nil
	}

	before := snapshotCdm(cdmData)
	updated := cdmData.Clone()
	updated.DeicePlatformAcknowledged = true
	return s.persistCdmUpdate(ctx, session, callsign, before, updated)
}

func (c *ActionService) HandleAsrtToggle(ctx context.Context, session int32, callsign string, asrt string) error {
	s := c.service
	callsign = strings.TrimSpace(callsign)
	asrt = strings.TrimSpace(asrt)
	if callsign == "" {
		return nil
	}

	_, cdmData, err := s.loadCdmActionTarget(ctx, session, callsign)
	if err != nil {
		return err
	}
	if cdmData == nil {
		return nil
	}

	before := snapshotCdm(cdmData)
	updated := cdmData.Clone()
	if asrt == "" {
		updated.Asrt = nil
	} else {
		updated.Asrt = &asrt
	}
	return s.persistCdmUpdate(ctx, session, callsign, before, updated)
}

func (c *ActionService) HandleTsacUpdate(ctx context.Context, session int32, callsign string, tsac string) error {
	s := c.service
	callsign = strings.TrimSpace(callsign)
	tsac = strings.TrimSpace(tsac)
	if callsign == "" {
		return nil
	}

	_, cdmData, err := s.loadCdmActionTarget(ctx, session, callsign)
	if err != nil {
		return err
	}
	if cdmData == nil {
		return nil
	}

	before := snapshotCdm(cdmData)
	updated := cdmData.Clone()
	if tsac == "" {
		updated.Tsac = nil
	} else {
		updated.Tsac = &tsac
	}
	return s.persistCdmUpdate(ctx, session, callsign, before, updated)
}

func (c *ActionService) HandleManualCtot(ctx context.Context, session int32, callsign string, ctot string) error {
	s := c.service
	callsign = strings.TrimSpace(callsign)
	ctot = strings.TrimSpace(ctot)
	if callsign == "" || !isValidHHMM(ctot) {
		return nil
	}

	strip, cdmData, err := s.loadCdmActionTarget(ctx, session, callsign)
	if err != nil {
		return err
	}
	if strip == nil || cdmData == nil {
		return nil
	}

	before := snapshotCdm(cdmData)
	updated := cdmData.Clone()

	if helpers.ValueOrDefault(updated.Ctot) == ctot && helpers.ValueOrDefault(updated.CtotSource) == models.CtotSourceManual {
		return nil
	}

	updated.Ctot = &ctot
	src := models.CtotSourceManual
	updated.CtotSource = &src
	updated.MarkCtotRecalculationPending()

	if err := s.persistCdmUpdate(ctx, session, callsign, before, updated); err != nil {
		return err
	}
	s.reevaluateCtotValidationAsync(ctx, session, callsign, before, snapshotCdm(updated))
	s.TriggerRecalculate(ctx, session, strip.Origin)
	return nil
}

func (c *ActionService) HandleCtotRemove(ctx context.Context, session int32, callsign string) error {
	s := c.service
	callsign = strings.TrimSpace(callsign)
	if callsign == "" {
		return nil
	}

	strip, cdmData, err := s.loadCdmActionTarget(ctx, session, callsign)
	if err != nil {
		return err
	}
	if strip == nil || cdmData == nil {
		return nil
	}

	if !cdmData.HasManualCtot() {
		return nil
	}

	before := snapshotCdm(cdmData)
	updated := cdmData.Clone()
	updated.Ctot = nil
	updated.CtotSource = nil
	updated.MarkCtotRecalculationPending()

	if err := s.persistCdmUpdate(ctx, session, callsign, before, updated); err != nil {
		return err
	}
	s.reevaluateCtotValidationAsync(ctx, session, callsign, before, snapshotCdm(updated))
	s.TriggerRecalculate(ctx, session, strip.Origin)
	return nil
}

func (c *ActionService) HandleReadyRequest(ctx context.Context, session int32, callsign string, sourcePosition string, sourceRole string) error {
	return c.handleReadyRequest(ctx, session, callsign, sourcePosition, sourceRole, readyRequestTobt)
}

func (c *ActionService) HandleReadyTransfer(ctx context.Context, session int32, callsign string, sourcePosition string, sourceRole string, allowOverride bool) error {
	s := c.service
	strip, data, err := c.loadCdmActionTarget(ctx, session, callsign)
	if err != nil || strip == nil || data == nil {
		return err
	}

	now := time.Now().UTC()
	tobt, autoUpdate, outsideWindow := readyTransferTobt(data, now)
	tsat := helpers.ValueOrDefault(data.EffectiveTsat())
	chooseTobt := func(current *models.CdmData, at time.Time) (string, bool) {
		tobt, autoUpdate, outsideWindow = readyTransferTobt(current, at)
		return tobt, autoUpdate
	}
	if err := c.handleReadyRequest(ctx, session, callsign, sourcePosition, sourceRole, chooseTobt); err != nil {
		return err
	}

	if autoUpdate {
		if s.sequenceService == nil {
			return errors.New("ready-transfer TSAT verification requires local CDM sequencing")
		}
		if err := s.sequenceService.RecalculateAirport(ctx, session, strip.Origin); err != nil {
			return fmt.Errorf("recalculate ready-transfer TSAT for %s: %w", callsign, err)
		}
		data, err = s.stripRepo.GetCdmDataForCallsign(ctx, session, callsign)
		if err != nil {
			return fmt.Errorf("read recalculated ready-transfer TSAT for %s: %w", callsign, err)
		}
		tsat = ""
		if data != nil {
			tsat = helpers.ValueOrDefault(data.EffectiveTsat())
		}
		outsideWindow = !tsatWithinFiveMinutes(tsat, time.Now().UTC())
	}
	if outsideWindow && !allowOverride {
		return fmt.Errorf("%w: TSAT %q", shared.ErrReadyTransferTsatOutsideWindow, tsat)
	}
	return nil
}

func (c *ActionService) HandleReaRequest(ctx context.Context, session int32, callsign string, sourcePosition string, sourceRole string) error {
	return c.handleReadyRequest(ctx, session, callsign, sourcePosition, sourceRole, reaRequestTobt)
}

func (c *ActionService) handleReadyRequest(ctx context.Context, session int32, callsign string, sourcePosition string, sourceRole string, chooseTobt func(*models.CdmData, time.Time) (string, bool)) error {
	s := c.service
	now := time.Now().UTC()
	strip, current, err := c.loadCdmActionTarget(ctx, session, callsign)
	if err != nil || strip == nil || current == nil {
		return err
	}
	if s.viffCtotOnlyFlight(session, strip) {
		return shared.RejectAction("READY is unavailable at regional CDM airports")
	}
	tobt, changeTobt := chooseTobt(current, now)
	before := snapshotCdm(current)
	updated := current.Clone()
	changed, shouldRecalculate := false, false
	if changeTobt {
		_, before, updated, _, changed, shouldRecalculate, err = c.prepareTobtUpdate(ctx, session, callsign, tobt, sourcePosition, sourceRole, now)
	}
	if err != nil {
		return err
	}
	if strip == nil || updated == nil {
		return nil
	}
	readyTime := now.Format("1504")
	if strings.TrimSpace(helpers.ValueOrDefault(updated.Asrt)) == "" {
		updated.Asrt = &readyTime
	}
	rea := "REA"
	updated.Status = &rea
	currentEobt := normalizeCalculationClock(helpers.ValueOrDefault(updated.EffectiveEobt()))
	if currentEobt == "" || !isAfterOrEqual(readyTime, currentEobt) {
		updated.Eobt = &readyTime
	}
	updated.ReadySyncPending = s.client.isValid && s.usesViffSession(session)
	if updated.ReadySyncPending {
		updated.ReadyViffAuthority, err = c.rememberDeferredAuthority(ctx, session, strip, "READY", helpers.ValueOrDefault(updated.Asrt), updated.ReadyViffAuthority)
		if err != nil {
			return err
		}
	}
	if changed || snapshotCdm(updated) != before || updated.ReadySyncPending {
		if err := s.persistCdmUpdate(ctx, session, callsign, before, updated); err != nil {
			return err
		}
	}
	if !updated.ReadySyncPending {
		if shouldRecalculate {
			s.TriggerRecalculate(ctx, session, strip.Origin)
		}
		s.publisher.SendCdmWait(session, callsign)
		return nil
	}
	if err := c.completeReadyViffSync(ctx, session, strip, updated, shouldRecalculate); err != nil {
		return err
	}
	s.publisher.SendCdmWait(session, callsign)
	return nil
}

func validReadyTransferTsat(tsat string, now time.Time) bool {
	tsat = normalizeCalculationClock(tsat)
	if _, ok := parseClock(tsat); !ok {
		return false
	}
	delta := minutesBetween(timeToClock(now), tsat)
	return delta < 6 && delta > -8
}

func readyTransferTobt(data *models.CdmData, now time.Time) (string, bool, bool) {
	if data == nil {
		return "", false, true
	}
	tobt := helpers.ValueOrDefault(data.EffectiveTobt())
	tsat := helpers.ValueOrDefault(data.EffectiveTsat())
	autoUpdate := false
	if _, valid := parseClock(tsat); valid {
		autoUpdate = minutesBetween(timeToClock(now), tsat) > 6
	}
	returnTobt := tobt
	if autoUpdate {
		returnTobt = now.UTC().Format("1504")
	}
	return returnTobt, autoUpdate, !validReadyTransferTsat(tsat, now)
}

func tsatWithinFiveMinutes(tsat string, now time.Time) bool {
	tsat = normalizeCalculationClock(tsat)
	if _, ok := parseClock(tsat); !ok {
		return false
	}
	return math.Abs(minutesBetween(timeToClock(now), tsat)) <= 5
}

func reaRequestTobt(data *models.CdmData, now time.Time) (string, bool) {
	if data == nil {
		return "", false
	}
	if strings.EqualFold(strings.TrimSpace(helpers.ValueOrDefault(data.Status)), "REA") {
		return now.UTC().Format("1504"), true
	}
	tobt := normalizeCalculationClock(helpers.ValueOrDefault(data.EffectiveTobt()))
	if _, ok := parseClock(tobt); !ok {
		return tobt, false
	}
	delta := minutesBetween(timeToClock(now), tobt)
	if delta > 6 || delta < -6 {
		return now.UTC().Format("1504"), true
	}
	return tobt, false
}

func readyRequestTobt(data *models.CdmData, now time.Time) (string, bool) {
	current := now.UTC().Format("1504")
	if data == nil {
		return current, true
	}
	tsat := normalizeCalculationClock(helpers.ValueOrDefault(data.EffectiveTsat()))
	if tsat == "" && data.Calculation != nil && valueOrEmpty(data.Calculation.InvalidReason) == models.CdmInvalidReasonStaleTsat {
		tsat = normalizeCalculationClock(valueOrEmpty(data.ExpiredTsat))
	}
	if _, ok := parseClock(tsat); !ok {
		return current, true
	}
	delta := minutesBetween(timeToClock(now), tsat)
	if delta < -8 {
		return truncateCDMClockValue(addMinutes(timeToClock(now), 10)), true
	}
	if delta >= -8 && delta < 10 && strings.TrimSpace(helpers.ValueOrDefault(data.EffectiveCtot())) != "" {
		return helpers.ValueOrDefault(data.EffectiveTobt()), false
	}
	return current, true
}

// ReadPushbackCtot reads only the vIFF CTOT. FlightStrips is authoritative for TSAT.
func (c *ActionService) ReadPushbackCtot(ctx context.Context, session int32, callsign string) (string, error) {
	s := c.service
	if !s.client.isValid || !s.usesViffSession(session) {
		return "", errors.New("vIFF is unavailable for pushback validation")
	}
	readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	payload, err := s.client.IFPSByCallsign(readCtx, callsign)
	if err != nil {
		return "", err
	}
	row, err := parseIFPSByCallsignResponse(payload)
	if err != nil {
		return "", err
	}
	if row == nil || !strings.EqualFold(row.Callsign, callsign) {
		return "", errors.New("vIFF did not confirm the flight for pushback")
	}
	if truncateCDMClockValue(row.CTOT) != "" || truncateCDMClockValue(row.CDMData.CTOT) == "" {
		ctot, _ := effectiveIfpsCtotAndSource(*row, nil)
		return ctot, nil
	}
	local, err := s.stripRepo.GetCdmDataForCallsign(readCtx, session, callsign)
	if err != nil {
		return "", err
	}
	ctot, _ := effectiveIfpsCtotAndSource(*row, local)
	return ctot, nil
}

func (c *ActionService) completeReadyViffSync(ctx context.Context, session int32, strip *models.Strip, data *models.CdmData, shouldRecalculate bool) error {
	s := c.service
	if strip == nil || data == nil || !s.client.isValid || !s.usesViffSession(session) || s.viffCtotOnlyFlight(session, strip) {
		return nil
	}
	var authorityErr error
	ctx, authorityErr = c.restoreDeferredAuthority(ctx, session, strip, "READY", helpers.ValueOrDefault(data.Asrt), data.ReadyViffAuthority)
	if authorityErr != nil {
		return authorityErr
	}
	ctx, cancel := s.sessionContext(ctx, session)
	defer cancel()
	unlock, err := s.masterViffSync.lockFlightExport(ctx, session, strip.Callsign)
	if err != nil {
		return err
	}
	defer unlock()
	// REA/1 must be acknowledged before the READY-derived TOBT is exported;
	// otherwise upstream may assign a later CTOT while processing the TOBT.
	if err := shared.ValidateCommandAuthority(ctx, session); err != nil {
		return err
	}
	if err := s.client.IFPSDpi(ctx, strip.Callsign, "REA/1"); err != nil {
		return err
	}
	if shouldRecalculate && s.sequenceService != nil && strings.TrimSpace(strip.Origin) != "" {
		if err := s.sequenceService.RecalculateAirport(ctx, session, strip.Origin); err != nil {
			return err
		}
		var err error
		data, err = s.stripRepo.GetCdmDataForCallsign(ctx, session, strip.Callsign)
		if err != nil {
			return err
		}
	}
	if err := s.masterViffSync.pushAuthoritativeViffState(ctx, strip.Callsign, strip, data); err != nil {
		return err
	}
	var confirmed *viffPushState
	if state, ok := buildViffPushState(strip.Callsign, strip, data); ok {
		confirmed = &state
	}
	s.masterViffSync.pushRetries.confirmExport(session, strip.Callsign, confirmed)
	if data.ReadySyncPending {
		if data.ReadyViffAuthority != "" {
			acknowledger, ok := s.stripRepo.(deferredWorkAcknowledger)
			if !ok {
				return shared.RejectAction("conditional CDM authority acknowledgement is unavailable")
			}
			rows, err := acknowledger.AcknowledgeCdmDeferredWork(ctx, session, strip.Callsign, "READY", helpers.ValueOrDefault(data.Asrt), data.ReadyViffAuthority)
			if err != nil {
				return err
			}
			if rows == 1 {
				s.deferredAuthorities.Delete(data.ReadyViffAuthority)
			}
		} else {
			updated := data.Clone()
			updated.ReadySyncPending = false
			if err := s.persistCdmUpdateSilently(ctx, session, strip.Callsign, updated); err != nil {
				return err
			}
		}
	}

	return nil
}

func (c *ActionService) RequestBetterTobt(ctx context.Context, session int32, callsign string) error {
	s := c.service
	if !s.client.isValid {
		return nil
	}
	now := time.Now().UTC()
	format := now.Format("1504")
	status := "REQTOBT/" + format + "/ATC"

	cdmData, err := s.stripRepo.GetCdmDataForCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}

	if cdmData.EffectiveStatus() != nil && *cdmData.EffectiveStatus() == status {
		return nil
	}

	if s.usesViffSession(session) && !s.viffCtotOnlyFlight(session, nil) {
		if err := shared.ValidateCommandAuthority(ctx, session); err != nil {
			return err
		}
		err = s.client.IFPSDpi(ctx, callsign, status)
		if err != nil {
			return err
		}
	}

	before := snapshotCdm(cdmData)
	updated := cdmData.Clone()
	updated.Status = &status
	if err := s.persistCdmUpdate(ctx, session, callsign, before, updated); err != nil {
		return err
	}

	s.publisher.SendCdmWait(session, callsign)

	return nil
}

func (c *ActionService) PushTobt(ctx context.Context, session int32, callsign string, tobt string) error {
	if err := shared.ValidateCommandAuthority(ctx, session); err != nil {
		return err
	}
	s := c.service
	if !s.client.isValid || !s.usesViffSession(session) || s.viffCtotOnlyFlight(session, nil) {
		return nil
	}
	ctx, cancel := s.sessionContext(ctx, session)
	defer cancel()
	unlock, err := s.masterViffSync.lockFlightExport(ctx, session, callsign)
	if err != nil {
		return err
	}
	defer unlock()

	strip, err := s.stripRepo.GetByCallsign(ctx, session, callsign)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	taxiMinutes := s.resolveTaxiMinutes(strip)
	if err := shared.ValidateCommandAuthority(ctx, session); err != nil {
		return err
	}
	if err := s.client.IFPSSetTobt(ctx, callsign, tobt, taxiMinutes); err != nil {
		return err
	}
	s.masterViffSync.pushRetries.requireRefresh(session, callsign)
	return nil
}

func (c *ActionService) loadCdmActionTarget(ctx context.Context, session int32, callsign string) (*models.Strip, *models.CdmData, error) {
	if err := shared.ValidateCommandAuthority(ctx, session); err != nil {
		return nil, nil, err
	}
	s := c.service
	strip, err := s.stripRepo.GetByCallsign(ctx, session, callsign)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	cdmData, err := s.stripRepo.GetCdmDataForCallsign(ctx, session, callsign)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return strip, (&models.CdmData{}).Normalize(), nil
		}
		return nil, nil, err
	}
	return strip, cdmData, nil
}

func (c *ActionService) prepareTobtUpdate(ctx context.Context, session int32, callsign string, tobt string, sourcePosition string, sourceRole string, now time.Time) (*models.Strip, cdmSnapshot, *models.CdmData, string, bool, bool, error) {
	s := c.service
	strip, cdmData, err := s.loadCdmActionTarget(ctx, session, callsign)
	if err != nil {
		return nil, cdmSnapshot{}, nil, "", false, false, err
	}
	if strip == nil || cdmData == nil {
		return strip, cdmSnapshot{}, nil, "", false, false, nil
	}

	before := snapshotCdm(cdmData)
	updated := cdmData.Clone()
	previousTobt := helpers.ValueOrDefault(updated.Tobt)
	prospective := updated.Clone()
	applyConfirmedTobtUpdate(prospective, tobt, sourcePosition, sourceRole)
	shouldTriggerRecalculate := applyTobtRecalculationPolicy(prospective, tobt)
	if prospective.RecalculationMode == models.CdmRecalculationRequired && prospective.HasManualCtot() {
		configSnapshot := c.configSnapshotForStrip(strip)
		taxiAndDeiceMinutes := resolveTaxiMinutesForStrip(strip, configSnapshot) +
			deiceTypeToMinutes(configSnapshot, helpers.ValueOrDefault(prospective.DeIce)) +
			resolveDeiceTaxiMinutes(strip, configSnapshot, helpers.ValueOrDefault(prospective.DeicePlatform))
		earliestTtot := addMinutes(toHHMMSS(tobt), float64(taxiAndDeiceMinutes))
		manualCtot := toHHMMSS(helpers.ValueOrDefault(prospective.Ctot))
		if earliestTtot != "" && manualCtot != "" && minutesBetween(manualCtot, earliestTtot) > 0 {
			prospective.Ctot = nil
			prospective.CtotSource = nil
		}
	}
	metadataChanged := snapshotCdm(prospective) != before
	if previousTobt == tobt && !shouldTriggerRecalculate && !metadataChanged {
		return strip, before, updated, previousTobt, false, false, nil
	}

	updated = prospective
	return strip, before, updated, previousTobt, true, shouldTriggerRecalculate, nil
}

// applyTobtRecalculationPolicy applies the universal TOBT/TSAT protection
// window. The proposed TOBT is always retained. An existing TSAT within five
// minutes on either side is frozen, including when it is slightly earlier than
// TOBT. Outside the window a later TOBT requires a new assignment, while an
// earlier TOBT may only improve the existing assignment.
func applyTobtRecalculationPolicy(updated *models.CdmData, tobt string) bool {
	if updated == nil {
		return false
	}
	updated.ExpiredTsat = nil
	wasPending := updated.NeedsLocalRecalculation()
	previousMode := updated.RecalculationMode
	ts := normalizeCalculationClock(helpers.ValueOrDefault(updated.EffectiveTsat()))
	delta, valid := tobtTsatWindow(tobt, ts)
	if valid && math.Abs(delta) <= 5 {
		if wasPending && previousMode == models.CdmRecalculationImproveOnly {
			// The improvement belonged to an older TOBT outside the window. The
			// replacement TOBT is protected, so that work is now obsolete.
			updated.ClearLocalRecalculationPending()
			return false
		}
		// The protected window freezes this TOBT change's effect on the
		// assignment, but it must not cancel work requested by another input
		// such as de-ice, runway, EOBT or CTOT.
		return wasPending
	}
	if !valid || delta > 5 {
		updated.Tsat = nil
		updated.Ttot = nil
		if !updated.HasManualCtot() {
			updated.Ctot = nil
			updated.CtotSource = nil
			updated.MostPenalizingAirspace = nil
			updated.EcfmpID = nil
		}
		updated.MarkLocalRecalculationPending()
		return true
	}
	if wasPending && previousMode != models.CdmRecalculationImproveOnly {
		// A TOBT improvement is weaker than an already-required recalculation.
		// Keep the stronger mode so other changed inputs cannot be ignored.
		updated.MarkLocalRecalculationPending()
		return true
	}
	updated.MarkLocalImprovementPending()
	return true
}

func (c *ActionService) SyncAsatForGroundState(ctx context.Context, session int32, callsign string, groundState string) error {
	s := c.service
	callsign = strings.TrimSpace(callsign)
	groundState = strings.ToUpper(strings.TrimSpace(groundState))
	if callsign == "" {
		return nil
	}

	strip, cdmData, err := s.loadCdmActionTarget(ctx, session, callsign)
	if err != nil {
		return err
	}
	if cdmData == nil {
		return nil
	}

	currentAsat := helpers.ValueOrDefault(cdmData.Asat)
	shouldHaveAsat := groundStateAllowsAsat(groundState)
	shouldRecordAobt := groundState == euroscopeEvents.GroundStatePush && helpers.ValueOrDefault(cdmData.Aobt) == ""
	if shouldRecordAobt {
		departure, err := c.isLocalDeparture(ctx, session, strip)
		if err != nil {
			return err
		}
		shouldRecordAobt = departure
	}

	before := snapshotCdm(cdmData)
	updated := cdmData.Clone()
	changed := false

	switch {
	case shouldHaveAsat && currentAsat == "":
		now := time.Now().UTC().Format("1504")
		updated.Asat = &now
		changed = true
	case !shouldHaveAsat && currentAsat != "":
		updated.Asat = nil
		updated.MarkLocalRecalculationPending()
		changed = true
	}
	if shouldRecordAobt {
		now := time.Now().UTC().Format("1504")
		updated.Aobt = &now
		updated.AobtViffPending = s.client.isValid && s.usesViffSession(session)
		if updated.AobtViffPending {
			updated.AobtViffAuthority, err = c.rememberDeferredAuthority(ctx, session, strip, "AOBT", now, "")
			if err != nil {
				return err
			}
		}
		changed = true
	}

	if !changed {
		return nil
	}

	if err := s.persistCdmUpdate(ctx, session, callsign, before, updated); err != nil {
		return err
	}
	if shouldRecordAobt {
		c.pushAobtAsync(ctx, session, callsign, *updated.Aobt)
	}
	return nil
}

// RecordAobtForTransfer records that a START REQ transfer gave startup, along with
// the AOBT unless an earlier pushback already recorded one.
func (c *ActionService) RecordAobtForTransfer(ctx context.Context, session int32, callsign string) error {
	strip, data, err := c.loadCdmActionTarget(ctx, session, callsign)
	if err != nil || data == nil {
		return err
	}
	departure, err := c.isLocalDeparture(ctx, session, strip)
	if err != nil || !departure {
		return err
	}
	if helpers.ValueOrDefault(data.Aobt) != "" {
		if !data.StartupGiven {
			updated := data.Clone()
			updated.StartupGiven = true
			if err := c.service.persistCdmUpdate(ctx, session, callsign, snapshotCdm(data), updated); err != nil {
				return err
			}
		}
		c.pushAobtAsync(ctx, session, callsign, helpers.ValueOrDefault(data.Aobt))
		return nil
	}
	now := time.Now().UTC().Format("1504")
	updated := data.Clone()
	updated.Aobt = &now
	updated.StartupGiven = true
	updated.AobtViffPending = c.service.client.isValid && c.service.usesViffSession(session)
	if updated.AobtViffPending {
		updated.AobtViffAuthority, err = c.rememberDeferredAuthority(ctx, session, strip, "AOBT", now, "")
		if err != nil {
			return err
		}
	}
	if err := c.service.persistCdmUpdate(ctx, session, callsign, snapshotCdm(data), updated); err != nil {
		return err
	}
	c.pushAobtAsync(ctx, session, callsign, now)
	return nil
}

func (c *ActionService) ClearAobt(ctx context.Context, session int32, callsign string) error {
	_, data, err := c.loadCdmActionTarget(ctx, session, callsign)
	if err != nil || data == nil || helpers.ValueOrDefault(data.Aobt) == "" {
		return err
	}
	updated := data.Clone()
	updated.Aobt = nil
	updated.StartupGiven = false
	updated.AobtViffPending = false
	updated.AobtViffAuthority = ""
	return c.service.persistCdmUpdate(ctx, session, callsign, snapshotCdm(data), updated)
}

func (c *ActionService) RecordTakeoffClearanceAtot(ctx context.Context, session int32, callsign string) error {
	strip, data, err := c.loadCdmActionTarget(ctx, session, callsign)
	if err != nil || data == nil {
		return err
	}
	departure, err := c.isLocalDeparture(ctx, session, strip)
	if err != nil || !departure {
		return err
	}
	if helpers.ValueOrDefault(data.Atot) != "" {
		c.pushPendingAtotAsync(ctx, session, callsign)
		return nil
	}
	now := time.Now().UTC().Format("1504")
	updated := data.Clone()
	updated.Atot = &now
	updated.AtotViffPending = c.service.client.isValid && c.service.usesViffSession(session)
	if updated.AtotViffPending {
		updated.AtotViffAuthority, err = c.rememberDeferredAuthority(ctx, session, strip, "ATOT", now, "")
		if err != nil {
			return err
		}
	}
	if err := c.service.persistCdmUpdate(ctx, session, callsign, snapshotCdm(data), updated); err != nil {
		return err
	}
	slog.InfoContext(ctx, "Recorded takeoff clearance ATOT",
		slog.Int("session", int(session)), slog.String("callsign", callsign),
		slog.String("atot", now), slog.String("bay", strip.Bay),
		slog.Any("position_altitude", strip.PositionAltitude))
	c.pushPendingAtotAsync(ctx, session, callsign)
	return nil
}

func (c *ActionService) pushPendingAtotAsync(ctx context.Context, session int32, callsign string) {
	if !c.service.client.isValid || !c.service.usesViffSession(session) {
		return
	}
	asyncCtx := detachedContext(ctx)
	go func() {
		if err := c.sendPendingAtot(asyncCtx, session, callsign); err != nil {
			if c.service.isSessionRemoved(session) {
				return
			}
			slog.WarnContext(asyncCtx, "Failed to push ATOT to CDM backend", slog.Int("session", int(session)), slog.String("callsign", callsign), slog.Any("error", err))
		}
	}()
}

func (c *ActionService) sendPendingAtot(ctx context.Context, session int32, callsign string) error {
	return c.sendPendingMilestone(ctx, session, callsign, false)
}

// PreparePushback updates an expired or premature TOBT and returns the final
// local assignment together with whether vIFF acknowledged the proposal.
func (c *ActionService) PreparePushback(ctx context.Context, session int32, callsign string) (string, string, bool, error) {
	s := c.service
	strip, data, err := c.loadCdmActionTarget(ctx, session, callsign)
	if err != nil || strip == nil || data == nil {
		return "", "", false, err
	}
	now := time.Now().UTC()
	tobt := now.Format("1504")
	_, before, updated, _, changed, shouldRecalculate, err := c.prepareTobtUpdate(ctx, session, callsign, tobt, "FlightStrips", "ATC", now)
	if err != nil {
		return "", "", false, err
	}
	if shouldRecalculate {
		// Startup approval sets ASAT before pushback. Allow this explicit
		// correction to replace the old TSAT while the flight is still on block.
		updated.PushbackRecalculate = true
	}
	if changed || shouldRecalculate {
		if err := s.persistCdmUpdate(ctx, session, callsign, before, updated); err != nil {
			return "", "", false, err
		}
	}
	if s.sequenceService == nil {
		return "", "", false, errors.New("pushback verification requires local CDM sequencing")
	}
	if err := s.sequenceService.RecalculateAirport(ctx, session, strip.Origin); err != nil {
		return "", "", false, err
	}
	data, err = s.stripRepo.GetCdmDataForCallsign(ctx, session, callsign)
	if err != nil {
		return "", "", false, err
	}
	return c.verifyPushbackProposal(ctx, session, callsign, strip, data, tobt)
}

func (c *ActionService) verifyPushbackProposal(ctx context.Context, session int32, callsign string, strip *models.Strip, data *models.CdmData, tobt string) (string, string, bool, error) {
	s := c.service
	if !s.client.isValid || !s.usesViffSession(session) {
		return helpers.ValueOrDefault(data.EffectiveTsat()), helpers.ValueOrDefault(data.EffectiveCtot()), false, fmt.Errorf("%w: vIFF verification is unavailable", ErrPushbackVerification)
	}
	verifyCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.masterViffSync.pushAuthoritativeViffState(verifyCtx, callsign, strip, data); err != nil {
		return helpers.ValueOrDefault(data.EffectiveTsat()), helpers.ValueOrDefault(data.EffectiveCtot()), false, fmt.Errorf("%w: export pushback proposal: %w", ErrPushbackVerification, err)
	}
	matched := 0
	var verificationErr error
	for attempt := 0; attempt < 3; attempt++ {
		payload, readErr := s.client.IFPSByCallsign(verifyCtx, callsign)
		verificationErr = readErr
		if readErr == nil {
			row, parseErr := parseIFPSByCallsignResponse(payload)
			verificationErr = parseErr
			if parseErr == nil {
				verificationErr = errors.New("vIFF readback did not confirm the proposed TOBT")
			}
			if parseErr == nil && row != nil && (truncateCDMClockValue(row.TOBT) == tobt || truncateCDMClockValue(row.CDMData.TOBT) == tobt) {
				matched++
				if err := s.masterViffSync.refreshMasterFlightFromViff(verifyCtx, session, callsign, strip.Origin); err == nil {
					var latest *models.CdmData
					latest, err = s.stripRepo.GetCdmDataForCallsign(verifyCtx, session, callsign)
					verificationErr = err
					if err == nil {
						if latest == nil {
							verificationErr = errors.New("local CDM data disappeared during pushback verification")
							break
						}
						data = latest
						if helpers.ValueOrDefault(data.EffectiveCtot()) != "" || matched >= 2 {
							return helpers.ValueOrDefault(data.EffectiveTsat()), helpers.ValueOrDefault(data.EffectiveCtot()), true, nil
						}
					}
				} else {
					verificationErr = err
				}
			}
		}
		select {
		case <-verifyCtx.Done():
			return helpers.ValueOrDefault(data.EffectiveTsat()), helpers.ValueOrDefault(data.EffectiveCtot()), false, fmt.Errorf("%w: verify pushback proposal: %w", ErrPushbackVerification, verifyCtx.Err())
		case <-time.After(500 * time.Millisecond):
		}
	}
	if verificationErr == nil {
		verificationErr = errors.New("vIFF readback did not consistently confirm the proposed TOBT")
	}
	return helpers.ValueOrDefault(data.EffectiveTsat()), helpers.ValueOrDefault(data.EffectiveCtot()), false, fmt.Errorf("%w: verify pushback proposal: %w", ErrPushbackVerification, verificationErr)
}

func (c *ActionService) pushAobtAsync(ctx context.Context, session int32, callsign, aobt string) {
	s := c.service
	if aobt == "" || !s.client.isValid || !s.usesViffSession(session) {
		return
	}
	asyncCtx := detachedContext(ctx)
	go func() {
		if err := c.sendPendingAobt(asyncCtx, session, callsign); err != nil {
			if s.isSessionRemoved(session) {
				return
			}
			slog.WarnContext(asyncCtx, "Failed to push AOBT to CDM backend",
				slog.Int("session", int(session)),
				slog.String("callsign", callsign),
				slog.String("value", "AOBT/"+aobt),
				slog.Any("error", err),
			)
		}
	}()
}

func (c *ActionService) pushCorrectedEobtToEuroscope(ctx context.Context, session int32, callsign, eobt string) {
	s := c.service
	if strings.TrimSpace(eobt) == "" {
		return
	}

	if _, human := shared.HumanCommand(ctx); human {
		if err := shared.DispatchCommand(ctx, session, euroscopeEvents.EobtEvent{Callsign: callsign, Eobt: eobt}, nil); err != nil {
			slog.WarnContext(ctx, "CDM command binding unavailable", slog.Any("error", err))
		}
		return
	}
	if _, production := s.euroscopeHub.(shared.AutomaticCommandBindingProvider); production {
		_ = shared.DispatchEuroscopeCommand(ctx, s.euroscopeHub, session, "", euroscopeEvents.EobtEvent{Callsign: callsign, Eobt: eobt}, nil)
		return
	}
	masterCallsign := strings.TrimSpace(s.euroscopeHub.GetMasterCallsign(session))
	if masterCallsign != "" {
		controller, err := s.controllerRepo.GetByCallsign(ctx, session, masterCallsign)
		if err == nil && controller != nil && controller.Cid != nil && strings.TrimSpace(*controller.Cid) != "" {
			s.euroscopeHub.SendEobt(session, strings.TrimSpace(*controller.Cid), callsign, eobt)
			return
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			slog.Warn("Failed to resolve master controller CID for EOBT sync",
				slog.Int("session", int(session)),
				slog.String("master_callsign", masterCallsign),
				slog.Any("error", err),
			)
		}
	}

	s.euroscopeHub.Broadcast(session, euroscopeEvents.EobtEvent{
		Callsign: callsign,
		Eobt:     eobt,
	})
}

func (c *ActionService) finalizeClxTobtUpdate(ctx context.Context, session int32, callsign string, airport string, shouldTriggerRecalculate bool) error {
	s := c.service
	if shouldTriggerRecalculate && s.sequenceService != nil && airport != "" && s.canRunLocalRecalculation(session) {
		// A TOBT change can move more than the edited flight. Use the publishing
		// path so every persisted assignment reaches frontend, EuroScope and vIFF.
		return s.sequenceService.RecalculateAirport(ctx, session, airport)
	}
	s.pushCdmDataAfterRecalc(ctx, session, callsign)
	return nil
}

func (c *ActionService) pushTobtAsync(ctx context.Context, session int32, callsign string, previousTobt string, tobt string) {
	s := c.service
	if !s.client.isValid {
		return
	}
	if strings.TrimSpace(previousTobt) == tobt {
		return
	}
	go func() {
		if s.isSessionRemoved(session) {
			return
		}
		asyncCtx, cancel := s.sessionContext(detachedContext(ctx), session)
		defer cancel()
		if err := s.PushTobt(asyncCtx, session, callsign, tobt); err != nil {
			if s.sessionDisappeared(ctx, session, err) {
				return
			}
			slog.Warn("Failed to push TOBT to CDM backend",
				slog.Int("session", int(session)),
				slog.String("callsign", callsign),
				slog.String("tobt", tobt),
				slog.Any("error", err),
			)
		}
	}()
}

func (c *ActionService) resolveTaxiMinutes(strip *models.Strip) int {
	if strip == nil {
		return DefaultCDMTaxiMinutes
	}
	return resolveTaxiMinutesForStrip(strip, c.configSnapshotForStrip(strip))
}

func (c *ActionService) configSnapshotForStrip(strip *models.Strip) *CdmAirportConfig {
	s := c.service
	if strip == nil {
		return NewDefaultAirportConfig("")
	}
	configSnapshot := NewDefaultAirportConfig(strip.Origin)
	if s.configProvider != nil {
		if configForAirport := s.configProvider.ConfigForAirport(strip.Origin); configForAirport != nil {
			configSnapshot = configForAirport
		}
	}
	return configSnapshot
}

func isValidHHMM(value string) bool {
	if len(value) != 4 {
		return false
	}
	_, ok := parseClock(value)
	if !ok {
		return false
	}
	hours := value[0:2]
	minutes := value[2:4]
	return hours < "24" && minutes < "60"
}

func isValidDeiceType(value string) bool {
	switch value {
	case "", "L", "M", "H", "J":
		return true
	default:
		return false
	}
}

func isValidDeicePlatform(value string) bool {
	switch value {
	case "", "A", "B", "V":
		return true
	default:
		return false
	}
}

func applyConfirmedTobtUpdate(updated *models.CdmData, tobt string, sourcePosition string, sourceRole ...string) {
	if updated == nil {
		return
	}
	updated.Tobt = &tobt
	setBy := strings.TrimSpace(sourcePosition)
	updated.TobtSetBy = &setBy
	confirmedBy := models.TobtConfirmedByATC
	if len(sourceRole) > 0 && strings.EqualFold(strings.TrimSpace(sourceRole[0]), "pilot") {
		confirmedBy = models.TobtConfirmedByPilot
	}
	updated.TobtConfirmedBy = &confirmedBy
	updated.TobtAutoSynced = false
	updated.TobtManuallyConfirmed = true
}

func groundStateAllowsAsat(groundState string) bool {
	switch strings.ToUpper(strings.TrimSpace(groundState)) {
	case "STUP",
		euroscopeEvents.GroundStateStartup,
		euroscopeEvents.GroundStatePush,
		euroscopeEvents.GroundStateTaxi,
		euroscopeEvents.GroundStateLineup,
		euroscopeEvents.GroundStateDepart:
		return true
	default:
		return false
	}
}

func shouldTriggerClockRecalculation(value string, now time.Time) bool {
	normalized := normalizeCalculationClock(value)
	if normalized == "" {
		return false
	}
	return !isMoreThanMinutesPast(normalized, now.UTC().Format("1504"), 0)
}

func applyAutoSyncedTobtUpdate(updated *models.CdmData, tobt string) {
	if updated == nil {
		return
	}
	updated.Tobt = &tobt
	updated.ExpiredTsat = nil
	updated.Eobt = &tobt
	updated.TobtSetBy = nil
	updated.TobtConfirmedBy = nil
	updated.TobtAutoSynced = true
	updated.TobtAutoAdjusted = false
	updated.TobtManuallyConfirmed = false
}

func shouldSyncEobtToTobt(eobt string, now time.Time) bool {
	return shouldTriggerClockRecalculation(eobt, now)
}

func hasProtectedConfirmedTobt(data *models.CdmData, currentEobt string) bool {
	if data == nil {
		return false
	}

	currentTobt := normalizeCalculationClock(helpers.ValueOrDefault(data.EffectiveTobt()))
	if currentTobt == "" {
		return false
	}

	if data.TobtAutoSynced {
		return false
	}

	confirmedBy := strings.TrimSpace(helpers.ValueOrDefault(data.TobtConfirmedBy))
	if confirmedBy == "" {
		return false
	}

	if data.TobtManuallyConfirmed {
		return true
	}

	// Legacy auto-follow TOBTs were stored as ATC-confirmed while mirroring EOBT exactly.
	// Allow those to keep following subsequent EOBT updates.
	return !(confirmedBy == models.TobtConfirmedByATC && currentTobt == normalizeCalculationClock(currentEobt))
}

func shouldForceRecalculateForStaleSequence(data *models.CdmData, now time.Time) bool {
	if data == nil {
		return false
	}

	if helpers.ValueOrDefault(data.EffectivePhase()) == "I" {
		return true
	}

	nowClock := timeToClock(now)
	tsat := normalizeCalculationClock(helpers.ValueOrDefault(data.EffectiveTsat()))
	return tsat != "" && isMoreThanMinutesPast(tsat, nowClock, 5)
}
