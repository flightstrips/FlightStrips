-- A deleted recording leaves a tombstone so a plugin that is still recording,
-- or recovers the session later, has its remaining batches accepted and
-- discarded instead of retrying forever or recreating the recording.
CREATE TABLE controller_recording_tombstones (
    id uuid PRIMARY KEY,
    owner_cid text NOT NULL,
    deleted_at timestamptz NOT NULL DEFAULT now()
);
