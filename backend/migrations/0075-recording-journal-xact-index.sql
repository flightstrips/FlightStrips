-- Index for live reads of rows that committed late (see 0074). Live reads work
-- without it, only slower, so it is safe for 0074 to be live first.
--
-- The migration runner wraps every file in a transaction, so CONCURRENTLY is
-- not available. A plain CREATE INDEX takes a SHARE lock: journal reads and
-- downloads continue, but journal writes wait until the build ends. The build
-- reads every row to check the WHERE clause even though only rows written
-- after 0074 qualify, so it lasts as long as one scan of the table (about a
-- second for 4M rows on a warm cache). Activity the archiver cannot write
-- within its 5 s limit is dropped and logged, so deploy outside busy hours on
-- a large journal. lock_timeout only bounds the wait for the lock, not the
-- build; it stays well below the archiver's 5 s limit, because journal writes
-- queue behind the waiting lock request too.
SET LOCAL lock_timeout = '2s';
CREATE INDEX controller_activity_journal_owner_xact
    ON controller_activity_journal(owner_cid, controller_callsign, xact)
    WHERE xact IS NOT NULL;
