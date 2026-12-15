-- A reviewer listed in RECORDING_REVIEWER_CIDS asks a controller for read
-- access to their recordings; the controller approves, declines or later
-- revokes it. Access also requires the reviewer to still be listed.
CREATE TABLE controller_recording_access (
    owner_cid text NOT NULL,
    reviewer_cid text NOT NULL,
    status text NOT NULL CHECK (status IN ('pending','approved','declined','revoked')),
    requested_at timestamptz NOT NULL DEFAULT now(),
    decided_at timestamptz,
    PRIMARY KEY (owner_cid, reviewer_cid),
    CHECK (owner_cid <> reviewer_cid)
);
CREATE INDEX controller_recording_access_reviewer ON controller_recording_access (reviewer_cid);
