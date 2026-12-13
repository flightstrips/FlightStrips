-- name: InsertStrip :one
INSERT INTO strips (version, callsign, session, origin, destination, alternative, route, remarks, assigned_squawk,
                     squawk, sid, star, cleared_altitude, heading, aircraft_type, runway, requested_altitude, capabilities,
                     communication_type, aircraft_category, stand, sequence, state, cleared, owner, bay,
                     position_latitude, position_longitude, position_altitude, cdm_data, next_owners, previous_owners,
                     registration, tracking_controller, engine_type, spoken_callsign, has_fp, start_req,
                     vatsim_cid, vatsim_revision, vatsim_seen_at, euroscope_seen_at,
                     hold, hold_type, hold_eat, next_display_label, next_display_frequency, flight_rules, board_state, is_manual, flight_plan_eet)
VALUES (
    1,
    sqlc.arg(callsign),
    sqlc.arg(session),
    sqlc.arg(origin),
    sqlc.arg(destination),
    sqlc.arg(alternative),
    sqlc.arg(route),
    sqlc.arg(remarks),
    sqlc.arg(assigned_squawk),
    sqlc.arg(squawk),
    sqlc.arg(sid),
    sqlc.arg(star),
    sqlc.arg(cleared_altitude),
    sqlc.arg(heading),
    sqlc.arg(aircraft_type),
    sqlc.arg(runway),
    sqlc.arg(requested_altitude),
    sqlc.arg(capabilities),
    sqlc.arg(communication_type),
    sqlc.arg(aircraft_category),
    sqlc.arg(stand),
    sqlc.arg(sequence),
    sqlc.arg(state),
    sqlc.arg(cleared),
    sqlc.arg(owner),
    sqlc.arg(bay),
    sqlc.arg(position_latitude),
    sqlc.arg(position_longitude),
    sqlc.arg(position_altitude),
    sqlc.arg(cdm_data),
    sqlc.arg(next_owners)::jsonb,
    sqlc.arg(previous_owners)::jsonb,
    sqlc.arg(registration),
    sqlc.arg(tracking_controller),
    sqlc.arg(engine_type),
    sqlc.arg(spoken_callsign),
    sqlc.arg(has_fp),
    sqlc.arg(start_req),
    sqlc.arg(vatsim_cid),
    sqlc.arg(vatsim_revision),
    sqlc.arg(vatsim_seen_at),
    sqlc.arg(euroscope_seen_at),
    sqlc.arg(hold),
    sqlc.arg(hold_type),
    sqlc.arg(hold_eat),
    sqlc.narg(next_display_label),
    sqlc.narg(next_display_frequency),
    sqlc.arg(flight_rules),
    sqlc.narg(board_state),
    sqlc.arg(is_manual),
    sqlc.arg(flight_plan_eet)
)
RETURNING id, version;

