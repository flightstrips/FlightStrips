-- A busy three-hour session holds hundreds of thousands of radar reports. One
-- row per report costs more in tuple and index overhead than the report itself,
-- and values that small are never compressed by TOAST. Reports are therefore
-- compacted into zstd-compressed chunks; controller_recording_events keeps only
-- the short, not yet compacted tail of a recording.
CREATE TABLE controller_recording_chunks (
    recording_id uuid NOT NULL REFERENCES controller_recordings(id) ON DELETE CASCADE,
    chunk integer NOT NULL,
    first_at bigint NOT NULL,
    last_at bigint NOT NULL,
    event_count integer NOT NULL,
    raw_bytes integer NOT NULL,
    -- Distinct callsigns of position reports, so listings never decompress.
    callsigns text[] NOT NULL,
    events bytea NOT NULL,
    PRIMARY KEY (recording_id, chunk)
);
-- Already compressed: store out of line without a second pglz attempt.
ALTER TABLE controller_recording_chunks ALTER COLUMN events SET STORAGE EXTERNAL;
