package postgres

import (
	"FlightStrips/internal/aman/compatibility"
	"FlightStrips/internal/database"
	"FlightStrips/internal/models"
	"FlightStrips/internal/repository"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/vatsim"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type stripRepository struct {
	db      database.DBTX
	pool    *pgxpool.Pool
	queries *database.Queries
}

// NewStripRepository creates a new StripRepository implementation
func NewStripRepository(db *pgxpool.Pool) *stripRepository {
	return &stripRepository{
		db:      db,
		queries: database.New(db),
		pool:    db,
	}
}

// WithTx returns a strip repository bound to tx.
func (r *stripRepository) WithTx(tx pgx.Tx) repository.StripRepository {
	return &stripRepository{queries: r.queries.WithTx(tx), db: tx}
}

func marshalCdmData(data *models.CdmData) ([]byte, error) {
	return json.Marshal(data.Normalize())
}

func unmarshalCdmData(raw []byte) (*models.CdmData, error) {
	if len(raw) == 0 {
		return (&models.CdmData{}).Normalize(), nil
	}

	var data models.CdmData
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, err
	}

	return data.Normalize(), nil
}

func marshalPdcData(data *models.PdcData) ([]byte, error) {
	return json.Marshal(data.Normalize())
}

func unmarshalPdcData(raw []byte) (*models.PdcData, error) {
	if len(raw) == 0 {
		return (&models.PdcData{}).Normalize(), nil
	}

	var data models.PdcData
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, err
	}

	return data.Normalize(), nil
}

func marshalValidationStatus(status *models.ValidationStatus) ([]byte, error) {
	if status == nil {
		return nil, nil
	}
	return json.Marshal(status)
}

func marshalStringSlice(values []string) ([]byte, error) {
	return json.Marshal(values)
}

func unmarshalValidationStatus(raw []byte) (*models.ValidationStatus, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var v models.ValidationStatus
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return &v, nil
}

// stripToModel converts database.Strip to models.Strip
func stripToModel(db database.Strip) (*models.Strip, error) {
	cdmData, err := unmarshalCdmData(db.CdmData)
	if err != nil {
		return nil, err
	}
	pdcData, err := unmarshalPdcData(db.PdcData)
	if err != nil {
		return nil, err
	}
	validationStatus, err := unmarshalValidationStatus(db.ValidationStatus)
	if err != nil {
		return nil, err
	}
	arrivalETA, err := unmarshalArrivalETA(db.ArrivalEta)
	if err != nil {
		return nil, err
	}

	var radis *models.StripBoardState
	if len(db.BoardState) > 0 {
		if err := json.Unmarshal(db.BoardState, &radis); err != nil {
			return nil, err
		}
	}
	return &models.Strip{
		BoardState:               radis,
		FlightPlanEET:            db.FlightPlanEet,
		ID:                       db.ID,
		Version:                  db.Version,
		Callsign:                 db.Callsign,
		FsScratchPad:             db.FsScratchPad,
		Session:                  db.Session,
		Origin:                   db.Origin,
		Destination:              db.Destination,
		Alternative:              db.Alternative,
		Route:                    db.Route,
		Remarks:                  db.Remarks,
		AssignedSquawk:           db.AssignedSquawk,
		Squawk:                   db.Squawk,
		Sid:                      db.Sid,
		Star:                     db.Star,
		ClearedAltitude:          db.ClearedAltitude,
		Heading:                  db.Heading,
		AircraftType:             db.AircraftType,
		Runway:                   db.Runway,
		RequestedAltitude:        db.RequestedAltitude,
		Capabilities:             db.Capabilities,
		CommunicationType:        db.CommunicationType,
		AircraftCategory:         db.AircraftCategory,
		Stand:                    db.Stand,
		Sequence:                 db.Sequence,
		State:                    db.State,
		Cleared:                  db.Cleared,
		Owner:                    db.Owner,
		Bay:                      db.Bay,
		PositionLatitude:         db.PositionLatitude,
		PositionLongitude:        db.PositionLongitude,
		PositionAltitude:         db.PositionAltitude,
		CdmData:                  cdmData,
		PdcData:                  pdcData,
		NextOwners:               db.NextOwners,
		PreviousOwners:           db.PreviousOwners,
		NextDisplay:              nextDisplayFromColumns(db.NextDisplayLabel, db.NextDisplayFrequency),
		NextControllerSector:     db.NextControllerSector,
		ReleasePoint:             db.ReleasePoint,
		PdcState:                 pdcData.State,
		PdcRequestRemarks:        pdcData.RequestRemarks,
		PdcRequestedAt:           pdcData.RequestedAt,
		PdcMessageSequence:       pdcData.MessageSequence,
		PdcMessageSent:           pdcData.MessageSent,
		StartReq:                 db.StartReq,
		Marked:                   db.Marked,
		Registration:             db.Registration,
		TrackingController:       db.TrackingController,
		Hold:                     db.Hold,
		HoldType:                 db.HoldType,
		HoldEat:                  db.HoldEat,
		EngineType:               db.EngineType,
		SpokenCallsign:           db.SpokenCallsign,
		RunwayCleared:            db.RunwayCleared,
		RunwayConfirmed:          db.RunwayConfirmed,
		UnexpectedChangeFields:   db.UnexpectedChangeFields,
		ControllerModifiedFields: db.ControllerModifiedFields,
		IsManual:                 db.IsManual,
		PersonsOnBoard:           db.PersonsOnBoard,
		FplType:                  db.FplType,
		Language:                 db.Language,
		HasFP:                    db.HasFp,
		FlightRules:              db.FlightRules,
		ValidationStatus:         validationStatus,
		VatsimCID:                db.VatsimCid,
		VatsimRevision:           db.VatsimRevision,
		VatsimSeenAt:             PgTimestamptzToTime(db.VatsimSeenAt),
		EuroscopeSeenAt:          PgTimestamptzToTime(db.EuroscopeSeenAt),
		ArrivalETA:               arrivalETA,
	}, nil
}

func unmarshalArrivalETA(raw []byte) (*models.ArrivalETA, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var eta models.ArrivalETA
	if err := json.Unmarshal(raw, &eta); err != nil {
		return nil, err
	}
	return &eta, nil
}