-- name: UpdateStrip :one
WITH clearance_authority AS (
    SELECT s.id AS strip_id,
           sqlc.narg(sync_version)::integer IS NOT NULL AND s.version <> sqlc.narg(sync_version)::integer AS newer_version,
           s.dedicated_cfl_version > sqlc.narg(sync_version)::integer AS newer_dedicated_cfl,
           ROW(s.cleared_altitude, s.hold, s.hold_type, s.hold_eat)
               IS DISTINCT FROM ROW(sqlc.narg(sync_cleared_altitude)::integer, sqlc.narg(sync_hold)::text,
                                    sqlc.narg(sync_hold_type)::text, sqlc.narg(sync_hold_eat)::text) AS different_clearance,
           sqlc.narg(sync_sender)::text IS NOT NULL AND (sqlc.narg(sync_sender)::text = '' OR
               lower(btrim(s.tracking_controller)) <> lower(sqlc.narg(sync_sender)::text)) AS non_tracking
    FROM strips AS s
    WHERE s.callsign = sqlc.arg(callsign) AND s.session = sqlc.arg(session)
      AND (sqlc.narg(sync_strip_id)::integer IS NULL OR s.id = sqlc.narg(sync_strip_id)::integer)
    FOR UPDATE
)
UPDATE strips
SET version = strips.version + 1,
    origin = sqlc.arg(origin),
    destination = sqlc.arg(destination),
    alternative = sqlc.arg(alternative),
    route = sqlc.arg(route),
    remarks = sqlc.arg(remarks),
    assigned_squawk = sqlc.arg(assigned_squawk),
    squawk = sqlc.arg(squawk),
    sid = sqlc.arg(sid),
    star = sqlc.arg(star),
    cleared_altitude = CASE WHEN sqlc.arg(sync_restart)::boolean THEN sqlc.narg(cleared_altitude)::integer
                           WHEN newer_dedicated_cfl OR (newer_version AND different_clearance) OR
                                 (non_tracking AND btrim(strips.tracking_controller) <> '' AND (newer_version OR btrim(strips.hold) <> ''))
                            THEN strips.cleared_altitude ELSE sqlc.narg(cleared_altitude)::integer END,
    heading = sqlc.arg(heading),
    aircraft_type = sqlc.arg(aircraft_type),
    runway = sqlc.arg(runway),
    requested_altitude = sqlc.arg(requested_altitude),
    capabilities = sqlc.arg(capabilities),
    communication_type = sqlc.arg(communication_type),
    aircraft_category = sqlc.arg(aircraft_category),
    stand = sqlc.arg(stand),
    sequence = sqlc.arg(sequence),
    state = sqlc.arg(state),
    cleared = sqlc.arg(cleared),
    owner = sqlc.narg(owner)::varchar,
    next_controller_sector = CASE WHEN owner IS DISTINCT FROM sqlc.narg(owner)::varchar THEN NULL ELSE next_controller_sector END,
    bay = sqlc.arg(bay),
    position_latitude = sqlc.arg(position_latitude),
    position_longitude = sqlc.arg(position_longitude),
    position_altitude = sqlc.arg(position_altitude),
    cdm_data = sqlc.arg(cdm_data),
    next_owners = sqlc.arg(next_owners)::jsonb,
    previous_owners = sqlc.arg(previous_owners)::jsonb,
    release_point = sqlc.arg(release_point),
    marked = sqlc.arg(marked),
    registration = sqlc.arg(registration),
    tracking_controller = sqlc.arg(tracking_controller),
    spoken_callsign = sqlc.arg(spoken_callsign),
    runway_cleared = sqlc.arg(runway_cleared),
    runway_confirmed = sqlc.arg(runway_confirmed),
    engine_type = sqlc.arg(engine_type),
    unexpected_change_fields = COALESCE(sqlc.arg(unexpected_change_fields)::text[], '{}'::text[]),
    controller_modified_fields = COALESCE(sqlc.arg(controller_modified_fields)::text[], '{}'::text[]),
    is_manual = sqlc.arg(is_manual),
    persons_on_board = sqlc.arg(persons_on_board),
    fpl_type = sqlc.arg(fpl_type),
    language = sqlc.arg(language),
    has_fp = sqlc.arg(has_fp),
    flight_rules = sqlc.arg(flight_rules),
    flight_plan_eet = sqlc.arg(flight_plan_eet),
    pdc_data = sqlc.arg(pdc_data),
    validation_status = sqlc.arg(validation_status),
    start_req = sqlc.arg(start_req),
    vatsim_cid = sqlc.arg(vatsim_cid),
    vatsim_revision = sqlc.arg(vatsim_revision),
    vatsim_seen_at = sqlc.arg(vatsim_seen_at),
    euroscope_seen_at = sqlc.arg(euroscope_seen_at),
    hold = CASE WHEN (newer_version AND different_clearance) OR non_tracking THEN strips.hold ELSE sqlc.arg(hold)::text END,
    hold_type = CASE WHEN (newer_version AND different_clearance) OR non_tracking THEN strips.hold_type ELSE sqlc.arg(hold_type)::text END,
    hold_eat = CASE WHEN (newer_version AND different_clearance) OR non_tracking THEN strips.hold_eat ELSE sqlc.arg(hold_eat)::text END,
    next_display_label = sqlc.narg(next_display_label),
    next_display_frequency = sqlc.narg(next_display_frequency)
