-- Radio audio of plugin recordings, as the controller's computer uploads it.
-- Nothing else reads these tables, and both disappear with the recording.
CREATE TABLE controller_recording_audio (
    recording_id uuid NOT NULL REFERENCES controller_recordings(id) ON DELETE CASCADE,
    -- 'received' or 'transmitted'.
    stream text NOT NULL,
    started_at bigint NOT NULL,
    duration_ms integer NOT NULL,
    -- An Ogg Opus file.
    audio bytea NOT NULL,
    PRIMARY KEY (recording_id, stream, started_at)
);
-- Already compressed: store out of line without a second pglz attempt.
ALTER TABLE controller_recording_audio ALTER COLUMN audio SET STORAGE EXTERNAL;

-- Who was heard, or when the controller spoke. line is its place in the
-- computer's list, so that sending it again changes nothing.
CREATE TABLE controller_recording_transmissions (
    recording_id uuid NOT NULL REFERENCES controller_recordings(id) ON DELETE CASCADE,
    line integer NOT NULL,
    direction text NOT NULL,
    callsign text,
    frequencies bigint[] NOT NULL,
    started_at bigint NOT NULL,
    ended_at bigint NOT NULL,
    end_reason text NOT NULL,
    PRIMARY KEY (recording_id, line)
);