// Create inserts a new strip and records its persisted ID and version.
func (r *stripRepository) Create(ctx context.Context, strip *models.Strip) error {
	cdmData, err := marshalCdmData(strip.CdmData)
	if err != nil {
		return err
	}

	nextOwnersJSON, err := marshalOwners(strip.NextOwners)
	if err != nil {
		return err
	}
	previousOwnersJSON, err := marshalOwners(strip.PreviousOwners)
	if err != nil {
		return err
	}
	nextDisplayLabel, nextDisplayFrequency := nextDisplayColumns(strip.NextDisplay)

	var radis []byte
	if strip.BoardState != nil {
		radis, err = json.Marshal(strip.BoardState)
		if err != nil {
			return err
		}
	}
	created, err := r.queries.InsertStrip(ctx, database.InsertStripParams{
		BoardState: radis, IsManual: strip.IsManual, FlightPlanEet: strip.FlightPlanEET,
		Callsign:             strip.Callsign,
		Session:              strip.Session,
		Origin:               strip.Origin,
		Destination:          strip.Destination,
		Alternative:          strip.Alternative,
		Route:                strip.Route,
		Remarks:              strip.Remarks,
		AssignedSquawk:       strip.AssignedSquawk,
		Squawk:               strip.Squawk,
		Sid:                  strip.Sid,
		Star:                 strip.Star,
		ClearedAltitude:      strip.ClearedAltitude,
		Heading:              strip.Heading,
		AircraftType:         strip.AircraftType,
		Runway:               strip.Runway,
		RequestedAltitude:    strip.RequestedAltitude,
		Capabilities:         strip.Capabilities,
		CommunicationType:    strip.CommunicationType,
		AircraftCategory:     strip.AircraftCategory,
		Stand:                strip.Stand,
		Sequence:             strip.Sequence,
		State:                strip.State,
		Cleared:              strip.Cleared,
		Owner:                strip.Owner,
		Bay:                  strip.Bay,
		PositionLatitude:     strip.PositionLatitude,
		PositionLongitude:    strip.PositionLongitude,
		PositionAltitude:     strip.PositionAltitude,
		CdmData:              cdmData,
		NextOwners:           nextOwnersJSON,
		PreviousOwners:       previousOwnersJSON,
		Registration:         strip.Registration,
		TrackingController:   strip.TrackingController,
		Hold:                 strip.Hold,
		HoldType:             strip.HoldType,
		HoldEat:              strip.HoldEat,
		EngineType:           strip.EngineType,
		SpokenCallsign:       strip.SpokenCallsign,
		HasFp:                strip.HasFP,
		FlightRules:          strip.FlightRules,
		StartReq:             strip.StartReq,
		VatsimCid:            strip.VatsimCID,
		VatsimRevision:       strip.VatsimRevision,
		VatsimSeenAt:         TimeToPgTimestamptz(strip.VatsimSeenAt),
		EuroscopeSeenAt:      TimeToPgTimestamptz(strip.EuroscopeSeenAt),
		NextDisplayLabel:     nextDisplayLabel,
		NextDisplayFrequency: nextDisplayFrequency,
	})
	if err != nil {
		return err
	}
	strip.ID, strip.Version = created.ID, created.Version
	return nil
}

// GetByCallsign retrieves a strip by callsign and session
func (r *stripRepository) GetByCallsign(ctx context.Context, session int32, callsign string) (*models.Strip, error) {
	dbStrip, err := r.queries.GetStrip(ctx, database.GetStripParams{
		Session:  session,
		Callsign: callsign,
	})
	if err != nil {
		return nil, err
	}
	return stripToModel(dbStrip)
}

// GetPositionSnapshot loads both records with one database snapshot.
func (r *stripRepository) GetPositionSnapshot(ctx context.Context, session int32, callsign string) (*models.PositionSnapshot, error) {
	if r.pool != nil {
		if value, err, handled := joinPositionBatch(ctx, "snapshot", positionRead{r, session, callsign}, batchPositionReads); handled {
			if err != nil {
				return nil, err
			}
			return value.(*models.PositionSnapshot), nil
		}
	}
	row, err := r.queries.GetPositionSnapshot(ctx, database.GetPositionSnapshotParams{Session: session, Callsign: callsign})
	if err != nil {
		return nil, err
	}
	return positionSnapshotToModel(row.Strip, row.Assignment)
}

func positionSnapshotToModel(dbStrip database.Strip, assignmentJSON []byte) (*models.PositionSnapshot, error) {
	strip, err := stripToModel(dbStrip)
	if err != nil {
		return nil, err
	}
	result := &models.PositionSnapshot{Strip: strip}
	if len(assignmentJSON) != 0 && string(assignmentJSON) != "null" {
		// PostgreSQL column names are snake_case; sqlc's database record uses Go
		// field names. Normalize only keys, preserving pgtype's timestamp decoding.
		var columns map[string]json.RawMessage
		if err := json.Unmarshal(assignmentJSON, &columns); err != nil {
			return nil, err
		}
		fields := make(map[string]json.RawMessage, len(columns))
		for key, value := range columns {
			fields[strings.ReplaceAll(key, "_", "")] = value
		}
		raw, err := json.Marshal(fields)
		if err != nil {
			return nil, err
		}
		var assignment database.StandAssignment
		if err := json.Unmarshal(raw, &assignment); err != nil {
			return nil, err
		}
		result.Assignment = standAssignmentToModel(assignment)
	}
	return result, nil
}

// LockByCallsign retrieves a strip and holds a row lock until the caller's
// transaction commits. SAT uses this before deciding strips.stand is current.
func (r *stripRepository) LockByCallsign(ctx context.Context, session int32, callsign string) (*models.Strip, error) {
	dbStrip, err := r.queries.LockStrip(ctx, database.LockStripParams{Callsign: callsign, Session: session})
	if err != nil {
		return nil, err
	}
	return stripToModel(dbStrip)
}

// TryLockByCallsign avoids waiting on a strip whose ETA writer may be waiting
// for an arrival revision lock held by this transaction.
func (r *stripRepository) TryLockByCallsign(ctx context.Context, session int32, callsign string) (*models.Strip, error) {
	row, err := r.db.Query(ctx, "SELECT * FROM strips WHERE session=$1 AND callsign=$2 FOR UPDATE NOWAIT", session, callsign)
	if err != nil {
		return nil, err
	}
	strip, err := pgx.CollectOneRow(row, pgx.RowToStructByName[database.Strip])
	if err != nil {
		return nil, err
	}
	return stripToModel(strip)
}

// ArrivalETARevision reads the session's timing generation before loading strips.
func (r *stripRepository) ArrivalETARevision(ctx context.Context, session int32) (int64, error) {
	var revision int64
	err := r.db.QueryRow(ctx, "SELECT COALESCE((SELECT revision FROM arrival_eta_revisions WHERE session_id=$1),0)", session).Scan(&revision)
	return revision, err
}

// LockArrivalETARevision protects the timing generation through a stand commit.
func (r *stripRepository) LockArrivalETARevision(ctx context.Context, session int32) (int64, error) {
	var revision int64
	err := r.db.QueryRow(ctx, "SELECT revision FROM arrival_eta_revisions WHERE session_id=$1 FOR SHARE NOWAIT", session).Scan(&revision)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "55P03" {
		return 0, vatsim.ErrArrivalETAChanged
	}
	return revision, err
}

// List retrieves all strips for a session
func (r *stripRepository) List(ctx context.Context, session int32) ([]*models.Strip, error) {
	dbStrips, err := r.queries.ListStrips(ctx, session)
	if err != nil {
		return nil, err
	}

	strips := make([]*models.Strip, len(dbStrips))
	for i, dbStrip := range dbStrips {
		s, err := stripToModel(dbStrip)
		if err != nil {
			return nil, err
		}
		strips[i] = s
	}
	return strips, nil
}

// UpdateIFRManualFPLFields sets IFR FPL fields on an existing strip.
func (r *stripRepository) UpdateIFRManualFPLFields(ctx context.Context, session int32, callsign string, destination string, sid *string, assignedSquawk *string, eobt *string, aircraftType *string, requestedAltitude *int32, route *string, stand *string, runway *string) (int64, error) {
	return r.queries.UpdateIFRManualFPLFields(ctx, database.UpdateIFRManualFPLFieldsParams{
		Session:           session,
		Callsign:          callsign,
		Destination:       destination,
		Sid:               sid,
		AssignedSquawk:    assignedSquawk,
		Eobt:              eobt,
		AircraftType:      aircraftType,
		RequestedAltitude: requestedAltitude,
		Route:             route,
		Stand:             stand,
		Runway:            runway,
	})
}