FROM clearance_authority
WHERE strips.id = clearance_authority.strip_id
RETURNING strips.id, strips.version, strips.cleared_altitude, strips.hold, strips.hold_type, strips.hold_eat;

-- name: MarkStripEuroscopeSeen :exec
UPDATE strips
SET euroscope_seen_at = NOW()
WHERE callsign = $1 AND session = $2;

-- name: ClearStripEuroscopeSeen :exec
UPDATE strips
SET euroscope_seen_at = NULL
WHERE callsign = $1 AND session = $2;

-- name: UpdateStripArrivalETA :execrows
UPDATE strips
SET
    version = version + 1,
    arrival_eta = sqlc.arg(arrival_eta)
WHERE callsign = sqlc.arg(callsign) AND session = sqlc.arg(session);

-- name: ClearStripArrivalETA :execrows
UPDATE strips
SET
    version = version + 1,
    arrival_eta = NULL
WHERE callsign = sqlc.arg(callsign) AND session = sqlc.arg(session);

-- name: UpdateStripFallbackArrivalETA :execrows
UPDATE strips
SET
    version = version + 1,
    arrival_eta = sqlc.narg(arrival_eta)
WHERE callsign = sqlc.arg(callsign) AND session = sqlc.arg(session)
    AND (sqlc.narg(arrival_eta)::jsonb IS NOT NULL OR arrival_eta->>'source' = sqlc.arg(aman_source)::text)
    AND NOT COALESCE(
        arrival_eta->>'source' = sqlc.arg(aman_source)::text
        AND (arrival_eta->>'time')::timestamptz <> TIMESTAMPTZ '0001-01-01 00:00:00+00'
        AND (arrival_eta->>'calculated_at')::timestamptz >= sqlc.arg(fresh_since)::timestamptz,
        false
    );

