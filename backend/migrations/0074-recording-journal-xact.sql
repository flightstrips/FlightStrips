-- Live playback reads a recording incrementally while it is written. Journal
-- ids and timestamps do not follow commit order: the archiver stamps activity
-- when it is published and writes it later, and several writers insert rows.
-- The writing transaction id lets a reader return only rows from transactions
-- older than its snapshot's xmin, all of which are finished, so a later read
-- never has to revisit rows it may have missed. Rows written before this
-- column existed are long committed and count as older than any reader.
--
-- Both statements only change the catalog: the column is nullable and the
-- default applies to new rows. They still need an ACCESS EXCLUSIVE lock, which
-- queues behind running reads such as a long download and blocks every journal
-- write while it waits. lock_timeout makes the deploy fail fast instead; run
-- the migration again when the table is quieter. Writes queued behind the
-- waiting lock still wait up to that long, and the archiver drops activity it
-- cannot write within 5 s, so the timeout stays well below that. The index is
-- built in 0075, so this lock is held only for the catalog change.
SET LOCAL lock_timeout = '2s';
ALTER TABLE controller_activity_journal ADD COLUMN xact xid8;
ALTER TABLE controller_activity_journal ALTER COLUMN xact SET DEFAULT pg_current_xact_id();
