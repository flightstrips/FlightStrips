-- Whether a controller's own sessions are recorded. No row means they are.
-- changed_at is the server time of the last actual change: a session that began
-- before recording was turned back on is not saved, even if it arrives later.
CREATE TABLE controller_recording_settings (
    owner_cid text PRIMARY KEY,
    enabled boolean NOT NULL,
    changed_at timestamptz NOT NULL DEFAULT now()
);