-- name: UpdateStripVatsimSource :execrows
UPDATE strips
SET
    version = version + 1,
    vatsim_cid = sqlc.arg(vatsim_cid),
    vatsim_revision = sqlc.arg(vatsim_revision),
    vatsim_seen_at = sqlc.arg(vatsim_seen_at),
    flight_plan_eet = CASE WHEN sqlc.arg(flight_plan_eet)::text <> '' AND (euroscope_seen_at IS NULL OR euroscope_seen_at <= sqlc.arg(vatsim_seen_at)) THEN sqlc.arg(flight_plan_eet) ELSE flight_plan_eet END,
    flight_rules = CASE WHEN sqlc.arg(flight_rules)::text <> '' AND NOT ('flight_rules' = ANY(controller_modified_fields)) AND (flight_rules = '' OR euroscope_seen_at IS NULL OR euroscope_seen_at <= sqlc.arg(vatsim_seen_at)) THEN sqlc.arg(flight_rules) ELSE flight_rules END,
    origin = CASE WHEN NOT ('origin' = ANY(controller_modified_fields)) AND (euroscope_seen_at IS NULL OR euroscope_seen_at <= sqlc.arg(vatsim_seen_at)) THEN sqlc.arg(origin) ELSE origin END,
    destination = CASE WHEN NOT ('destination' = ANY(controller_modified_fields)) AND (euroscope_seen_at IS NULL OR euroscope_seen_at <= sqlc.arg(vatsim_seen_at)) THEN sqlc.arg(destination) ELSE destination END,
    alternative = CASE WHEN NOT ('alternative' = ANY(controller_modified_fields)) AND (euroscope_seen_at IS NULL OR euroscope_seen_at <= sqlc.arg(vatsim_seen_at)) THEN sqlc.arg(alternative) ELSE alternative END,
    route = CASE WHEN NOT ('route' = ANY(controller_modified_fields)) AND (euroscope_seen_at IS NULL OR euroscope_seen_at <= sqlc.arg(vatsim_seen_at)) THEN sqlc.arg(route) ELSE route END,
    remarks = CASE WHEN NOT ('remarks' = ANY(controller_modified_fields)) AND (euroscope_seen_at IS NULL OR euroscope_seen_at <= sqlc.arg(vatsim_seen_at)) THEN sqlc.arg(remarks) ELSE remarks END,
    assigned_squawk = CASE WHEN NOT ('assigned_squawk' = ANY(controller_modified_fields)) AND (euroscope_seen_at IS NULL OR euroscope_seen_at <= sqlc.arg(vatsim_seen_at)) THEN sqlc.arg(assigned_squawk) ELSE assigned_squawk END,
    aircraft_type = CASE WHEN NOT ('aircraft_type' = ANY(controller_modified_fields)) AND (euroscope_seen_at IS NULL OR euroscope_seen_at <= sqlc.arg(vatsim_seen_at)) THEN sqlc.arg(aircraft_type) ELSE aircraft_type END,
    position_latitude = CASE WHEN sqlc.arg(online)::boolean AND NOT ('position_latitude' = ANY(controller_modified_fields)) AND (euroscope_seen_at IS NULL OR euroscope_seen_at <= sqlc.arg(vatsim_seen_at)) THEN sqlc.arg(position_latitude) ELSE position_latitude END,
    position_longitude = CASE WHEN sqlc.arg(online)::boolean AND NOT ('position_longitude' = ANY(controller_modified_fields)) AND (euroscope_seen_at IS NULL OR euroscope_seen_at <= sqlc.arg(vatsim_seen_at)) THEN sqlc.arg(position_longitude) ELSE position_longitude END,
    position_altitude = CASE WHEN sqlc.arg(online)::boolean AND NOT ('position_altitude' = ANY(controller_modified_fields)) AND (euroscope_seen_at IS NULL OR euroscope_seen_at <= sqlc.arg(vatsim_seen_at)) THEN sqlc.arg(position_altitude) ELSE position_altitude END
WHERE callsign = sqlc.arg(callsign) AND session = sqlc.arg(session);


-- name: GetStrip :one
SELECT *
FROM strips
WHERE callsign = $1 AND session = $2;

-- name: LockStrip :one
SELECT *
FROM strips
WHERE callsign = $1 AND session = $2
FOR UPDATE;

-- name: ListStrips :many
SELECT *
FROM strips
WHERE session = $1
ORDER BY callsign;

-- name: UpdateStripSquawkByID :execrows
UPDATE strips
SET squawk  = $1,
    version = version + 1
WHERE callsign = $2 AND session = $3 AND (version = sqlc.narg('version') OR sqlc.narg('version') IS NULL);

-- name: UpdateStripAssignedSquawkByID :execrows
UPDATE strips
SET assigned_squawk = $1,
    version         = version + 1
WHERE callsign = $2 AND session = $3 AND (version = sqlc.narg('version') OR sqlc.narg('version') IS NULL);

-- name: UpdateStripClearedAltitudeByID :execrows
UPDATE strips
SET cleared_altitude = $1,
    dedicated_cfl_version = version + 1,
    version          = version + 1
WHERE callsign = $2 AND session = $3 AND (version = sqlc.narg('version') OR sqlc.narg('version') IS NULL);

-- name: UpdateStripRequestedAltitudeByID :execrows
UPDATE strips
SET requested_altitude = $1,
    version            = version + 1
WHERE callsign = $2 AND session = $3 AND (version = sqlc.narg('version') OR sqlc.narg('version') IS NULL);

-- name: UpdateStripCommunicationTypeByID :execrows
UPDATE strips
SET communication_type = $1,
    version            = version + 1
