-- Live playback reads a recording incrementally while it is written. Journal
-- ids and timestamps do not follow commit order: the archiver stamps activity
-- when it is published and writes it later, and several writers insert rows.
-- The writing transaction id lets a reader return only rows from transactions
-- older than its snapshot's xmin, all of which are finished, so a later read
-- never has to revisit rows it may have missed. Rows written before this
-- column existed are long committed and count as older than any reader.
--
-- The migration runs in one transaction, so ADD COLUMN's exclusive lock lasts
-- until the index is built. Both column changes only touch the catalog, and
-- the partial index skips every existing row (their xact is NULL), so the
-- lock is short however large the journal is.
ALTER TABLE controller_activity_journal ADD COLUMN xact xid8;
ALTER TABLE controller_activity_journal ALTER COLUMN xact SET DEFAULT pg_current_xact_id();
CREATE INDEX controller_activity_journal_owner_xact
    ON controller_activity_journal(owner_cid, controller_callsign, xact)
    WHERE xact IS NOT NULL;
