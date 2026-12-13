-- Sectors of the strip's computed ground route, in route order. Used to tell
-- whether a flight passes through the apron, independent of who staffs it.
ALTER TABLE strips
    ADD COLUMN route_sectors jsonb DEFAULT '[]' NOT NULL;