WHERE callsign = $2 AND session = $3 AND (version = sqlc.narg('version') OR sqlc.narg('version') IS NULL);

-- name: UpdateStripGroundStateByID :execrows
UPDATE strips
SET state   = $1,
    bay     = $2,
    version = version + 1
WHERE callsign = $3 AND session = $4 AND (version = sqlc.narg('version') OR sqlc.narg('version') IS NULL);

-- name: UpdateStripClearedFlagByID :execrows
UPDATE strips
SET cleared = $1,
    bay     = $2,
    version = version + 1
WHERE callsign = $3 AND session = $4 AND (version = sqlc.narg('version') OR sqlc.narg('version') IS NULL);

-- name: UpdateStripAircraftPositionByID :execrows
UPDATE strips
SET position_latitude  = $1,
    position_longitude = $2,
    position_altitude  = $3,
    bay                = $4
WHERE callsign = $5 AND session = $6 AND (version = sqlc.narg('version') OR sqlc.narg('version') IS NULL);

-- name: UpdateStripAircraftPositionAndBay :execrows
UPDATE strips
SET position_latitude  = sqlc.arg(position_latitude),
    euroscope_seen_at = NOW(),
    position_longitude = sqlc.arg(position_longitude),
    position_altitude  = sqlc.arg(position_altitude),
    sequence           = CASE
        WHEN bay IS DISTINCT FROM sqlc.arg(bay) THEN sqlc.arg(sequence)::INT
        ELSE sequence
    END,
    version            = CASE
        WHEN bay IS DISTINCT FROM sqlc.arg(bay) THEN version + 1
        ELSE version
    END,
    bay                = sqlc.arg(bay)
WHERE callsign = sqlc.arg(callsign)
  AND session = sqlc.arg(session)
  AND version = sqlc.arg(version);

-- name: UpdateStripBayByID :execrows
UPDATE strips
SET bay     = $1,
    version = version + 1
WHERE callsign = $2 AND session = $3 AND (version = sqlc.narg('version') OR sqlc.narg('version') IS NULL);

-- name: UpdateStripHeadingByID :execrows
UPDATE strips
SET heading = $1,
    version = version + 1
WHERE callsign = $2 AND session = $3 AND (version = sqlc.narg('version') OR sqlc.narg('version') IS NULL);

-- name: UpdateStripStandByID :execrows
UPDATE strips
SET stand   = $1,
    version = version + 1
WHERE callsign = $2 AND session = $3
  AND (stand IS DISTINCT FROM $1)
  AND (version = sqlc.narg('version') OR sqlc.narg('version') IS NULL);

-- name: UpdateStripHoldByID :execrows
UPDATE strips
SET hold      = $1,
    hold_type = $2,
    hold_eat  = $3,
    version   = version + 1
WHERE callsign = $4 AND session = $5
  AND (hold IS DISTINCT FROM $1 OR hold_type IS DISTINCT FROM $2 OR hold_eat IS DISTINCT FROM $3)
  AND (version = sqlc.narg('version') OR sqlc.narg('version') IS NULL);

-- name: UpdateStripRunwayByID :execrows
UPDATE strips
SET runway  = $1,
    version = version + 1
WHERE callsign = $2 AND session = $3 AND (version = sqlc.narg('version') OR sqlc.narg('version') IS NULL);

-- name: RemoveStripByID :exec
DELETE
FROM strips
WHERE callsign = $1 AND session = $2;

-- name: ListStripsByOrigin :many
SELECT *
FROM strips
WHERE origin = $1 AND session = $2
ORDER BY callsign;

-- name: SetStripOwner :execrows
UPDATE strips
SET owner   = sqlc.narg(owner)::varchar,
    next_controller_sector = CASE WHEN owner IS DISTINCT FROM sqlc.narg(owner)::varchar THEN NULL ELSE next_controller_sector END,
    version = version + 1
