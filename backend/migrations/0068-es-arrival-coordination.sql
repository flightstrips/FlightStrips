-- A new EuroScope arrival handoff supersedes the earlier tower target.
-- Leave FlightStrips transfers and tag requests independent.
LOCK TABLE coordinations IN SHARE ROW EXCLUSIVE MODE;

DELETE FROM coordinations
WHERE id IN (
    SELECT id FROM (
        SELECT id, row_number() OVER (
            PARTITION BY session, strip_id ORDER BY coordinated_at DESC, id DESC
        ) AS rn
        FROM coordinations
        WHERE from_es
    ) ranked
    WHERE rn > 1
);

CREATE UNIQUE INDEX idx_coordinations_es_arrival
    ON coordinations (session, strip_id) WHERE from_es;