// UpdateVFRManualFPLFields sets VFR FPL fields and moves the strip to the given bay.
func (r *stripRepository) UpdateVFRManualFPLFields(ctx context.Context, session int32, callsign string, aircraftType *string, personsOnBoard *int32, assignedSquawk string, fplType *string, language *string, remarks *string, bay string) (int64, error) {
	return r.queries.UpdateVFRManualFPLFields(ctx, database.UpdateVFRManualFPLFieldsParams{
		Session:        session,
		Callsign:       callsign,
		AircraftType:   aircraftType,
		PersonsOnBoard: personsOnBoard,
		AssignedSquawk: assignedSquawk,
		FplType:        fplType,
		Language:       language,
		Remarks:        remarks,
		Bay:            bay,
	})
}

// SetHasFP sets the has_fp flag on a strip.
func (r *stripRepository) SetHasFP(ctx context.Context, session int32, callsign string, hasFP bool) error {
	return r.queries.SetHasFP(ctx, session, callsign, hasFP)
}

// Update updates an existing strip and records its persisted ID and version.
func (r *stripRepository) Update(ctx context.Context, strip *models.Strip) (int64, error) {
	cdmData, err := marshalCdmData(strip.CdmData)
	if err != nil {
		return 0, err
	}
	pdcData, err := marshalPdcData(strip.PdcData)
	if err != nil {
		return 0, err
	}
	validationStatus, err := marshalValidationStatus(strip.ValidationStatus)
	if err != nil {
		return 0, err
	}

	nextOwnersJSON, err := marshalOwners(strip.NextOwners)
	if err != nil {
		return 0, err
	}
	previousOwnersJSON, err := marshalOwners(strip.PreviousOwners)
	if err != nil {
		return 0, err
	}
	nextDisplayLabel, nextDisplayFrequency := nextDisplayColumns(strip.NextDisplay)

	params := database.UpdateStripParams{
		FlightPlanEet:            strip.FlightPlanEET,
		Callsign:                 strip.Callsign,
		Session:                  strip.Session,
		Origin:                   strip.Origin,
		Destination:              strip.Destination,
		Alternative:              strip.Alternative,
		Route:                    strip.Route,
		Remarks:                  strip.Remarks,
		AssignedSquawk:           strip.AssignedSquawk,
		Squawk:                   strip.Squawk,
		Sid:                      strip.Sid,
		Star:                     strip.Star,
		ClearedAltitude:          strip.ClearedAltitude,
		Heading:                  strip.Heading,
		AircraftType:             strip.AircraftType,
		Runway:                   strip.Runway,
		RequestedAltitude:        strip.RequestedAltitude,
		Capabilities:             strip.Capabilities,
		CommunicationType:        strip.CommunicationType,
		AircraftCategory:         strip.AircraftCategory,
		Stand:                    strip.Stand,
		Sequence:                 strip.Sequence,
		State:                    strip.State,
		Cleared:                  strip.Cleared,
		Owner:                    strip.Owner,
		Bay:                      strip.Bay,
		PositionLatitude:         strip.PositionLatitude,
		PositionLongitude:        strip.PositionLongitude,
		PositionAltitude:         strip.PositionAltitude,
		CdmData:                  cdmData,
		NextOwners:               nextOwnersJSON,
		PreviousOwners:           previousOwnersJSON,
		ReleasePoint:             strip.ReleasePoint,
		Marked:                   strip.Marked,
		Registration:             strip.Registration,
		TrackingController:       strip.TrackingController,
		Hold:                     strip.Hold,
		HoldType:                 strip.HoldType,
		HoldEat:                  strip.HoldEat,
		SpokenCallsign:           strip.SpokenCallsign,
		RunwayCleared:            strip.RunwayCleared,
		RunwayConfirmed:          strip.RunwayConfirmed,
		EngineType:               strip.EngineType,
		UnexpectedChangeFields:   strip.UnexpectedChangeFields,
		ControllerModifiedFields: strip.ControllerModifiedFields,
		IsManual:                 strip.IsManual,
		PersonsOnBoard:           strip.PersonsOnBoard,
		FplType:                  strip.FplType,
		Language:                 strip.Language,
		HasFp:                    strip.HasFP,
		FlightRules:              strip.FlightRules,
		PdcData:                  pdcData,
		ValidationStatus:         validationStatus,
		StartReq:                 strip.StartReq,
		VatsimCid:                strip.VatsimCID,
		VatsimRevision:           strip.VatsimRevision,
		VatsimSeenAt:             TimeToPgTimestamptz(strip.VatsimSeenAt),
		EuroscopeSeenAt:          TimeToPgTimestamptz(strip.EuroscopeSeenAt),
		NextDisplayLabel:         nextDisplayLabel,
		NextDisplayFrequency:     nextDisplayFrequency,
	}
	if basis := shared.StripSyncWriteBasis(ctx); basis != nil {
		params.SyncStripID, params.SyncVersion = &basis.ID, &basis.Version
		params.SyncClearedAltitude = basis.ClearedAltitude
		params.SyncHold, params.SyncHoldType, params.SyncHoldEat = &basis.Hold, &basis.HoldType, &basis.HoldEat
		if sender, authenticated := shared.StripSyncController(ctx); authenticated {
			params.SyncSender = &sender
		}
		params.SyncRestart = shared.StripSyncLifecycleRestart(ctx)
	}
	updated, err := r.queries.UpdateStrip(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	strip.ID, strip.Version = updated.ID, updated.Version
	strip.ClearedAltitude = updated.ClearedAltitude
	strip.Hold, strip.HoldType, strip.HoldEat = updated.Hold, updated.HoldType, updated.HoldEat
	return 1, nil
}

// Delete removes a strip by callsign and session
func (r *stripRepository) Delete(ctx context.Context, session int32, callsign string) error {
	return r.queries.RemoveStripByID(ctx, database.RemoveStripByIDParams{
		Session:  session,
		Callsign: callsign,
	})
}

// ListByOrigin retrieves all strips for a session by origin
func (r *stripRepository) ListByOrigin(ctx context.Context, session int32, origin string) ([]*models.Strip, error) {
	dbStrips, err := r.queries.ListStripsByOrigin(ctx, database.ListStripsByOriginParams{
		Session: session,
		Origin:  origin,
	})
	if err != nil {
		return nil, err
	}

	strips := make([]*models.Strip, len(dbStrips))
	for i, dbStrip := range dbStrips {
		strip, err := stripToModel(dbStrip)
		if err != nil {
			return nil, err
		}
		strips[i] = strip
	}
	return strips, nil
}

// GetBay retrieves the bay for a strip
func (r *stripRepository) GetBay(ctx context.Context, session int32, callsign string) (string, error) {
	return r.queries.GetBay(ctx, database.GetBayParams{
		Session:  session,
		Callsign: callsign,
	})
}

// UpdateSequence updates the sequence of a strip
func (r *stripRepository) UpdateSequence(ctx context.Context, session int32, callsign string, sequence int32) (int64, error) {
	return r.queries.UpdateStripSequence(ctx, database.UpdateStripSequenceParams{
		Session:  session,
		Callsign: callsign,
		Sequence: sequence,
	})
}

// UpdateBayAndSequence atomically updates both the bay and sequence of a strip.
func (r *stripRepository) UpdateBayAndSequence(ctx context.Context, session int32, callsign string, bay string, sequence int32) (int64, error) {
	return r.queries.UpdateStripBayAndSequence(ctx, database.UpdateStripBayAndSequenceParams{
		Session:  session,
		Callsign: callsign,
		Bay:      bay,
		Sequence: sequence,
	})
}

// UpdateSequenceBulk updates multiple strip sequences
func (r *stripRepository) UpdateSequenceBulk(ctx context.Context, session int32, callsigns []string, sequences []int32) error {
	return r.queries.UpdateStripSequenceBulk(ctx, database.UpdateStripSequenceBulkParams{
		Session:   session,
		Callsigns: callsigns,
		Sequences: sequences,
	})
}

// RecalculateSequences recalculates all sequences in a bay
func (r *stripRepository) RecalculateSequences(ctx context.Context, session int32, bay string, spacing int32) error {
	return r.queries.RecalculateStripSequences(ctx, database.RecalculateStripSequencesParams{
		Session: session,
		Bay:     bay,
		Spacing: spacing,
	})
}

// ListSequences retrieves all sequences in a bay
func (r *stripRepository) ListSequences(ctx context.Context, session int32, bay string) ([]*models.StripSequence, error) {
	rows, err := r.queries.ListStripSequences(ctx, database.ListStripSequencesParams{
		Session: session,
		Bay:     bay,
	})
	if err != nil {
		return nil, err
	}

	result := make([]*models.StripSequence, len(rows))
	for i, row := range rows {
		result[i] = &models.StripSequence{
			Callsign: row.Callsign,
			Sequence: row.Sequence,
		}
	}
	return result, nil
}

// GetSequence retrieves the sequence for a strip in a bay
func (r *stripRepository) GetSequence(ctx context.Context, session int32, callsign string, bay string) (int32, error) {
	return r.queries.GetSequence(ctx, database.GetSequenceParams{
		Session:  session,
		Callsign: callsign,
		Bay:      bay,
	})
}

// GetMaxSequenceInBay retrieves the maximum sequence in a bay
func (r *stripRepository) GetMaxSequenceInBay(ctx context.Context, session int32, bay string) (int32, error) {
	return r.queries.GetMaxSequenceInBay(ctx, database.GetMaxSequenceInBayParams{
		Session: session,
		Bay:     bay,
	})
}

// GetMinSequenceInBay retrieves the minimum sequence in a bay
func (r *stripRepository) GetMinSequenceInBay(ctx context.Context, session int32, bay string) (int32, error) {
	return r.queries.GetMinSequenceInBay(ctx, database.GetMinSequenceInBayParams{
		Session: session,
		Bay:     bay,
	})
}

// GetNextSequence retrieves the next sequence after the given sequence in a bay
func (r *stripRepository) GetNextSequence(ctx context.Context, session int32, bay string, sequence int32) (int32, error) {
	return r.queries.GetNextSequence(ctx, database.GetNextSequenceParams{
		Session:  session,
		Bay:      bay,
		Sequence: sequence,
	})
}

// GetPrevSequence retrieves the largest sequence below seq in a bay, excluding a callsign
func (r *stripRepository) GetPrevSequence(ctx context.Context, session int32, bay string, seq int32, excludeCallsign string) (int32, error) {
	return r.queries.GetPrevSequence(ctx, database.GetPrevSequenceParams{
		Session:         session,
		Bay:             bay,
		Seq:             seq,
		ExcludeCallsign: excludeCallsign,
	})
}

// UpdateSquawk updates the squawk code of a strip
func (r *stripRepository) UpdateSquawk(ctx context.Context, session int32, callsign string, squawk *string, version *int32) (int64, error) {
	return r.queries.UpdateStripSquawkByID(ctx, database.UpdateStripSquawkByIDParams{
		Squawk:   squawk,
		Callsign: callsign,
		Session:  session,
		Version:  version,
	})
}

// UpdateAssignedSquawk updates the assigned squawk code of a strip
func (r *stripRepository) UpdateAssignedSquawk(ctx context.Context, session int32, callsign string, assignedSquawk *string, version *int32) (int64, error) {
	return r.queries.UpdateStripAssignedSquawkByID(ctx, database.UpdateStripAssignedSquawkByIDParams{
		AssignedSquawk: assignedSquawk,
		Callsign:       callsign,
		Session:        session,
		Version:        version,
	})
}

// The query only matches when a value differs, so an unchanged hold reports
// zero rows and the caller suppresses the broadcast.
func (r *stripRepository) UpdateHold(ctx context.Context, session int32, callsign string, hold string, holdType string, holdEat string, version *int32) (int64, error) {
	return r.queries.UpdateStripHoldByID(ctx, database.UpdateStripHoldByIDParams{
		Hold:     hold,
		HoldType: holdType,
		HoldEat:  holdEat,
		Callsign: callsign,
		Session:  session,
		Version:  version,
	})
}

// UpdateClearedAltitude updates the cleared altitude of a strip
func (r *stripRepository) UpdateClearedAltitude(ctx context.Context, session int32, callsign string, altitude *int32, version *int32) (int64, error) {
	return r.queries.UpdateStripClearedAltitudeByID(ctx, database.UpdateStripClearedAltitudeByIDParams{
		ClearedAltitude: altitude,
		Callsign:        callsign,
		Session:         session,
		Version:         version,
	})
}

// UpdateRequestedAltitude updates the requested altitude of a strip
func (r *stripRepository) UpdateRequestedAltitude(ctx context.Context, session int32, callsign string, altitude *int32, version *int32) (int64, error) {
	return r.queries.UpdateStripRequestedAltitudeByID(ctx, database.UpdateStripRequestedAltitudeByIDParams{
		RequestedAltitude: altitude,
		Callsign:          callsign,
		Session:           session,
		Version:           version,
	})
}

// UpdateCommunicationType updates the communication type of a strip
func (r *stripRepository) UpdateCommunicationType(ctx context.Context, session int32, callsign string, commType *string, version *int32) (int64, error) {
	return r.queries.UpdateStripCommunicationTypeByID(ctx, database.UpdateStripCommunicationTypeByIDParams{
		CommunicationType: commType,
		Callsign:          callsign,
		Session:           session,
		Version:           version,
	})
}

// UpdateGroundState updates the ground state of a strip
func (r *stripRepository) UpdateGroundState(ctx context.Context, session int32, callsign string, state *string, bay string, version *int32) (int64, error) {
	return r.queries.UpdateStripGroundStateByID(ctx, database.UpdateStripGroundStateByIDParams{
		State:    state,
		Bay:      bay,
		Callsign: callsign,
		Session:  session,
		Version:  version,
	})
}

// UpdateClearedFlag updates the cleared flag of a strip
func (r *stripRepository) UpdateClearedFlag(ctx context.Context, session int32, callsign string, cleared bool, bay string, version *int32) (int64, error) {
	return r.queries.UpdateStripClearedFlagByID(ctx, database.UpdateStripClearedFlagByIDParams{
		Cleared:  cleared,
		Bay:      bay,
		Callsign: callsign,
		Session:  session,
		Version:  version,
	})
}

// UpdateAircraftPosition updates the aircraft position of a strip
func (r *stripRepository) UpdateAircraftPosition(ctx context.Context, session int32, callsign string, lat *float64, lon *float64, alt *int32, bay string, version *int32) (int64, error) {
	return r.queries.UpdateStripAircraftPositionByID(ctx, database.UpdateStripAircraftPositionByIDParams{
		PositionLatitude:  lat,
		PositionLongitude: lon,
		PositionAltitude:  alt,
		Bay:               bay,
		Callsign:          callsign,
		Session:           session,
		Version:           version,
	})
}

// UpdateAircraftPositionAndBay atomically stores surveillance data and its
// derived bay, rejecting the write when the strip changed after it was read.
func (r *stripRepository) UpdateAircraftPositionAndBay(ctx context.Context, session int32, callsign string, lat *float64, lon *float64, alt *int32, bay string, sequence int32, version int32) (int64, error) {
	if r.pool != nil {
		if value, err, handled := joinPositionBatch(ctx, "persist", positionWrite{r, session, callsign, lat, lon, alt, bay, sequence, version}, batchPositionWrites); handled {
			if err != nil {
				return 0, err
			}
			return value.(int64), nil
		}
	}
	return r.queries.UpdateStripAircraftPositionAndBay(ctx, database.UpdateStripAircraftPositionAndBayParams{
		PositionLatitude:  lat,
		PositionLongitude: lon,
		PositionAltitude:  alt,
		Bay:               bay,
		Sequence:          sequence,
		Callsign:          callsign,
		Session:           session,
		Version:           version,
	})
}

// UpdateBay updates the bay of a strip
func (r *stripRepository) UpdateBay(ctx context.Context, session int32, callsign string, bay string, version *int32) (int64, error) {
	return r.queries.UpdateStripBayByID(ctx, database.UpdateStripBayByIDParams{
		Bay:      bay,
		Callsign: callsign,
		Session:  session,
		Version:  version,
	})
}

// UpdateHeading updates the heading of a strip
func (r *stripRepository) UpdateHeading(ctx context.Context, session int32, callsign string, heading *int32, version *int32) (int64, error) {
	return r.queries.UpdateStripHeadingByID(ctx, database.UpdateStripHeadingByIDParams{
		Heading:  heading,
		Callsign: callsign,
		Session:  session,
		Version:  version,
	})
}

// UpdateHeadingAndGetStrip persists a heading and returns the post-update strip
// in one statement so incremental publications do not need to reload it.
func (r *stripRepository) UpdateHeadingAndGetStrip(ctx context.Context, session int32, callsign string, heading *int32, version *int32) (*models.Strip, int64, error) {
	rows, err := r.db.Query(ctx, `-- update heading returning strip
UPDATE strips
SET heading=$1, version=version+1
WHERE callsign=$2 AND session=$3 AND (version=$4 OR $4 IS NULL)
RETURNING *`, heading, callsign, session, version)
	if err != nil {
		return nil, 0, err
	}
	dbStrip, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[database.Strip])
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, 0, nil
		}
		return nil, 0, err
	}
	strip, err := stripToModel(dbStrip)
	if err != nil {
		return nil, 0, err
	}
	return strip, 1, nil
}