WHERE callsign = sqlc.arg(callsign) AND session = sqlc.arg(session) AND version = sqlc.arg(version);

-- name: SetRouteState :exec
UPDATE strips
SET next_owners = sqlc.arg(next_owners)::jsonb,
    route_sectors = sqlc.arg(route_sectors)::jsonb,
    next_display_label = sqlc.narg(next_display_label),
    next_display_frequency = sqlc.narg(next_display_frequency)
WHERE session = sqlc.arg(session) AND callsign = sqlc.arg(callsign);

-- name: SetNextControllerSelection :execrows
UPDATE strips
SET next_controller_sector = sqlc.arg(sector),
    next_owners = sqlc.arg(next_owners)::jsonb,
    next_display_label = sqlc.narg(next_display_label),
    next_display_frequency = sqlc.narg(next_display_frequency)
WHERE strips.session = sqlc.arg(session) AND strips.callsign = sqlc.arg(callsign)
  AND strips.owner = sqlc.arg(owner)
  AND NOT EXISTS (SELECT 1 FROM coordinations WHERE coordinations.strip_id = strips.id AND coordinations.session = strips.session);

-- name: SetNextAndPreviousOwners :exec
UPDATE strips
SET next_owners = sqlc.arg(next_owners)::jsonb,
    previous_owners = sqlc.arg(previous_owners)::jsonb,
    next_display_label = NULL,
    next_display_frequency = NULL
WHERE session = sqlc.arg(session) AND callsign = sqlc.arg(callsign);

-- name: UpdateStripSequence :execrows
UPDATE strips
SET sequence = sqlc.arg(sequence)::INT,
    version  = version + 1
WHERE session = $1 AND callsign = $2;

-- name: UpdateStripSequenceBulk :exec
UPDATE strips AS s
SET sequence = u.new_sequence,
    version  = s.version + 1
FROM (SELECT unnest(sqlc.arg(callsigns)::TEXT[]) AS callsign, unnest(sqlc.arg(sequences)::INT[]) AS new_sequence) AS u
WHERE s.session = $1 AND s.callsign = u.callsign;

-- name: RecalculateStripSequences :exec
WITH row_numbers AS (
    SELECT s.id, (ROW_NUMBER() OVER (ORDER BY s.sequence, s.callsign)) * sqlc.arg(spacing)::INT AS new_sequence
    FROM strips as s
    WHERE s.session = $1 AND s.bay = sqlc.arg(bay)::TEXT
)
UPDATE strips
SET sequence = row_numbers.new_sequence,
    version  = strips.version + 1
FROM row_numbers
WHERE strips.id = row_numbers.id AND strips.session = $1;

-- name: ListStripSequences :many
SELECT callsign, sequence
FROM strips
WHERE session = $1 AND bay = sqlc.arg(bay)::TEXT
ORDER BY sequence, callsign;

-- name: GetSequence :one
SELECT sequence::INT
FROM strips
WHERE session = $1 AND callsign = $2 AND bay = sqlc.arg(bay)::TEXT
LIMIT 1;

-- name: GetMaxSequenceInBay :one
SELECT COALESCE(max(sequence), 0)::INTEGER AS max_sequence
FROM strips
WHERE session = $1 AND bay = sqlc.arg(bay)::TEXT;

-- name: GetMinSequenceInBay :one
SELECT COALESCE(min(sequence), 0)::INTEGER AS min_sequence
FROM strips
WHERE session = $1 AND bay = sqlc.arg(bay)::TEXT;

-- name: GetNextSequence :one
SELECT sequence::INT
FROM strips
WHERE session = $1 AND bay = sqlc.arg(bay)::TEXT AND sequence > sqlc.arg(sequence)::INT;

-- name: GetPrevSequence :one
SELECT sequence::INT
FROM strips
WHERE session = $1 AND bay = sqlc.arg(bay)::TEXT AND sequence < sqlc.arg(seq)::INT AND callsign != sqlc.arg(exclude_callsign)::TEXT
ORDER BY sequence DESC
LIMIT 1;

