-- Radar of older recordings is stored in a denser form (see radar_format.go).
-- The form is recognized from the content itself; this column only finds the
-- chunks still to be converted. raw_bytes stays the size of the reports as JSON.
-- The lock timeout keeps a deploy from queueing every reader behind a long
-- download; the migration can simply be run again.
SET LOCAL lock_timeout = '2s';
ALTER TABLE controller_recording_chunks ADD COLUMN packed boolean NOT NULL DEFAULT false;