// UpdateStand updates the stand of a strip
func (r *stripRepository) UpdateStand(ctx context.Context, session int32, callsign string, stand *string, version *int32) (int64, error) {
	return r.queries.UpdateStripStandByID(ctx, database.UpdateStripStandByIDParams{
		Stand:    stand,
		Callsign: callsign,
		Session:  session,
		Version:  version,
	})
}

func (r *stripRepository) UpdateRunway(ctx context.Context, session int32, callsign string, runway *string, version *int32) (int64, error) {
	return r.queries.UpdateStripRunwayByID(ctx, database.UpdateStripRunwayByIDParams{
		Runway:   runway,
		Callsign: callsign,
		Session:  session,
		Version:  version,
	})
}

// SetOwner sets the owner of a strip
func (r *stripRepository) SetOwner(ctx context.Context, session int32, callsign string, owner *string, version int32) (int64, error) {
	return r.queries.SetStripOwner(ctx, database.SetStripOwnerParams{
		Owner:    owner,
		Callsign: callsign,
		Session:  session,
		Version:  version,
	})
}

func nextDisplayFromColumns(label, frequency *string) *models.NextDisplay {
	if label == nil || frequency == nil {
		return nil
	}
	return &models.NextDisplay{Label: *label, Frequency: *frequency}
}