-- name: GetBay :one
SELECT bay
FROM strips
WHERE session = $1 AND callsign = $2;

-- name: SetPreviousOwners :exec
UPDATE strips
SET previous_owners = sqlc.arg(previous_owners)::jsonb
WHERE session = sqlc.arg(session) AND callsign = sqlc.arg(callsign);

-- name: SetCdmData :execrows
UPDATE strips SET cdm_data = $3 WHERE session = $1 AND callsign = $2;

-- name: SetPdcData :exec
UPDATE strips SET pdc_data = $3 WHERE session = $1 AND callsign = $2;

-- name: GetCdmData :many
SELECT callsign, cdm_data FROM strips WHERE session = $1;

-- name: GetCdmDataForCallsign :one
SELECT callsign, cdm_data FROM strips WHERE session = $1 and callsign = $2;

-- name: UpdateReleasePoint :execrows
UPDATE strips SET release_point = $3 WHERE session = $1 AND callsign = $2;

-- name: UpdateStripMarkedByID :execrows
UPDATE strips
SET marked  = $1,
    version = version + 1
WHERE callsign = $2 AND session = $3 AND (version = sqlc.narg('version') OR sqlc.narg('version') IS NULL);

-- name: UpdateStripStartReqByID :execrows
UPDATE strips
SET start_req = $1,
    version   = version + 1
WHERE callsign = $2 AND session = $3 AND (version = sqlc.narg('version') OR sqlc.narg('version') IS NULL);

-- name: UpdateStripRegistration :execrows
UPDATE strips
SET registration = $1,
    version      = version + 1
WHERE callsign = $2 AND session = $3;

-- name: UpdateRunwayClearance :execrows
UPDATE strips
SET bay            = CASE
                       WHEN bay = 'TAXI_LWR' THEN 'DEPART'
                       WHEN bay = 'FINAL'    THEN 'RWY_ARR'
                       ELSE bay
                     END,
    runway_cleared    = true,
    runway_confirmed  = NOT EXISTS (
                          SELECT 1
                          FROM strips AS s2
                          WHERE s2.session = $2
                            AND s2.callsign != $1
                            AND s2.runway_confirmed = true
                            AND s2.bay IN ('DEPART', 'RWY_ARR')
                            AND s2.runway = (SELECT s3.runway FROM strips s3 WHERE s3.callsign = $1 AND s3.session = $2)
                        ),
    version        = version + 1
WHERE callsign = $1 AND session = $2;

-- name: UpdateRunwayConfirmation :execrows
UPDATE strips
SET runway_confirmed = true,
    runway_cleared   = CASE WHEN bay = 'RWY_ARR' THEN true ELSE runway_cleared END,
    version          = version + 1
WHERE callsign = $1 AND session = $2;

-- name: ResetRunwayClearance :execrows
UPDATE strips
SET runway_cleared   = false,
    runway_confirmed = false,
    version          = version + 1
WHERE callsign = $1 AND session = $2;

-- name: SetRwyArrRunwayStatusOnEntry :execrows
UPDATE strips AS arriving
SET runway_cleared = true,
    runway_confirmed = NOT EXISTS (
      SELECT 1
      FROM strips AS other
      WHERE other.session = arriving.session
        AND other.callsign <> arriving.callsign
        AND other.bay = 'RWY_ARR'
    ) AND NOT EXISTS (
      SELECT 1
      FROM tactical_strips AS tactical
      WHERE tactical.session_id = arriving.session
        AND tactical.bay = 'RWY_ARR'
    ),
    version = version + 1
WHERE arriving.callsign = $1
  AND arriving.session = $2
  AND arriving.bay = 'RWY_ARR';

