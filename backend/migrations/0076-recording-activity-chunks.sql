-- The journal holds one full copy of every accepted change per controller
-- online, each compressed on its own. Settled activity moves into chunks that
-- hold each change once, with the controllers who may replay it, compressed
-- together. controller_activity_journal keeps only recent activity.
CREATE TABLE controller_activity_chunks (
    id bigserial PRIMARY KEY,
    -- Newest writing transaction among the journal rows moved here (see 0074).
    -- A live cursor older than this may still be owed one of them.
    max_xact xid8,
    event_count integer NOT NULL,
    raw_bytes integer NOT NULL,
    -- A deletion took a viewer out; the events still have to be rewritten.
    needs_scrub boolean NOT NULL DEFAULT false,
    events bytea NOT NULL
);
-- Already compressed: store out of line without a second pglz attempt.
ALTER TABLE controller_activity_chunks ALTER COLUMN events SET STORAGE EXTERNAL;
CREATE INDEX controller_activity_chunks_scrub ON controller_activity_chunks(id) WHERE needs_scrub;

-- Who may replay which part of a chunk. Events inside a chunk refer to viewer.
-- A deletion updates these rows at once; they decide what a reader may see.
CREATE TABLE controller_activity_chunk_viewers (
    chunk_id bigint NOT NULL REFERENCES controller_activity_chunks(id) ON DELETE CASCADE,
    viewer integer NOT NULL,
    owner_cid text NOT NULL,
    controller_callsign text NOT NULL,
    first_at bigint NOT NULL,
    last_at bigint NOT NULL,
    event_count integer NOT NULL,
    -- Each event's milliseconds after first_at, so a listing counts the events
    -- of a session that covers part of a chunk without decompressing it.
    offsets integer[] NOT NULL,
    PRIMARY KEY (chunk_id, viewer)
);
CREATE INDEX controller_activity_chunk_viewers_owner
    ON controller_activity_chunk_viewers(owner_cid, controller_callsign, last_at);
