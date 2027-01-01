-- Sessions whose radar is still only on the controller's computer, because the
-- controller has not saved them. A row keeps the strip board activity of the
-- session until it is saved, discarded or expires.
CREATE TABLE controller_unsaved_sessions (
    id uuid PRIMARY KEY,
    owner_cid text NOT NULL,
    controller_callsign text NOT NULL,
    started_at bigint NOT NULL,
    captured_through bigint NOT NULL,
    ended_at bigint,
    save_requested_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX controller_unsaved_sessions_owner ON controller_unsaved_sessions(owner_cid, controller_callsign, started_at);

-- How far a session saved later was known to reach when its upload began. Until
-- the upload has caught up, its checkpoint says less.
ALTER TABLE controller_recordings ADD COLUMN registered_through bigint;
