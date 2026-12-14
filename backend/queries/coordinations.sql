-- name: CreateCoordination :one
INSERT INTO coordinations (session, strip_id, from_position, to_position, from_es, es_handover_cid, is_tag_request)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (session, strip_id) WHERE from_es DO UPDATE
-- Give the replacement a fresh ID so a delayed accept cannot consume it.
SET id = EXCLUDED.id,
    from_position = EXCLUDED.from_position,
    to_position = EXCLUDED.to_position,
    coordinated_at = EXCLUDED.coordinated_at,
    es_handover_cid = EXCLUDED.es_handover_cid,
    is_tag_request = EXCLUDED.is_tag_request
RETURNING *;

-- name: ListCoordinationsBySession :many
SELECT *
FROM coordinations
WHERE session = $1
ORDER BY coordinated_at DESC;

-- name: DeleteCoordinationByID :execrows
DELETE
FROM coordinations
WHERE id = $1;

-- name: GetCoordinationByStripID :one
SELECT *
FROM coordinations
WHERE session = $1 AND strip_id = $2;

-- name: GetCoordinationByStripCallsign :one
SELECT c.*
FROM coordinations c
         JOIN strips s ON s.id = c.strip_id
WHERE s.session = $1
  AND s.callsign = $2;
