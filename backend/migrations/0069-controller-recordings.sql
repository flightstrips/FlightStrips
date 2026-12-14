-- Independent of ephemeral airport sessions: recordings survive controller logout,
-- session cleanup and process restarts. CID is always taken from a verified token.
CREATE TABLE controller_recordings (
    id uuid PRIMARY KEY,
    owner_cid text NOT NULL,
    name text NOT NULL,
    controller_callsign text NOT NULL,
    started_at bigint NOT NULL,
    captured_through bigint NOT NULL,
    ended_at bigint,
    interrupted boolean NOT NULL DEFAULT false,
    updated_at timestamptz NOT NULL DEFAULT now(),
    last_sequence bigint NOT NULL DEFAULT -1
);
CREATE INDEX controller_recordings_owner ON controller_recordings(owner_cid, started_at DESC, id);
CREATE TABLE controller_recording_batches (
    recording_id uuid NOT NULL REFERENCES controller_recordings(id) ON DELETE CASCADE,
    sequence bigint NOT NULL,
    digest bytea NOT NULL,
    PRIMARY KEY (recording_id, sequence)
);
CREATE TABLE controller_recording_events (
    id bigserial PRIMARY KEY,
    recording_id uuid NOT NULL REFERENCES controller_recordings(id) ON DELETE CASCADE,
    happened_at bigint NOT NULL,
    event_type text NOT NULL CHECK (event_type IN ('position','disconnect','activity')),
    callsign text,
    data jsonb NOT NULL
);
CREATE INDEX controller_recording_events_download ON controller_recording_events(recording_id, happened_at, id);

-- Journal accepted public changes even while the plugin's first/next upload is
-- delayed. Ownership comes from authenticated, online LIVE controller membership.
-- This also survives removal of the ephemeral airport session.
CREATE TABLE controller_activity_journal (
    id bigserial PRIMARY KEY,
    owner_cid text NOT NULL,
    controller_callsign text NOT NULL,
    happened_at bigint NOT NULL,
    data jsonb NOT NULL
);
CREATE INDEX controller_activity_journal_owner_time
    ON controller_activity_journal(owner_cid, controller_callsign, happened_at, id);
