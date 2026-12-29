-- Keep the optional local resolver and terminal settings on the same row
-- as their activation. Older writers advance revision without replacing
-- these fields, so a reader must also check local_pair_revision.
ALTER TABLE aman_nav_active_manifests
    ADD COLUMN local_pair BYTEA,
    ADD COLUMN local_pair_revision BIGINT;
