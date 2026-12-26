-- An approval lasts until expires_at, which the owner chooses. An approval
-- without one gives no access. Approvals made before this existed end 7 days
-- after this migration runs.
ALTER TABLE controller_recording_access ADD COLUMN expires_at timestamptz;
UPDATE controller_recording_access SET expires_at = now() + interval '7 days' WHERE status = 'approved';
