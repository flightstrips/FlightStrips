-- Uploaded historical radar logs must never inherit the operational journal.
ALTER TABLE controller_recordings
    ADD COLUMN source text NOT NULL DEFAULT 'plugin' CHECK (source IN ('plugin','upload')),
    ADD COLUMN import_digest bytea;