func nextDisplayColumns(display *models.NextDisplay) (*string, *string) {
	if display == nil {
		return nil, nil
	}
	return &display.Label, &display.Frequency
}

func marshalOwners(owners []string) ([]byte, error) {
	if owners == nil {
		owners = []string{}
	}
	return marshalStringSlice(owners)
}

// SetRouteState atomically stores the ownership route and its user-facing display.
func (r *stripRepository) SetRouteState(ctx context.Context, session int32, callsign string, nextOwners []string, nextDisplay *models.NextDisplay) error {
	nextOwnersJSON, err := marshalOwners(nextOwners)
	if err != nil {
		return err
	}

	label, frequency := nextDisplayColumns(nextDisplay)
	return r.queries.SetRouteState(ctx, database.SetRouteStateParams{
		Session:              session,
		Callsign:             callsign,
		NextOwners:           nextOwnersJSON,
		NextDisplayLabel:     label,
		NextDisplayFrequency: frequency,
	})
}

func (r *stripRepository) SetNextControllerSelection(ctx context.Context, session int32, callsign, owner, sector string, nextOwners []string, nextDisplay *models.NextDisplay) (int64, error) {
	nextOwnersJSON, err := marshalOwners(nextOwners)
	if err != nil {
		return 0, err
	}
	label, frequency := nextDisplayColumns(nextDisplay)
	return r.queries.SetNextControllerSelection(ctx, database.SetNextControllerSelectionParams{
		Session: session, Callsign: callsign, Owner: &owner, Sector: &sector,
		NextOwners: nextOwnersJSON, NextDisplayLabel: label, NextDisplayFrequency: frequency,
	})
}

// SetPreviousOwners sets the previous owners of a strip
func (r *stripRepository) SetPreviousOwners(ctx context.Context, session int32, callsign string, previousOwners []string) error {
	previousOwnersJSON, err := marshalOwners(previousOwners)
	if err != nil {
		return err
	}

	return r.queries.SetPreviousOwners(ctx, database.SetPreviousOwnersParams{
		Session:        session,
		Callsign:       callsign,
		PreviousOwners: previousOwnersJSON,
	})
}

// SetNextAndPreviousOwners sets both next and previous owners of a strip
func (r *stripRepository) SetNextAndPreviousOwners(ctx context.Context, session int32, callsign string, nextOwners []string, previousOwners []string) error {
	nextOwnersJSON, err := marshalOwners(nextOwners)
	if err != nil {
		return err
	}
	previousOwnersJSON, err := marshalOwners(previousOwners)
	if err != nil {
		return err
	}

	return r.queries.SetNextAndPreviousOwners(ctx, database.SetNextAndPreviousOwnersParams{
		Session:        session,
		Callsign:       callsign,
		NextOwners:     nextOwnersJSON,
		PreviousOwners: previousOwnersJSON,
	})
}

// GetCdmData retrieves CDM data for all strips in a session
func (r *stripRepository) GetCdmData(ctx context.Context, session int32) ([]*models.CdmDataRow, error) {
	rows, err := r.queries.GetCdmData(ctx, session)
	if err != nil {
		return nil, err
	}

	result := make([]*models.CdmDataRow, len(rows))

	for i, row := range rows {
		cdmData, err := unmarshalCdmData(row.CdmData)
		if err != nil {
			return nil, err
		}
		result[i] = &models.CdmDataRow{
			Callsign: row.Callsign,
			Data:     cdmData,
		}
	}
	return result, nil
}