-- name: GetMaxSequenceInBayUnified :one
-- Returns the maximum sequence value across BOTH strips and tactical_strips for a bay.
SELECT COALESCE(MAX(seq), 0)::INTEGER AS max_sequence
FROM (
    SELECT sequence AS seq FROM strips          WHERE session = $1 AND bay = sqlc.arg(bay)::TEXT
    UNION ALL
    SELECT sequence AS seq FROM tactical_strips WHERE session_id = $1 AND bay = sqlc.arg(bay)::TEXT
) combined;

-- name: GetNextSequenceUnified :one
-- Returns the smallest sequence > prev across BOTH strips and tactical_strips in the bay.
-- Returns pgx.ErrNoRows if nothing exists above prev (append to bottom).
SELECT seq::INT AS next_sequence
FROM (
    SELECT sequence AS seq FROM strips          WHERE session = $1 AND bay = sqlc.arg(bay)::TEXT AND sequence > sqlc.arg(prev)::INT
    UNION ALL
    SELECT sequence AS seq FROM tactical_strips WHERE session_id = $1 AND bay = sqlc.arg(bay)::TEXT AND sequence > sqlc.arg(prev)::INT
) combined
ORDER BY seq
LIMIT 1;

-- name: GetPrevSequenceUnified :one
-- Returns the largest sequence < seq across BOTH strips and tactical_strips in the bay,
-- excluding a specific callsign from the strips table (the flight strip being moved).
-- Returns pgx.ErrNoRows if nothing exists below seq (strip is already at top).
SELECT seq::INT AS prev_sequence
FROM (
    SELECT sequence AS seq FROM strips          WHERE session = $1 AND bay = sqlc.arg(bay)::TEXT AND sequence < sqlc.arg(seq)::INT AND callsign != sqlc.arg(exclude_callsign)::TEXT
    UNION ALL
    SELECT sequence AS seq FROM tactical_strips WHERE session_id = $1 AND bay = sqlc.arg(bay)::TEXT AND sequence < sqlc.arg(seq)::INT
) combined
ORDER BY seq DESC
LIMIT 1;

-- name: UpdateTrackingController :execrows
UPDATE strips
SET tracking_controller = $1
WHERE callsign = $2 AND session = $3;

-- name: UpdateStripBayAndSequence :execrows
UPDATE strips
SET bay      = sqlc.arg(bay),
    sequence = sqlc.arg(sequence)::INT,
    version  = version + 1
WHERE session = $1 AND callsign = $2;

-- name: AppendUnexpectedChangeField :exec
UPDATE strips
SET unexpected_change_fields = array_append(unexpected_change_fields, $3)
WHERE session = $1 AND callsign = $2 AND NOT ($3 = ANY(unexpected_change_fields));

-- name: RemoveUnexpectedChangeField :exec
UPDATE strips
SET unexpected_change_fields = array_remove(unexpected_change_fields, $3)
WHERE session = $1 AND callsign = $2;

-- name: AppendControllerModifiedField :exec
UPDATE strips
SET controller_modified_fields = array_append(controller_modified_fields, $3)
WHERE session = $1 AND callsign = $2 AND NOT ($3 = ANY(controller_modified_fields));

-- name: GetPositionSnapshot :one
SELECT sqlc.embed(s),
    (SELECT to_jsonb(a) FROM stand_assignments a
     WHERE a.session_id = s.session AND a.callsign = s.callsign) AS assignment
FROM strips s
WHERE s.session = $1 AND s.callsign = $2;

-- name: UpdateStripFsScratchPad :execrows
UPDATE strips SET fs_scratch_pad = sqlc.arg(text), version = version + 1
WHERE session = sqlc.arg(session) AND callsign = sqlc.arg(callsign)
  AND fs_scratch_pad IS DISTINCT FROM sqlc.arg(text);

-- name: UpdateStripBoardState :execrows
UPDATE strips SET board_state = sqlc.arg(board_state), version = version + 1
WHERE session = sqlc.arg(session) AND id = sqlc.arg(id) AND version = sqlc.arg(version);