// GetCdmDataForCallsign retrieves CDM data for a specific strip
func (r *stripRepository) GetCdmDataForCallsign(ctx context.Context, session int32, callsign string) (*models.CdmData, error) {
	row, err := r.queries.GetCdmDataForCallsign(ctx, database.GetCdmDataForCallsignParams{
		Session:  session,
		Callsign: callsign,
	})
	if err != nil {
		return nil, err
	}

	result, err := unmarshalCdmData(row.CdmData)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// SetCdmData replaces the persisted CDM document for a strip.
func (r *stripRepository) SetCdmData(ctx context.Context, session int32, callsign string, data *models.CdmData) (int64, error) {
	cdmData, err := marshalCdmData(data)
	if err != nil {
		return 0, err
	}

	return r.queries.SetCdmData(ctx, database.SetCdmDataParams{
		Session:  session,
		Callsign: callsign,
		CdmData:  cdmData,
	})
}

// UpdateReleasePoint updates the release point of a strip
func (r *stripRepository) UpdateReleasePoint(ctx context.Context, session int32, callsign string, releasePoint *string) (int64, error) {
	return r.queries.UpdateReleasePoint(ctx, database.UpdateReleasePointParams{
		Session:      session,
		Callsign:     callsign,
		ReleasePoint: releasePoint,
	})
}

func cloneTimePtr(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func cloneInt32Ptr(value *int32) *int32 {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

// SetPdcData updates the JSON-backed PDC payload for a strip.
func (r *stripRepository) SetPdcData(ctx context.Context, session int32, callsign string, data *models.PdcData) error {
	pdcData, err := marshalPdcData(data)
	if err != nil {
		return err
	}

	return r.queries.SetPdcData(ctx, database.SetPdcDataParams{
		Session:  session,
		Callsign: callsign,
		PdcData:  pdcData,
	})
}

func (r *stripRepository) updatePdcData(ctx context.Context, session int32, callsign string, mutate func(data *models.PdcData)) error {
	strip, err := r.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}

	data := strip.PdcData.Clone()
	mutate(data)

	return r.SetPdcData(ctx, session, callsign, data)
}

// SetPdcRequested sets PDC requested state, timestamp, and request remarks
func (r *stripRepository) SetPdcRequested(ctx context.Context, session int32, callsign string, pdcState string, pdcRequestedAt *time.Time, pdcRequestRemarks *string) error {
	return r.updatePdcData(ctx, session, callsign, func(data *models.PdcData) {
		data.State = pdcState
		data.RequestedAt = cloneTimePtr(pdcRequestedAt)
		data.RequestRemarks = cloneStringPtr(pdcRequestRemarks)
	})
}

// SetPdcMessageSent sets PDC message sent state, sequence, and timestamp
func (r *stripRepository) SetPdcMessageSent(ctx context.Context, session int32, callsign string, pdcState string, pdcMessageSequence *int32, pdcMessageSent *time.Time) error {
	return r.updatePdcData(ctx, session, callsign, func(data *models.PdcData) {
		data.State = pdcState
		data.MessageSequence = cloneInt32Ptr(pdcMessageSequence)
		data.MessageSent = cloneTimePtr(pdcMessageSent)
		data.RequestRemarks = nil
	})
}

// UpdatePdcStatus updates only the PDC state
func (r *stripRepository) UpdatePdcStatus(ctx context.Context, session int32, callsign string, pdcState string) error {
	return r.updatePdcData(ctx, session, callsign, func(data *models.PdcData) {
		data.State = pdcState
		data.RequestRemarks = nil
	})
}

// UpdateMarked updates the marked flag of a strip
func (r *stripRepository) UpdateMarked(ctx context.Context, session int32, callsign string, marked bool, version *int32) (int64, error) {
	return r.queries.UpdateStripMarkedByID(ctx, database.UpdateStripMarkedByIDParams{
		Marked:   marked,
		Callsign: callsign,
		Session:  session,
		Version:  version,
	})
}

func (r *stripRepository) UpdateStartReq(ctx context.Context, session int32, callsign string, startReq bool, version *int32) (int64, error) {
	return r.queries.UpdateStripStartReqByID(ctx, database.UpdateStripStartReqByIDParams{
		StartReq: startReq,
		Callsign: callsign,
		Session:  session,
		Version:  version,
	})
}

// UpdateRegistration updates the registration for a strip.
func (r *stripRepository) UpdateRegistration(ctx context.Context, session int32, callsign string, registration string) error {
	_, err := r.queries.UpdateStripRegistration(ctx, database.UpdateStripRegistrationParams{
		Registration: &registration,
		Callsign:     callsign,
		Session:      session,
	})
	return err
}

// UpdateTrackingController updates the tracking_controller field for a strip.
func (r *stripRepository) UpdateTrackingController(ctx context.Context, session int32, callsign string, trackingController string) (int64, error) {
	return r.queries.UpdateTrackingController(ctx, database.UpdateTrackingControllerParams{
		TrackingController: trackingController,
		Callsign:           callsign,
		Session:            session,
	})
}

// AppendUnexpectedChangeField marks a field as unexpectedly changed on a strip.
func (r *stripRepository) AppendUnexpectedChangeField(ctx context.Context, session int32, callsign string, fieldName string) error {
	return r.queries.AppendUnexpectedChangeField(ctx, database.AppendUnexpectedChangeFieldParams{
		Session:     session,
		Callsign:    callsign,
		ArrayAppend: fieldName,
	})
}

// AppendControllerModifiedField marks a field as controller-modified on a strip.
func (r *stripRepository) AppendControllerModifiedField(ctx context.Context, session int32, callsign string, fieldName string) error {
	return r.queries.AppendControllerModifiedField(ctx, database.AppendControllerModifiedFieldParams{
		Session:     session,
		Callsign:    callsign,
		ArrayAppend: fieldName,
	})
}

func (r *stripRepository) MarkEuroscopeSeen(ctx context.Context, session int32, callsign string) error {
	return r.queries.MarkStripEuroscopeSeen(ctx, database.MarkStripEuroscopeSeenParams{
		Callsign: callsign,
		Session:  session,
	})
}

func (r *stripRepository) ClearEuroscopeSeen(ctx context.Context, session int32, callsign string) error {
	return r.queries.ClearStripEuroscopeSeen(ctx, database.ClearStripEuroscopeSeenParams{
		Callsign: callsign,
		Session:  session,
	})
}

// UpdateArrivalETA persists the accepted SAT arrival estimate. Arrival bay
// transitions are owned by the existing arrival lifecycle, not SAT.
func (r *stripRepository) UpdateArrivalETA(ctx context.Context, session int32, callsign string, eta models.ArrivalETA) (int64, error) {
	payload, err := json.Marshal(eta)
	if err != nil {
		return 0, err
	}
	return r.queries.UpdateStripArrivalETA(ctx, database.UpdateStripArrivalETAParams{
		ArrivalEta: payload,
		Callsign:   callsign,
		Session:    session,
	})
}

// UpdateFallbackArrivalETA protects fresh AMAN projections at write time.
// A nil fallback clears an expired AMAN projection only.
func (r *stripRepository) UpdateFallbackArrivalETA(ctx context.Context, session int32, callsign string, eta *models.ArrivalETA, now time.Time) (*models.ArrivalETA, bool, error) {
	var payload []byte
	if eta != nil {
		var err error
		payload, err = json.Marshal(eta)
		if err != nil {
			return nil, false, err
		}
	}
	rows, err := r.queries.UpdateStripFallbackArrivalETA(ctx, database.UpdateStripFallbackArrivalETAParams{
		ArrivalEta: payload,
		Callsign:   callsign,
		Session:    session,
		AmanSource: compatibility.ArrivalETASource,
		FreshSince: pgtype.Timestamptz{Time: now.Add(-compatibility.FreshFor), Valid: true},
	})
	if err != nil {
		return nil, false, err
	}
	if rows != 0 {
		return eta, true, nil
	}
	strip, err := r.GetByCallsign(ctx, session, callsign)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return strip.ArrivalETA, false, nil
}

// ClearArrivalETA explicitly makes the compatibility estimate unavailable.
// Operational AMAN modes must never reactivate a legacy ETA as a fallback.
func (r *stripRepository) ClearArrivalETA(ctx context.Context, session int32, callsign string) (int64, error) {
	return r.queries.ClearStripArrivalETA(ctx, database.ClearStripArrivalETAParams{
		Callsign: callsign,
		Session:  session,
	})
}

func (r *stripRepository) UpdateVatsimSource(ctx context.Context, session int32, callsign string, source models.VatsimStripSource) (int64, error) {
	cid := source.CID
	revision := source.Revision
	alternate := source.Alternate
	route := source.Route
	remarks := source.Remarks
	assignedSquawk := source.AssignedSquawk
	aircraftType := source.AircraftType

	var latitude *float64
	var longitude *float64
	var altitude *int32
	if source.Online {
		latitude = &source.Latitude
		longitude = &source.Longitude
		altitude = &source.Altitude
	}

	return r.queries.UpdateStripVatsimSource(ctx, database.UpdateStripVatsimSourceParams{
		FlightRules:       source.FlightRules,
		FlightPlanEet:     source.FlightPlanEET,
		VatsimCid:         &cid,
		VatsimRevision:    &revision,
		VatsimSeenAt:      TimeToPgTimestamptz(&source.SeenAt),
		Origin:            source.Origin,
		Destination:       source.Destination,
		Alternative:       &alternate,
		Route:             &route,
		Remarks:           &remarks,
		AssignedSquawk:    &assignedSquawk,
		AircraftType:      &aircraftType,
		Online:            source.Online,
		PositionLatitude:  latitude,
		PositionLongitude: longitude,
		PositionAltitude:  altitude,
		Callsign:          callsign,
		Session:           session,
	})
}

// RemoveUnexpectedChangeField clears the unexpected-change marker for a field on a strip.
func (r *stripRepository) RemoveUnexpectedChangeField(ctx context.Context, session int32, callsign string, fieldName string) error {
	return r.queries.RemoveUnexpectedChangeField(ctx, database.RemoveUnexpectedChangeFieldParams{
		Session:     session,
		Callsign:    callsign,
		ArrayRemove: fieldName,
	})
}

// UpdateRunwayClearance moves a strip from DEPART to RWY_DEP (if applicable) and sets runway_cleared = true.
// It also auto-confirms (runway_confirmed = true) if no other confirmed strips exist in the session.
func (r *stripRepository) UpdateRunwayClearance(ctx context.Context, session int32, callsign string) (int64, error) {
	return r.queries.UpdateRunwayClearance(ctx, database.UpdateRunwayClearanceParams{
		Callsign: callsign,
		Session:  session,
	})
}

// UpdateRunwayConfirmation marks a strip as runway-confirmed (green indicator).
func (r *stripRepository) UpdateRunwayConfirmation(ctx context.Context, session int32, callsign string) (int64, error) {
	return r.queries.UpdateRunwayConfirmation(ctx, database.UpdateRunwayConfirmationParams{
		Callsign: callsign,
		Session:  session,
	})
}

// UpdateArrivalRunwayConfirmation serializes arrivals within a session so only
// one RWY ARR strip can be green, even when confirmations reach different
// backend processes at the same time.
func (r *stripRepository) UpdateArrivalRunwayConfirmation(ctx context.Context, session int32, callsign string) (int64, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var lockedSession int32
	if err := tx.QueryRow(ctx, `SELECT id FROM sessions WHERE id = $1 FOR UPDATE`, session).Scan(&lockedSession); err != nil {
		return 0, err
	}

	var anotherConfirmed bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM strips
			WHERE session = $1 AND callsign <> $2 AND bay = 'RWY_ARR'
			  AND runway_cleared AND runway_confirmed
		)`, session, callsign).Scan(&anotherConfirmed); err != nil {
		return 0, err
	}
	if anotherConfirmed {
		if err := tx.Commit(ctx); err != nil {
			return 0, err
		}
		return 0, nil
	}

	tag, err := tx.Exec(ctx, `
		UPDATE strips
		SET runway_confirmed = true, runway_cleared = true, version = version + 1
		WHERE session = $1 AND callsign = $2 AND bay = 'RWY_ARR'`, session, callsign)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// ResetRunwayClearance clears runway_cleared back to false (e.g. when a strip is moved backward from rwy-dep).
func (r *stripRepository) ResetRunwayClearance(ctx context.Context, session int32, callsign string) (int64, error) {
	return r.queries.ResetRunwayClearance(ctx, database.ResetRunwayClearanceParams{
		Callsign: callsign,
		Session:  session,
	})
}

func (r *stripRepository) SetRwyArrRunwayStatusOnEntry(ctx context.Context, session int32, callsign string) (int64, error) {
	return r.queries.SetRwyArrRunwayStatusOnEntry(ctx, database.SetRwyArrRunwayStatusOnEntryParams{
		Callsign: callsign,
		Session:  session,
	})
}

// SetValidationStatus persists a new validation status for a strip, generating a fresh
// activation key to prevent stale acks. status must not be nil.
func (r *stripRepository) SetValidationStatus(ctx context.Context, session int32, callsign string, status *models.ValidationStatus) error {
	if status == nil {
		return errors.New("SetValidationStatus: status must not be nil; use ClearValidationStatus to remove")
	}
	data, err := marshalValidationStatus(status)
	if err != nil {
		return err
	}
	return r.queries.SetValidationStatus(ctx, session, callsign, data)
}

// CompareAndSetStandValidation serializes a warning write with stand changes
// and checks the strip state observed by the publication.
func (r *stripRepository) CompareAndSetStandValidation(ctx context.Context, session int32, callsign string, update models.StandValidationUpdate) (bool, error) {
	starter, ok := r.db.(interface {
		Begin(context.Context) (pgx.Tx, error)
	})
	if !ok {
		return false, errors.New("stand validation requires a transaction")
	}
	tx, err := starter.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var lockedSession int32
	err = tx.QueryRow(ctx, "SELECT id FROM sessions WHERE id = $1 FOR UPDATE", session).Scan(&lockedSession)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var owner *string
	var payload []byte
	err = tx.QueryRow(ctx, "SELECT owner, validation_status FROM strips WHERE session = $1 AND callsign = $2 FOR UPDATE", session, callsign).Scan(&owner, &payload)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	current, err := unmarshalValidationStatus(payload)
	if err != nil {
		return false, err
	}
	if !reflect.DeepEqual(owner, update.Owner) || !matchesValidationObservation(current, update.Previous) {
		return false, nil
	}
	matches, err := lockStandValidationAssignments(ctx, tx, session, callsign, update.Assignments)
	if err != nil {
		return false, err
	}
	if !matches {
		return false, nil
	}

	queries := r.queries.WithTx(tx)
	if update.Next == nil {
		err = queries.ClearValidationStatus(ctx, session, callsign)
	} else {
		next := *update.Next
		if current != nil && next.ActivationKey == current.ActivationKey {
			next.Active = current.Active
		}
		payload, err = marshalValidationStatus(&next)
		if err == nil {
			err = queries.SetValidationStatus(ctx, session, callsign, payload)
		}
	}
	if err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func lockStandValidationAssignments(ctx context.Context, tx pgx.Tx, session int32, callsign string, expected models.StandValidationAssignments) (bool, error) {
	if expected.Session == nil {
		// Removal publications only depend on the state of the removed callsign.
		var revision models.StandAssignmentRevision
		err := tx.QueryRow(ctx, "SELECT id, version FROM stand_assignments WHERE session_id = $1 AND callsign = $2 FOR SHARE", session, callsign).Scan(&revision.ID, &revision.Version)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return false, err
		}
		return revision == expected.Target, nil
	}
	// The session lock serializes allocation, and the row locks also protect
	// assignment metadata updates that only lock the assignment itself.
	rows, err := tx.Query(ctx, `
SELECT callsign, id, version FROM stand_assignments
WHERE session_id = $1 ORDER BY callsign FOR SHARE`, session)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	var target models.StandAssignmentRevision
	count := 0
	for rows.Next() {
		var name string
		var revision models.StandAssignmentRevision
		if err := rows.Scan(&name, &revision.ID, &revision.Version); err != nil {
			return false, err
		}
		if version, ok := expected.Session[revision.ID]; !ok || version != revision.Version {
			return false, nil
		}
		if name == callsign {
			target = revision
		}
		count++
	}
	return count == len(expected.Session) && target == expected.Target, rows.Err()
}

func matchesValidationObservation(current, previous *models.ValidationStatus) bool {
	if current == nil || previous == nil {
		return current == previous
	}
	// Acknowledgement changes only visibility. A version-only refresh carries
	// the acknowledgement from the locked row forward.
	status := *previous
	status.Active = current.Active
	return reflect.DeepEqual(current, &status)
}

// AcknowledgeValidationStatus sets active=false for the strip's validation status using a
// conditional SQL update that checks the activation and current ownership.
func (r *stripRepository) AcknowledgeValidationStatus(ctx context.Context, session int32, callsign string, activationKey, requestingPosition string) (int64, error) {
	return r.queries.AcknowledgeValidationStatus(ctx, session, callsign, activationKey, requestingPosition)
}

// ClearValidationStatus removes the validation status from the strip.
func (r *stripRepository) ClearValidationStatus(ctx context.Context, session int32, callsign string) error {
	return r.queries.ClearValidationStatus(ctx, session, callsign)
}

// UpdateAircraftPositionAndAppendBay reserves the end position while holding the
// session row lock. Both the sequence and surveillance write commit together.
func (r *stripRepository) UpdateAircraftPositionAndAppendBay(ctx context.Context, session int32, callsign string, lat, lon *float64, alt *int32, bay string, version, spacing int32) (int64, int32, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT id FROM sessions WHERE id=$1 FOR UPDATE", session); err != nil {
		return 0, 0, err
	}
	q := r.queries.WithTx(tx)
	sequence, err := q.GetMaxSequenceInBayUnified(ctx, database.GetMaxSequenceInBayUnifiedParams{Session: session, Bay: bay})
	if err != nil {
		return 0, 0, err
	}
	sequence += spacing
	n, err := q.UpdateStripAircraftPositionAndBay(ctx, database.UpdateStripAircraftPositionAndBayParams{Session: session, Callsign: callsign, PositionLatitude: lat, PositionLongitude: lon, PositionAltitude: alt, Bay: bay, Sequence: sequence, Version: version})
	if err != nil {
		return 0, 0, err
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, 0, err
	}
	return n, sequence, nil
}

func (r *stripRepository) AppendToBay(ctx context.Context, session int32, callsign, bay string, spacing int32) (int32, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT id FROM sessions WHERE id=$1 FOR UPDATE", session); err != nil {
		return 0, err
	}
	q := r.queries.WithTx(tx)
	sequence, err := q.GetMaxSequenceInBayUnified(ctx, database.GetMaxSequenceInBayUnifiedParams{Session: session, Bay: bay})
	if err != nil {
		return 0, err
	}
	sequence += spacing
	n, err := q.UpdateStripBayAndSequence(ctx, database.UpdateStripBayAndSequenceParams{Session: session, Callsign: callsign, Bay: bay, Sequence: sequence})
	if err != nil {
		return 0, err
	}
	if n != 1 {
		return 0, pgx.ErrNoRows
	}
	return sequence, tx.Commit(ctx)
}

// PersistAtEndOfBay keeps full-strip creation/restart append operations under
// the same lock as dedicated positions and frontend moves.
func (r *stripRepository) PersistAtEndOfBay(ctx context.Context, strip *models.Strip, create bool, spacing int32) error {
	return r.persistInBay(ctx, strip, create, func(q *database.Queries, tx pgx.Tx) (int32, error) {
		seq, err := q.GetMaxSequenceInBayUnified(ctx, database.GetMaxSequenceInBayUnifiedParams{Session: strip.Session, Bay: strip.Bay})
		return seq + spacing, err
	})
}

// PersistAtTopOfBay is PersistAtEndOfBay for a strip that enters above every
// strip already in its bay.
func (r *stripRepository) PersistAtTopOfBay(ctx context.Context, strip *models.Strip, create bool, spacing int32) error {
	return r.persistInBay(ctx, strip, create, func(_ *database.Queries, tx pgx.Tx) (int32, error) {
		return topSequenceInBay(ctx, tx, strip.Session, strip.Bay, spacing)
	})
}

// topSequenceInBay returns a sequence above every strip and tactical strip in
// bay. The caller must hold the session row lock.
func topSequenceInBay(ctx context.Context, tx pgx.Tx, session int32, bay string, spacing int32) (int32, error) {
	var seq int32
	err := tx.QueryRow(ctx, `SELECT COALESCE(MIN(seq) - $3, $3)::INTEGER FROM (
	SELECT sequence AS seq FROM strips WHERE session = $1 AND bay = $2::TEXT
	UNION ALL
	SELECT sequence AS seq FROM tactical_strips WHERE session_id = $1 AND bay = $2::TEXT
) combined`, session, bay, spacing).Scan(&seq)
	return seq, err
}

func (r *stripRepository) persistInBay(ctx context.Context, strip *models.Strip, create bool, sequence func(*database.Queries, pgx.Tx) (int32, error)) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT id FROM sessions WHERE id=$1 FOR UPDATE", strip.Session); err != nil {
		return err
	}
	q := r.queries.WithTx(tx)
	seq, err := sequence(q, tx)
	if err != nil {
		return err
	}
	updated := *strip
	updated.Sequence = &seq
	bound := &stripRepository{queries: q}
	if create {
		err = bound.Create(ctx, &updated)
	} else {
		var n int64
		n, err = bound.Update(ctx, &updated)
		if err == nil && n != 1 {
			err = errors.Join(&pgconn.PgError{Code: "40001", Message: "strip append version conflict"}, pgx.ErrNoRows)
		}
	}
	if err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	*strip = updated
	return nil
}

func (r *stripRepository) UpdateRunwayClearanceAtEndOfBay(ctx context.Context, session int32, callsign string, spacing int32) (int64, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT id FROM sessions WHERE id=$1 FOR UPDATE", session); err != nil {
		return 0, err
	}
	q := r.queries.WithTx(tx)
	before, err := q.GetStrip(ctx, database.GetStripParams{Session: session, Callsign: callsign})
	if err != nil {
		return 0, err
	}
	n, err := q.UpdateRunwayClearance(ctx, database.UpdateRunwayClearanceParams{Session: session, Callsign: callsign})
	if err != nil {
		return 0, err
	}
	bay := before.Bay
	switch bay {
	case "TAXI_LWR":
		bay = "DEPART"
	case "FINAL":
		bay = "RWY_ARR"
	}
	if bay != before.Bay {
		seq, err := q.GetMaxSequenceInBayUnified(ctx, database.GetMaxSequenceInBayUnifiedParams{Session: session, Bay: bay})
		if err != nil {
			return 0, err
		}
		if _, err = q.UpdateStripBayAndSequence(ctx, database.UpdateStripBayAndSequenceParams{Session: session, Callsign: callsign, Bay: bay, Sequence: seq + spacing}); err != nil {
			return 0, err
		}
	}
	return n, tx.Commit(ctx)
}

func (r *stripRepository) UpdateFsScratchPad(ctx context.Context, session int32, callsign, text string) (int64, error) {
	return r.queries.UpdateStripFsScratchPad(ctx, database.UpdateStripFsScratchPadParams{Session: session, Callsign: callsign, Text: text})
}
